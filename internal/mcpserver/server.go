// Package mcpserver offers the index to coding agents over MCP on stdin and stdout.
package mcpserver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"repokin/internal/index"
	"repokin/internal/text"
)

// The arguments come from a model. A wrong type is read as well as possible, because
// every refusal costs the agent a request.

// flexList accepts a JSON array or one comma-separated string. Local models send both.
type flexList []string

// A question has 3 to 10 terms. A whole document in their place would keep the
// index busy for seconds.
const (
	maxTerms = 50
	maxTerm  = 500 // bytes
)

// UnmarshalJSON implements json.Unmarshaler.
func (l *flexList) UnmarshalJSON(b []byte) error {
	*l = nil
	var v any
	if err := decode(b, &v); err != nil {
		return err
	}
	s, ok := v.(string)
	if !ok {
		l.add(v)
		return nil
	}
	if s = strings.TrimSpace(s); strings.HasPrefix(s, "[") { // an array sent as a string
		var items []any
		if decode([]byte(s), &items) == nil {
			l.add(items)
			return nil
		}
	}
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
		l.add(p)
	}
	return nil
}

// add takes texts and numbers, also out of nested lists, and nothing else.
func (l *flexList) add(v any) {
	switch v := v.(type) {
	case []any:
		for _, x := range v {
			l.add(x)
		}
	case string, json.Number:
		if s := strings.TrimSpace(fmt.Sprint(v)); s != "" && len(*l) < maxTerms {
			*l = append(*l, s[:min(len(s), maxTerm)])
		}
	}
}

// decode keeps numbers as they are written; 5242880 must not become 5.24288e+06.
func decode(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if err := d.Decode(v); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF { // "[]byte, buffer pool" is a list of terms, not an empty array
		return errors.New("text after the value")
	}
	return nil
}

// flexText accepts a text, also as the only one in a list. Anything else counts as not given.
type flexText string

// UnmarshalJSON implements json.Unmarshaler.
func (t *flexText) UnmarshalJSON(b []byte) error {
	var v any
	if err := decode(b, &v); err != nil {
		return err
	}
	if l, ok := v.([]any); ok && len(l) == 1 {
		v = l[0]
	}
	*t = ""
	switch v.(type) {
	case string, json.Number:
		*t = flexText(fmt.Sprint(v))
	}
	return nil
}

// flexInt accepts a number or a number in quotes.
type flexInt int

// UnmarshalJSON implements json.Unmarshaler.
func (n *flexInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(bytes.TrimSpace(b)), `"`)
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f < 0 || f > 1e6 {
		f = 0 // a bad budget means the default
	}
	*n = flexInt(f)
	return nil
}

var flexTypes = map[reflect.Type]*jsonschema.Schema{
	reflect.TypeFor[flexList](): {Types: []string{"array", "string"}, Items: &jsonschema.Schema{Types: []string{"string", "number"}}},
	reflect.TypeFor[flexInt]():  {Types: []string{"integer", "string"}},
	reflect.TypeFor[flexText](): {Type: "string"},
}

func schema[In any]() *jsonschema.Schema {
	s, err := jsonschema.For[In](&jsonschema.ForOptions{TypeSchemas: flexTypes})
	if err != nil {
		panic(err) // only possible after a wrong edit of the types above
	}
	s.AdditionalProperties = nil // an extra argument is no reason to refuse a question
	return s
}

type findIn struct {
	Keywords flexList `json:"keywords" jsonschema:"3 to 10 search terms in English: names you expect in the code (functions, classes, files) and topic words; for a change also the exact option, constant or number that changes; a text from the screen word for word in its own language"`
	Budget   flexInt  `json:"budget,omitempty" jsonschema:"tokens, default 4500; 1000 gives the file list only"`
}

type relatedIn struct {
	File   flexText `json:"file" jsonschema:"path in this repository"`
	Symbol flexText `json:"symbol,omitempty" jsonschema:"function, class or constant in that file"`
	Budget flexInt  `json:"budget,omitempty" jsonschema:"tokens"`
}

type outlineIn struct {
	File   flexText `json:"file" jsonschema:"path in this repository"`
	Budget flexInt  `json:"budget,omitempty" jsonschema:"tokens"`
}

const instructions = "Use find_context as the first step when you need to find code in this repository, before grep, glob or reading files. It returns files with line ranges and the exact text of the best matches, so answer from it when it is enough. Use related before you change a file, to see what depends on it."

// lazy opens the repository on first use, so a wrong folder gives an answer
// instead of a server that does not start.
type lazy struct {
	dir string
	mu  sync.Mutex
	ix  *index.Index
	// The index answers one question at a time. Who waits for a turn can leave,
	// so questions that the agent gave up do not hold up the next one.
	turn chan struct{}
}

func (l *lazy) get() (*index.Index, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ix == nil {
		ix, err := index.Open(start(l.dir))
		if err != nil {
			return nil, fmt.Errorf("%w. Until then use grep", err)
		}
		l.ix = ix
	}
	return l.ix, nil
}

// start is the folder that the server works in: the given one, the project that
// Claude Code names, or the current folder.
func start(dir string) string {
	if dir == "." {
		if p := os.Getenv("CLAUDE_PROJECT_DIR"); filepath.IsAbs(p) {
			return p
		}
	}
	return dir
}

// New builds the server for the repository that contains dir.
func New(dir, version string) *mcp.Server {
	l := &lazy{dir: dir, turn: make(chan struct{}, 1)}
	s := mcp.NewServer(&mcp.Implementation{Name: "repokin", Version: version}, &mcp.ServerOptions{
		Instructions: instructions,
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}}, // no logging and no list changes
	})
	add(s, l, "find_context", "Find code by topic",
		"Find the files, line ranges and exact current code for a topic in this repository, and every line that names a given option or constant. Call it first, before grep, glob or reading files. Do not reopen what it shows; open other listed ranges only if needed.",
		`{"keywords": ["checkout", "discount", "trial"]}`,
		func(ix *index.Index, in findIn) (string, error) { return ix.FindContext(in.Keywords, int(in.Budget)) })
	add(s, l, "related", "What a change touches",
		"List what depends on a file, what it uses, its tests and the files that usually change with it. With a symbol: every line that names it, with its text. Call it before changing shared code.",
		`{"file": "src/order.go", "symbol": "total"}`,
		func(ix *index.Index, in relatedIn) (string, error) {
			return ix.Related(string(in.File), string(in.Symbol), int(in.Budget))
		})
	add(s, l, "outline", "Parts of a file",
		"List the functions, classes and constants of one file with line ranges. Use it instead of reading a long file.",
		`{"file": "src/order.go"}`,
		func(ix *index.Index, in outlineIn) (string, error) {
			return ix.Outline(string(in.File), int(in.Budget))
		})
	go func() { // build the index while the agent is still thinking
		defer func() { _ = recover() }() // the first question reports the problem, and the server lives on
		if ix, err := l.get(); err == nil {
			_, _ = ix.Refresh()
		}
	}()
	return s
}

func add[In any](s *mcp.Server, l *lazy, name, title, desc, example string, f func(*index.Index, In) (string, error)) {
	closed := false
	t := &mcp.Tool{Name: name, Title: title, Description: desc, InputSchema: schema[In](),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &closed}}
	if name == "find_context" {
		t.Meta = mcp.Meta{"anthropic/alwaysLoad": true} // Claude Code otherwise hides it behind a tool search
	}
	s.AddTool(t, func(ctx context.Context, r *mcp.CallToolRequest) (res *mcp.CallToolResult, _ error) {
		defer func() {
			if r := recover(); r != nil {
				res = answer("internal error; use grep for this question", true)
			}
		}()
		var in In
		if b := r.Params.Arguments; len(b) > 0 && json.Unmarshal(b, &in) != nil { // without arguments the tool says what it needs
			return answer("The arguments must be one JSON object, for example "+example, true), nil
		}
		select {
		case l.turn <- struct{}{}:
			defer func() { <-l.turn }()
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			return answer("cancelled", true), nil
		}
		ix, err := l.get()
		if err != nil {
			return answer(text.Mask(err.Error()), true), nil
		}
		out, err := f(ix, in)
		if err != nil {
			return answer(text.Mask(err.Error()), true), nil
		}
		return answer(out, false), nil
	})
}

// partSize is below the 8,192 characters from which on the Local agent of VS Code
// puts a part of an answer into a file and shows the model only its path.
const partSize = 8000

// answer sends a text in parts that end with a line.
func answer(s string, isErr bool) *mcp.CallToolResult {
	r := &mcp.CallToolResult{IsError: isErr}
	for len(s) > partSize {
		at := strings.LastIndexByte(s[:partSize], '\n') + 1
		if at == 0 { // one long line stays whole
			break
		}
		r.Content = append(r.Content, &mcp.TextContent{Text: s[:at]})
		s = s[at:]
	}
	r.Content = append(r.Content, &mcp.TextContent{Text: s})
	return r
}

// Serve runs the server until the client closes stdin and has all its answers.
func Serve(ctx context.Context, dir, version string) error {
	o := &owed{ids: map[jsonrpc.ID]bool{}, none: make(chan struct{}, 1), closed: make(chan struct{})}
	return New(dir, version).Run(ctx, &mcp.IOTransport{Reader: &lines{r: bufio.NewReader(os.Stdin), owed: o}, Writer: &answers{os.Stdout, o}, MaxLineLength: -1})
}

// lastAnswers is the longest time that the server works on after stdin is closed.
const lastAnswers = 30 * time.Second

// owed holds the requests without an answer. The SDK drops them when stdin ends,
// so a test such as "echo ... | repokin mcp" would print nothing and look broken.
type owed struct {
	mu     sync.Mutex
	ids    map[jsonrpc.ID]bool
	none   chan struct{} // gets a value when the last answer is out
	closed chan struct{}
	once   sync.Once
}

func (o *owed) read(m jsonrpc.Message) {
	r, ok := m.(*jsonrpc.Request)
	if !ok {
		return
	}
	if r.IsCall() {
		o.mu.Lock()
		o.ids[r.ID] = true
		o.mu.Unlock()
	} else if r.Method == "notifications/cancelled" { // gets no answer
		var c struct {
			ID any `json:"requestId"`
		}
		if json.Unmarshal(r.Params, &c) == nil {
			if id, err := jsonrpc.MakeID(c.ID); err == nil {
				o.drop(id)
			}
		}
	}
}

func (o *owed) drop(id jsonrpc.ID) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.ids, id)
	if len(o.ids) == 0 {
		select {
		case o.none <- struct{}{}:
		default:
		}
	}
}

// wait returns when nothing is owed any more.
func (o *owed) wait() {
	end := time.After(lastAnswers)
	for {
		o.mu.Lock()
		n := len(o.ids)
		o.mu.Unlock()
		if n == 0 {
			return
		}
		select {
		case <-o.none:
		case <-o.closed:
			return
		case <-end:
			return
		}
	}
}

// answers writes to the client and notes what has been answered.
type answers struct {
	io.WriteCloser
	owed *owed
}

// Write implements io.Writer. The SDK writes one message at a time.
func (a *answers) Write(p []byte) (int, error) {
	n, err := a.WriteCloser.Write(p)
	if m, bad := jsonrpc.DecodeMessage(bytes.TrimSpace(p)); bad == nil {
		if r, ok := m.(*jsonrpc.Response); ok {
			a.owed.drop(r.ID)
		}
	}
	return n, err
}

// lines hands on the lines that hold a message. The SDK ends the session at the
// first one that does not, and the agent would be left without a server.
type lines struct {
	r    *bufio.Reader
	left []byte
	owed *owed
}

// Read implements io.Reader.
func (l *lines) Read(p []byte) (int, error) {
	for len(l.left) == 0 {
		b, err := l.r.ReadBytes('\n')
		b = bytes.TrimSpace(bytes.TrimPrefix(b, []byte("\ufeff")))
		var all []json.RawMessage
		if json.Unmarshal(b, &all) != nil { // not a batch, which the newer versions of the protocol do not have
			all = []json.RawMessage{b}
		}
		for _, m := range all {
			if msg, err := jsonrpc.DecodeMessage(m); err == nil && json.Valid(m) {
				l.owed.read(msg)
				l.left = append(append(l.left, m...), '\n')
			} else if len(m) > 0 {
				fmt.Fprintln(os.Stderr, "repokin: left out a line that is no MCP message")
			}
		}
		if err != nil && len(l.left) == 0 {
			l.owed.wait()
			return 0, err
		}
	}
	n := copy(p, l.left)
	l.left = l.left[n:]
	return n, nil
}

// Close implements io.Closer.
func (l *lines) Close() error {
	l.owed.once.Do(func() { close(l.owed.closed) })
	return os.Stdin.Close()
}
