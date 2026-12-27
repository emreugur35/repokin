package mcpserver

import (
	"context"
	"os/exec"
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
	for _, k := range []any{[]string{"flex", "list"}, "flex, list", `["flex","list"]`} {
		s, bad := call(t, c, "find_context", map[string]any{"keywords": k, "budget": "500", "extra": 1})
		if bad || !strings.Contains(s, "internal/mcpserver/server.go") {
			t.Errorf("keywords %v: %v %s", k, bad, s)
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

func TestPlainFolder(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip()
	}
	s, bad := call(t, connect(t, t.TempDir()), "find_context", map[string]any{"keywords": "x"})
	if !bad || !strings.Contains(s, "use grep") {
		t.Errorf("%v %s", bad, s)
	}
}
