package mcpserver

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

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

func call(t *testing.T, c *mcp.ClientSession, tool string, args any) (string, bool) {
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

// A model that sends a wrong type gets an answer, or a text that says what to send.
func TestWrongTypes(t *testing.T) {
	c := connect(t, ".")
	const file = "internal/mcpserver/server.go"
	for _, x := range []struct {
		tool, args, want string
		bad              bool
	}{
		{"find_context", `{"keywords": ["flex", null, ["list"]], "budget": null}`, file, false},
		{"find_context", `{"keywords": ["flex"], "budget": 900.5}`, file, false},
		{"find_context", `{}`, `"keywords" is missing`, false},
		{"find_context", `{"keywords": [null, {"a": 1}, ""]}`, `"keywords" is missing`, false},
		{"related", `{"file": ["` + file + `"], "symbol": null}`, file, false},
		{"related", `{"file": "` + file + `", "symbol": ["flexList"]}`, "name it", false},
		{"outline", `{"path": "` + file + `"}`, `"file" is missing`, true},
		{"outline", `{"file": null}`, `"file" is missing`, true},
		{"outline", `["` + file + `"]`, `for example {"file"`, true},
	} {
		if s, bad := call(t, c, x.tool, json.RawMessage(x.args)); bad != x.bad || !strings.Contains(s, x.want) {
			t.Errorf("%s %s: %v %.300s", x.tool, x.args, bad, s)
		}
	}
}

// A model can paste a whole document into an argument.
func TestHugeArguments(t *testing.T) {
	var l flexList
	b, _ := json.Marshal(strings.Repeat("checkout discount,", 20000))
	if err := l.UnmarshalJSON(b); err != nil || len(l) > 100 {
		t.Errorf("%d terms %v", len(l), err)
	}
	c := connect(t, ".")
	long := strings.Repeat("x/", 15000)
	for _, a := range []map[string]any{{"file": long}, {"file": "internal/mcpserver/server.go", "symbol": long + "x"}} {
		if s, bad := call(t, c, "related", a); !bad || len(s) > 1000 {
			t.Errorf("%v, an error with %d bytes", bad, len(s))
		}
	}
}

// The agent gives up calls, for example when its user stops it. They must not
// hold up the next question.
func TestCancelledCallsLeave(t *testing.T) {
	c := connect(t, ".")
	args := map[string]any{"file": "internal/mcpserver/server.go"}
	call(t, c, "outline", args)
	start := time.Now()
	for range 5 {
		call(t, c, "outline", args)
	}
	one := time.Since(start) / 5
	const waiting = 100
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	for range waiting {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = c.CallTool(ctx, &mcp.CallToolParams{Name: "outline", Arguments: args})
		}()
	}
	time.Sleep(5 * one) // all of them are at the server
	cancel()
	wg.Wait()
	start = time.Now()
	call(t, c, "outline", args)
	if d := time.Since(start); d > waiting/3*one {
		t.Errorf("a call took %v behind %d cancelled ones, alone %v", d, waiting, one)
	}
}

// One line that is no message must not end the session.
func TestBrokenLines(t *testing.T) {
	in, client, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	server, out, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin, stdout := os.Stdin, os.Stdout
	defer func() { os.Stdin, os.Stdout = stdin, stdout }()
	os.Stdin, os.Stdout = in, out
	done := make(chan error, 1)
	go func() { done <- Serve(context.Background(), ".", "test") }()
	r := bufio.NewReader(server)
	id := 0
	ask := func(method, params string) {
		t.Helper()
		id++
		fmt.Fprintf(client, `{"jsonrpc":"2.0","id":%d,"method":%q,"params":%s}`+" \r\n", id, method, params) // with a blank at the end
		got := make(chan string, 1)
		go func() { s, _ := r.ReadString('\n'); got <- s }()
		select {
		case s := <-got:
			if !strings.Contains(s, fmt.Sprintf(`"id":%d,"result"`, id)) {
				t.Errorf("%s: %q", method, s)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s: no answer", method)
		}
	}
	ask("initialize", `{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}`)
	fmt.Fprintln(client, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	for _, l := range []string{"hello", `{"jsonrpc":"2.0","id":5,"me`, "", "5", "[]", "null", `{"id":7}`, `{"jsonrpc":"2.0","id":8,"method":"ping"} x`} {
		fmt.Fprintln(client, l)
		ask("ping", "{}")
	}
	id++
	fmt.Fprintf(client, "\ufeff[{\"jsonrpc\":\"2.0\",\"id\":%d,\"method\":\"ping\"}]\n", id) // a batch
	if s, _ := r.ReadString('\n'); !strings.Contains(s, fmt.Sprintf(`"id":%d,"result"`, id)) {
		t.Errorf("batch: %q", s)
	}
	client.Close()
	if err := <-done; err != nil {
		t.Error(err)
	}
}

// A test in a terminal sends its lines and closes stdin at once. It must get
// every answer, and a call that the client gave up must not hold up the end.
func TestAnswersBeforeTheEnd(t *testing.T) {
	const hello = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`
	const ready = "\n" + `{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n"
	const outline = `{"jsonrpc":"2.0","id":"b","method":"tools/call","params":{"name":"outline","arguments":{"file":"server.go"}}}`
	for name, c := range map[string]struct {
		in   string
		want []string
	}{
		"start":     {hello, []string{`"id":1,`}},
		"call":      {hello + ready + `{"jsonrpc":"2.0","id":2,"method":"tools/list"}` + "\n" + outline + "\n", []string{`"id":1,`, `"id":2,`, `"id":"b",`}},
		"cancelled": {hello + ready + outline + "\n" + `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":"b"}}`, []string{`"id":1,`}},
		"unknown":   {hello + ready + `{"jsonrpc":"2.0","id":3,"method":"no/such"}`, []string{`"id":1,`, `"id":3,`}},
		"nothing":   {"", nil},
	} {
		t.Run(name, func(t *testing.T) {
			in, client, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			server, out, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			stdin, stdout := os.Stdin, os.Stdout
			defer func() { os.Stdin, os.Stdout = stdin, stdout }()
			os.Stdin, os.Stdout = in, out
			fmt.Fprint(client, c.in)
			client.Close()
			done := make(chan error, 1)
			go func() { done <- Serve(context.Background(), ".", "test"); out.Close() }()
			all := make(chan string, 1)
			go func() { b, _ := io.ReadAll(server); all <- string(b) }()
			select {
			case err := <-done:
				if err != nil {
					t.Error(err)
				}
			case <-time.After(lastAnswers / 2):
				t.Fatal("the server does not end")
			}
			got := <-all
			for _, w := range c.want {
				if !strings.Contains(got, w) {
					t.Errorf("no answer with %s in %q", w, got)
				}
			}
		})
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

func TestLongAnswersComeInParts(t *testing.T) {
	line := strings.Repeat("x", 99) + "\n"
	for _, s := range []string{"", "a", strings.Repeat(line, 79), strings.Repeat(line, 204), strings.Repeat("y", 20000), strings.Repeat(line, 100) + strings.Repeat("ş", 5000)} {
		joined := ""
		for _, c := range answer(s, false).Content {
			p := c.(*mcp.TextContent).Text
			if joined += p; len(p) > partSize && strings.Contains(p[:partSize], "\n") {
				t.Errorf("a part has %d bytes", len(p))
			}
		}
		if joined != s {
			t.Errorf("%d bytes became %d", len(s), len(joined))
		}
	}
}
