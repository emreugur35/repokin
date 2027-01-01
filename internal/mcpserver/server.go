// Package mcpserver offers the index to coding agents over MCP on stdin and stdout.
package mcpserver

import (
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

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"repokin/internal/index"
	"repokin/internal/text"
)

// flexList accepts a JSON array or one comma-separated string. Local models send both.
type flexList []string

// UnmarshalJSON implements json.Unmarshaler.
func (l *flexList) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		*l = nil
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		if t := strings.TrimSpace(s); strings.HasPrefix(t, "[") { // an array sent as a string
			var items []any
			if decode([]byte(t), &items) == nil {
				return l.fill(items)
			}
		}
		*l = nil
		for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
			if p = strings.TrimSpace(p); p != "" {
				*l = append(*l, p)
			}
		}
		return nil
	}
	var items []any
	if err := decode(b, &items); err != nil {
		return errors.New("expected a list of strings or one comma-separated string")
	}
	return l.fill(items)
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

func (l *flexList) fill(items []any) error {
	*l = nil
	for _, it := range items {
		*l = append(*l, fmt.Sprint(it))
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
	Keywords flexList `json:"keywords" jsonschema:"3 to 10 search terms in English: names you expect in the code (functions, classes, files) and topic words; for a change also the exact option, constant or number that changes"`
	Budget   flexInt  `json:"budget,omitempty" jsonschema:"tokens, default 4500; 1000 gives the file list only"`
}

type relatedIn struct {
	File   string  `json:"file" jsonschema:"path in this repository"`
	Symbol string  `json:"symbol,omitempty" jsonschema:"function, class or constant in that file"`
	Budget flexInt `json:"budget,omitempty" jsonschema:"tokens"`
}

type outlineIn struct {
	File   string  `json:"file" jsonschema:"path in this repository"`
	Budget flexInt `json:"budget,omitempty" jsonschema:"tokens"`
}

const instructions = "Use find_context as the first step when you need to find code in this repository, before grep, glob or reading files. It returns files with line ranges and the exact text of the best matches, so answer from it when it is enough. Use related before you change a file, to see what depends on it."

// lazy opens the repository on first use, so a wrong folder gives an answer
// instead of a server that does not start.
type lazy struct {
	dir string
	mu  sync.Mutex
	ix  *index.Index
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
	l := &lazy{dir: dir}
	s := mcp.NewServer(&mcp.Implementation{Name: "repokin", Version: version}, &mcp.ServerOptions{
		Instructions: instructions,
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}}, // no logging and no list changes
	})
	add(s, l, "find_context", "Find code by topic",
		"Find the files, line ranges and exact current code for a topic in this repository, and every line that names a given option or constant. Call it first, before grep, glob or reading files. Do not reopen what it shows; open other listed ranges only if needed.",
		func(ix *index.Index, in findIn) (string, error) { return ix.FindContext(in.Keywords, int(in.Budget)) })
	add(s, l, "related", "What a change touches",
		"List what depends on a file, what it uses, its tests and the files that usually change with it. With a symbol: every line that names it, with its text. Call it before changing shared code.",
		func(ix *index.Index, in relatedIn) (string, error) {
			return ix.Related(in.File, in.Symbol, int(in.Budget))
		})
	add(s, l, "outline", "Parts of a file",
		"List the functions, classes and constants of one file with line ranges. Use it instead of reading a long file.",
		func(ix *index.Index, in outlineIn) (string, error) { return ix.Outline(in.File, int(in.Budget)) })
	go func() { // build the index while the agent is still thinking
		defer func() { _ = recover() }() // the first question reports the problem, and the server lives on
		if ix, err := l.get(); err == nil {
			_, _ = ix.Refresh()
		}
	}()
	return s
}

func add[In any](s *mcp.Server, l *lazy, name, title, desc string, f func(*index.Index, In) (string, error)) {
	closed := false
	t := &mcp.Tool{Name: name, Title: title, Description: desc, InputSchema: schema[In](),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &closed}}
	if name == "find_context" {
		t.Meta = mcp.Meta{"anthropic/alwaysLoad": true} // Claude Code otherwise hides it behind a tool search
	}
	mcp.AddTool(s, t, func(_ context.Context, _ *mcp.CallToolRequest, in In) (res *mcp.CallToolResult, _ any, _ error) {
		defer func() {
			if r := recover(); r != nil {
				res = answer("internal error; use grep for this question", true)
			}
		}()
		ix, err := l.get()
		if err != nil {
			return answer(text.Mask(err.Error()), true), nil, nil
		}
		out, err := f(ix, in)
		if err != nil {
			return answer(text.Mask(err.Error()), true), nil, nil
		}
		return answer(out, false), nil, nil
	})
}

func answer(s string, isErr bool) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}, IsError: isErr}
}

// Serve runs the server until the client closes stdin.
func Serve(ctx context.Context, dir, version string) error {
	return New(dir, version).Run(ctx, &mcp.StdioTransport{})
}
