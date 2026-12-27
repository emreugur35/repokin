// Package mcpserver offers the index to coding agents over MCP on stdin and stdout.
package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"repokin/internal/index"
	"repokin/internal/scan"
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
			if json.Unmarshal([]byte(t), &items) == nil {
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
	if err := json.Unmarshal(b, &items); err != nil {
		return errors.New("expected a list of strings or one comma-separated string")
	}
	return l.fill(items)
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
	reflect.TypeFor[flexList](): {Types: []string{"array", "string"}, Items: &jsonschema.Schema{Type: "string"}},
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
	Keywords flexList `json:"keywords" jsonschema:"3 to 8 English keywords or symbol names for the topic, with synonyms"`
	Budget   flexInt  `json:"budget,omitempty" jsonschema:"answer size in tokens, default 4500; up to 1000 gives the file list without code"`
}

type relatedIn struct {
	File   string  `json:"file" jsonschema:"path of a code file in this repository"`
	Symbol string  `json:"symbol,omitempty" jsonschema:"function, class or constant in that file; lists the lines that use it"`
	Budget flexInt `json:"budget,omitempty" jsonschema:"answer size in tokens, default 600"`
}

type outlineIn struct {
	File   string  `json:"file" jsonschema:"path of a file in this repository"`
	Budget flexInt `json:"budget,omitempty" jsonschema:"answer size in tokens, default 400"`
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
		ix, err := index.Open(l.dir)
		if errors.Is(err, scan.ErrNotRepo) {
			return nil, errors.New("this folder is not a git repository, so there is no index; use grep")
		}
		if err != nil {
			return nil, err
		}
		l.ix = ix
	}
	return l.ix, nil
}

// New builds the server for the repository that contains dir.
func New(dir, version string) *mcp.Server {
	l := &lazy{dir: dir}
	s := mcp.NewServer(&mcp.Implementation{Name: "repokin", Version: version}, &mcp.ServerOptions{Instructions: instructions})
	add(s, l, "find_context", "Find code by topic",
		"Find the files and line ranges of this repository that belong to a topic, with the exact current code of the best matches. Call it first, on its own, before grep, glob or reading files; it replaces a broad search. Do not open again what it already shows; open other listed ranges only when the answer needs them.",
		func(ix *index.Index, in findIn) (string, error) { return ix.FindContext(in.Keywords, int(in.Budget)) })
	add(s, l, "related", "What a change touches",
		"List what depends on a file, what it uses, its tests and the files that usually change with it. With a symbol it lists the exact lines that name it. Call it before changing shared code.",
		func(ix *index.Index, in relatedIn) (string, error) {
			return ix.Related(in.File, in.Symbol, int(in.Budget))
		})
	add(s, l, "outline", "Parts of a file",
		"List the functions, classes and constants of one file with their line ranges. Use it instead of reading a long file.",
		func(ix *index.Index, in outlineIn) (string, error) { return ix.Outline(in.File, int(in.Budget)) })
	go func() { // build the index while the agent is still thinking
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
	mcp.AddTool(s, t, func(_ context.Context, _ *mcp.CallToolRequest, in In) (res *mcp.CallToolResult, _ any, _ error) {
		defer func() {
			if r := recover(); r != nil {
				res = answer("internal error; use grep for this question", true)
			}
		}()
		ix, err := l.get()
		if err != nil {
			return answer(err.Error(), true), nil, nil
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
