package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func connect(t *testing.T, dir string) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	a, b := mcp.NewInMemoryTransports()
	if _, err := New(dir, "test").Connect(ctx, a, nil); err != nil {
		t.Fatal(err)
	}
	c, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "1"}, nil).Connect(ctx, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func call(t *testing.T, c *mcp.ClientSession, tool string, args map[string]any) (string, bool) {
	t.Helper()
	r, err := c.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Errorf("%s: %v", tool, err)
		return "", true
	}
	return r.Content[0].(*mcp.TextContent).Text, r.IsError
}

func TestArguments(t *testing.T) {
	c := connect(t, ".") // this repository
	for _, k := range []any{[]string{"flex", "list"}, "flex, list", `["flex","list"]`, []any{"flex", "list", 30}} {
		s, bad := call(t, c, "find_context", map[string]any{"keywords": k, "budget": "500", "extra": 1})
		if bad || !strings.Contains(s, "internal/mcpserver/server.go") {
			t.Errorf("keywords %v: %v %s", k, bad, s)
		}
	}
	for _, k := range []string{"[]byte, flex list, server", "[404] flex list; server", `["flex"] list, flex list server`} { // terms that begin with a bracket
		var l flexList
		b, _ := json.Marshal(k)
		if err := l.UnmarshalJSON(b); err != nil || len(l) != strings.Count(k, ",")+strings.Count(k, ";")+1 {
			t.Errorf("%q became %q, %v", k, l, err)
		}
	}
	for _, k := range []any{[]any{1000000}, []any{"1000000"}, "[1000000]"} { // must not become 1e+06
		if s, _ := call(t, c, "find_context", map[string]any{"keywords": k, "budget": 1000}); !strings.Contains(s, "server_test.go") {
			t.Errorf("keywords %v: %s", k, s)
		}
	}
	if s, bad := call(t, c, "related", map[string]any{"file": "nope.go"}); !bad || !strings.Contains(s, "not in the index") {
		t.Errorf("%v %s", bad, s)
	}
}

func TestParallelCalls(t *testing.T) {
	c := connect(t, ".")
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			call(t, c, "find_context", map[string]any{"keywords": []string{"flex"}})
			call(t, c, "outline", map[string]any{"file": "internal/mcpserver/server.go"})
		}()
	}
	wg.Wait()
}

// The home folder is no project. The server must start and say so.
func TestHomeFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s, bad := call(t, connect(t, home), "find_context", map[string]any{"keywords": "x"})
	if !bad || !strings.Contains(s, "not a project folder") || !strings.Contains(s, "use grep") {
		t.Errorf("%v %s", bad, s)
	}
}

func TestProjectVariable(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "lighthouse.go"), []byte("package a\n\nfunc Lighthouse() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_PROJECT_DIR", dir)
	if s, bad := call(t, connect(t, "."), "find_context", map[string]any{"keywords": "lighthouse"}); bad || !strings.Contains(s, "lighthouse.go") {
		t.Errorf("%v %s", bad, s)
	}
}

// Every request of the agent carries the tool list, so its size is a cost.
func TestToolListStaysSmall(t *testing.T) {
	r, err := connect(t, ".").ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(r.Tools)
	if err != nil || len(r.Tools) != 3 || len(b) > 2200 {
		t.Errorf("%d tools with %d bytes %v", len(r.Tools), len(b), err)
	}
}
