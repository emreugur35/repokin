package setup

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, s string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o755); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return ""
	}
	return string(b)
}

func initIn(t *testing.T, dir, agent string, change bool) string {
	t.Helper()
	bin := filepath.Join(dir, "repokin")
	write(t, dir, "repokin", "")
	var out bytes.Buffer
	if err := Init(&out, dir, bin, agent, change); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestInitEmptyProject(t *testing.T) {
	dir := t.TempDir()
	out := initIn(t, dir, "", false)
	if read(t, dir, ".mcp.json")+read(t, dir, "AGENTS.md") != "" {
		t.Error("files were written without -write")
	}
	if !strings.Contains(out, "-write") || !strings.Contains(out, `"deferTools": "never"`) {
		t.Errorf("%s", out)
	}
	var b bytes.Buffer
	if Doctor(&b, dir) {
		t.Errorf("an empty project is reported as good:\n%s", b.String())
	}
	initIn(t, dir, "", true)
	b.Reset()
	if !Doctor(&b, dir) || strings.Contains(b.String(), "WARN") {
		t.Errorf("%s", b.String())
	}
	one := read(t, dir, ".mcp.json") + read(t, dir, "AGENTS.md")
	initIn(t, dir, "claude", true)
	if one != read(t, dir, ".mcp.json")+read(t, dir, "AGENTS.md") {
		t.Error("the second run changed something")
	}
}

func TestInitKeepsWhatIsThere(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, ".mcp.json", "{\n\t\"mcpServers\": {\n\t\t\"db\": { \"command\": \"db\", \"env\": { \"A\": \"1\" } }\n\t}\n}\n")
	write(t, dir, "CLAUDE.md", "# Shop\n\nA shop.\n\n## Rules\n\n- One.\n")
	initIn(t, dir, "", true)
	var c struct {
		Servers map[string]map[string]any `json:"mcpServers"`
	}
	m := read(t, dir, ".mcp.json")
	if err := json.Unmarshal([]byte(m), &c); err != nil || len(c.Servers) != 2 || !strings.Contains(m, "\t\t\"db\": { \"command\": \"db\", \"env\": { \"A\": \"1\" } }\n") {
		t.Errorf("%v\n%s", err, m)
	}
	d := read(t, dir, "CLAUDE.md")
	if !strings.HasPrefix(d, "# Shop\n\nA shop.\n\n"+begin) || !strings.HasSuffix(d, end+"\n\n## Rules\n\n- One.\n") {
		t.Errorf("%s", d)
	}
	if read(t, dir, "AGENTS.md") != "" {
		t.Error("a second instruction file was made")
	}
}

func TestInitLeavesUnclearFilesAlone(t *testing.T) {
	for _, s := range []string{"{ // comment\n \"mcpServers\": {} }", "{\"servers\": {}}", "[]", "{\"mcpServers\": {\"context\": {\"command\": \"a\"}, \"repokin\": {\"command\": \"b\"}}}"} {
		dir := t.TempDir()
		write(t, dir, ".mcp.json", s)
		if out := initIn(t, dir, "", true); read(t, dir, ".mcp.json") != s || !strings.Contains(out, "was not changed") {
			t.Errorf("%s became %s\n%s", s, read(t, dir, ".mcp.json"), out)
		}
	}
}

func TestInitKnowsOwnEntry(t *testing.T) {
	dir := t.TempDir()
	s := `{"mcpServers": {"code": {"command": "` + filepath.Join(dir, "repokin") + `", "args": ["mcp"]}}}`
	write(t, dir, "repokin", "")
	write(t, dir, ".mcp.json", s)
	initIn(t, dir, "", true)
	if read(t, dir, ".mcp.json") != s || !strings.Contains(read(t, dir, "AGENTS.md"), "`code-find_context`") {
		t.Errorf("%s\n%s", read(t, dir, ".mcp.json"), read(t, dir, "AGENTS.md"))
	}
}

func TestInitOtherAgents(t *testing.T) {
	for _, c := range clients {
		if out := initIn(t, t.TempDir(), c.name, false); !strings.Contains(out, c.file) || !strings.Contains(out, "mcp") {
			t.Errorf("%s: %s", c.name, out)
		}
	}
	if err := Init(&bytes.Buffer{}, t.TempDir(), "/x/repokin", "emacs", false); err == nil || !strings.Contains(err.Error(), "vscode") {
		t.Errorf("%v", err)
	}
	if err := Init(&bytes.Buffer{}, t.TempDir(), "/tmp/go-build123/exe/repokin", "", true); err == nil {
		t.Error("a program that will be deleted was written into a project")
	}
}

func TestDoctor(t *testing.T) {
	ok := func(dir string) string {
		return `{"mcpServers": {"context": {"command": "` + filepath.Join(dir, "repokin") + `", "args": ["mcp"], "deferTools": "never"}}}`
	}
	good := "# A\n\nCall `context-find_context` first.\n"
	for name, c := range map[string]struct {
		mcp, agents, want string
		good              bool
	}{
		"good":           {"OK", good, "OK", true},
		"wrong key":      {`{"servers": {"context": {"command": "/x/repokin"}}}`, good, `must be "mcpServers"`, false},
		"no program":     {`{"mcpServers": {"context": {"command": "/none/repokin", "args": ["mcp"]}}}`, good, "does not exist", false},
		"no argument":    {`{"mcpServers": {"context": {"command": "/none/repokin"}}}`, good, `"args" must start with`, false},
		"not mentioned":  {"OK", "# A\n", "does not mention", false},
		"other prefix":   {"OK", "# A\n\nCall `code-find_context` first.\n", "another prefix", true},
		"mentioned late": {"OK", "# A\n" + strings.Repeat("\n", 90) + "Call `context-find_context`.\n", "only in line", true},
	} {
		dir := t.TempDir()
		write(t, dir, "repokin", "")
		if c.mcp == "OK" {
			c.mcp = ok(dir)
		}
		write(t, dir, ".mcp.json", c.mcp)
		write(t, dir, "AGENTS.md", c.agents)
		var b bytes.Buffer
		if got := Doctor(&b, dir); got != c.good || !strings.Contains(b.String(), c.want) {
			t.Errorf("%s: %v\n%s", name, got, b.String())
		}
	}
}

func doctor(dir string) (string, bool) {
	var b bytes.Buffer
	ok := Doctor(&b, dir)
	return b.String(), ok
}

func TestInitWithTakenName(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, ".mcp.json", `{"mcpServers": {"context": {"command": "npx", "args": ["other"]}}}`)
	initIn(t, dir, "", true)
	if m := read(t, dir, ".mcp.json"); !strings.Contains(m, `"command": "npx"`) || !strings.Contains(m, `"repokin": {`) {
		t.Errorf("%s", m)
	}
	if out, ok := doctor(dir); !ok || strings.Contains(out, "WARN") {
		t.Errorf("%s", out)
	}
}

func TestInitAfterTheProgramMoved(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, ".mcp.json", `{"mcpServers": {"code": {"command": "/gone/repokin", "args": ["mcp"], "deferTools": "never", "env": {"A": "1"}}}}`)
	if out := initIn(t, dir, "", false); !strings.Contains(out, "does not exist") || !strings.Contains(read(t, dir, ".mcp.json"), "/gone/") {
		t.Errorf("%s", out)
	}
	initIn(t, dir, "", true)
	if m := read(t, dir, ".mcp.json"); strings.Contains(m, "/gone/") || !strings.Contains(m, `"env": {"A": "1"}`) {
		t.Errorf("%s", m)
	}
	if out, ok := doctor(dir); !ok || strings.Contains(out, "WARN") {
		t.Errorf("%s", out)
	}
}

func TestSeveralEntries(t *testing.T) {
	dir := t.TempDir()
	e := `{"command": "` + filepath.Join(dir, "repokin") + `", "args": ["mcp", "-C", "x"], "deferTools": "never"}`
	write(t, dir, "repokin", "")
	write(t, dir, ".mcp.json", `{"mcpServers": {"shop": `+e+`, "admin": `+e+`}}`)
	initIn(t, dir, "", true)
	first := read(t, dir, "AGENTS.md")
	if !strings.Contains(first, "`find_context`") {
		t.Errorf("%s", first)
	}
	for range 20 {
		initIn(t, dir, "", true)
		if out, ok := doctor(dir); !ok || strings.Contains(out, "WARN") || read(t, dir, "AGENTS.md") != first {
			t.Fatalf("%s", out)
		}
	}
}

func TestDoctorKnowsOtherAgents(t *testing.T) {
	for _, c := range clients {
		if c.text == nil || !strings.Contains(c.file, ".") {
			continue
		}
		dir := t.TempDir()
		initIn(t, dir, c.name, true)
		if out, ok := doctor(dir); ok {
			t.Errorf("%s: good without its file\n%s", c.name, out)
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, c.file)), 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, dir, c.file, c.text(filepath.Join(dir, "repokin")))
		if out, ok := doctor(dir); !ok || !strings.Contains(out, c.file+": program found") {
			t.Errorf("%s:\n%s", c.name, out)
		}
		write(t, dir, c.file, c.text("/gone/repokin"))
		if out, ok := doctor(dir); ok {
			t.Errorf("%s: good without the program\n%s", c.name, out)
		}
	}
}

// Claude Code reads AGENTS.md only in a project without a file of its own.
func TestClaudeFiles(t *testing.T) {
	for file, want := range map[string]string{"": "AGENTS.md", "CLAUDE.md": "CLAUDE.md", ".claude/CLAUDE.md": ".claude/CLAUDE.md", "CLAUDE.local.md": "CLAUDE.local.md"} {
		dir := t.TempDir()
		_ = os.Mkdir(filepath.Join(dir, ".claude"), 0o755)
		write(t, dir, "AGENTS.md", "# A\n")
		if file != "" {
			write(t, dir, file, "# C\n")
		}
		initIn(t, dir, "", true)
		if out, _ := doctor(dir); strings.Contains(out, "init claude -write") != (file != "") {
			t.Errorf("%q: %s", file, out)
		}
		initIn(t, dir, "claude", true)
		if out, ok := doctor(dir); !ok || strings.Contains(out, "WARN") || !strings.Contains(read(t, dir, want), "find_context") {
			t.Errorf("%q: %s", file, out)
		}
		if file == "" {
			continue
		}
		write(t, dir, file, "See @AGENTS.md\n")
		if out := initIn(t, dir, "claude", true); strings.Contains(read(t, dir, file), "find_context") || !strings.Contains(out, "AGENTS.md is up to date") {
			t.Errorf("%q with an import: %s", file, out)
		}
	}
}

// Only Copilot shows the tool as server-find_context.
func TestNameOfTheToolForEachAgent(t *testing.T) {
	for _, c := range clients {
		out := initIn(t, t.TempDir(), c.name, false)
		if got := strings.Contains(out, "`context-find_context`") && strings.Contains(out, "tool_search_tool"); got != (c.name == "vscode") {
			t.Errorf("%s: %s", c.name, out)
		}
	}
}

// Copilot reads only AGENTS.md here.
func TestSeparateInstructionFiles(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "AGENTS.md", "# A\n\n## Rules\n")
	write(t, dir, "CLAUDE.md", "# C\n\n## Rules\n")
	initIn(t, dir, "", true)
	if strings.Contains(read(t, dir, "CLAUDE.md"), "find_context") || !strings.Contains(read(t, dir, "AGENTS.md"), "find_context") {
		t.Error("the section is in the wrong file")
	}
	if out, ok := doctor(dir); !ok || !strings.Contains(out, "init claude -write") {
		t.Errorf("%s", out)
	}
	initIn(t, dir, "claude", true)
	if out, ok := doctor(dir); !ok || strings.Contains(out, "WARN") || !strings.Contains(read(t, dir, "CLAUDE.md"), "find_context") {
		t.Errorf("%s", out)
	}
	dir = t.TempDir()
	write(t, dir, "CLAUDE.md", "# C\n\n## Rules\n")
	if out := initIn(t, dir, "codex", true); !strings.Contains(out, "ln -s CLAUDE.md AGENTS.md") || read(t, dir, "AGENTS.md") != "" {
		t.Errorf("%s", out)
	}
}

func TestSectionPlace(t *testing.T) {
	sec := begin + "\nS\n" + end + "\n"
	table := strings.Repeat("| a | b |\n", 40)
	for old, want := range map[string]string{
		"# A\n\nText.\n\n## B\nb\n":                            "# A\n\nText.\n\n" + sec + "\n## B\nb\n",
		"# A\n\n```sh\n#!/bin/sh\n# x\nmake\n```\n\n## B\nb\n": "# A\n\n```sh\n#!/bin/sh\n# x\nmake\n```\n\n" + sec + "\n## B\nb\n",
		"# A\n\n" + table:                                      "# A\n\n" + sec + "\n" + table,
		"# A\n\nText.\n":                                       "# A\n\nText.\n\n" + sec,
		"## B\n\nb\n":                                          sec + "\n## B\n\nb\n",
		"Text.\n":                                              sec + "\nText.\n",
	} {
		if got, _ := addSection(old, sec); got != want {
			t.Errorf("%q became %q", old, got)
		}
	}
}

func TestInitStaysInTheProject(t *testing.T) {
	dir, out := t.TempDir(), t.TempDir()
	for _, n := range []string{".mcp.json", "AGENTS.md"} {
		write(t, out, n, "")
		if err := os.Symlink(filepath.Join(out, n), filepath.Join(dir, n)); err != nil {
			t.Skip(err)
		}
	}
	write(t, dir, "repokin", "")
	for _, agent := range []string{"vscode", "codex"} {
		if err := Init(&bytes.Buffer{}, dir, filepath.Join(dir, "repokin"), agent, true); err == nil || read(t, out, ".mcp.json")+read(t, out, "AGENTS.md") != "" {
			t.Errorf("%s: a file outside of the project was changed, %v", agent, err)
		}
	}
	dir = t.TempDir()
	write(t, dir, "CLAUDE.md", "# C\n")
	if err := os.Symlink("CLAUDE.md", filepath.Join(dir, "AGENTS.md")); err != nil {
		t.Skip(err)
	}
	if initIn(t, dir, "", true); !strings.Contains(read(t, dir, "CLAUDE.md"), "find_context") {
		t.Error("a link inside of the project was not followed")
	}
}

// The tool has a different full name in every agent that calls the server by
// another name, so the shared text must not switch to the name of one of them.
func TestAgentsWithDifferentServerNames(t *testing.T) {
	for _, end := range []string{"\n", "\r\n"} {
		differentNames(t, end)
	}
}

func differentNames(t *testing.T, end string) {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, ".mcp.json", `{"mcpServers":{"context":{"command":"npx","args":["other"]}}}`)
	write(t, dir, "AGENTS.md", "# A"+end+end+"Text."+end)
	initIn(t, dir, "", true)
	if d := read(t, dir, "AGENTS.md"); !strings.Contains(d, "`repokin-find_context`") {
		t.Errorf("%s", d)
	}
	initIn(t, dir, "codex", true)
	one := read(t, dir, "AGENTS.md")
	if !strings.Contains(one, "MCP tool `find_context`") {
		t.Errorf("%s", one)
	}
	if out, ok := doctor(dir); !ok || strings.Contains(out, "WARN") {
		t.Errorf("%s", out)
	}
	initIn(t, dir, "", true)
	if read(t, dir, "AGENTS.md") != one {
		t.Error("the name changes back and forth")
	}
}

func TestDoctorReadsAllEntries(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "repokin", "")
	write(t, dir, "AGENTS.md", "# A\n\nCall `find_context`.\n")
	_ = os.MkdirAll(filepath.Join(dir, ".cursor"), 0o755)
	_ = os.MkdirAll(filepath.Join(dir, ".codex"), 0o755)
	_ = os.MkdirAll(filepath.Join(dir, ".vscode"), 0o755)
	_ = os.MkdirAll(filepath.Join(dir, ".continue", "mcpServers"), 0o755)
	bin := q(filepath.Join(dir, "repokin"))
	for _, c := range []struct {
		file, text, want string
		ok               bool
	}{
		{".cursor/mcp.json", `{"mcpServers":{"a":{"command":` + bin + `,"args":["mcp"]},"b":{"command":"/gone/repokin","args":["mcp"]}}}`, "repokin init cursor with", false},
		{".cursor/mcp.json", `{"mcpServers":{"a":{"command":` + bin + `}}}`, `"mcp" is missing`, false},
		{".codex/config.toml", "# command = \"/old/repokin\"\n[mcp_servers.context]\ncommand = " + bin + "\nargs = [\"mcp\"]\n", "program found", true},
		{"opencode.json", clients[5].text(filepath.Join(dir, "repokin")), "program found", true},
		{".codex/config.toml", "[projects.\"/gone/repokin\"]\nx = 1\n[mcp_servers.context]\ncommand = " + bin + " # was \"/old/repokin\"\nargs = [\"mcp\"]\n", "program found", true},
		{".cursor/mcp.json", `{"mcpServers":{"a":{"command":` + bin + `, // was "command": "/old/repokin"` + "\n" + `"args":["mcp"],"env":{"LOG":"/tmp/logs/repokin.log"}} /* "command": "/older/repokin" */}}`, "program found", true},
		{".continue/mcpServers/context.yaml", "mcpServers:\n  - name: context\n    command: " + bin + "\n    args: [mcp]\n", "program found", true},
		{".continue/mcpServers/context.yaml", "mcpServers:\n  - name: context\n    command: " + bin + "\n    args:\n      - mcp # serve\n", "program found", true},
		{".continue/mcpServers/context.yaml", "mcpServers:\n  - name: context\n    command: " + bin + " # mcp\n", `"mcp" is missing`, false},
		{".vscode/mcp.json", `{"servers":{"code":{"command":` + bin + `,"args":["mcp"]}}}`, "program found", true},
	} {
		write(t, dir, c.file, c.text)
		if out, ok := doctor(dir); ok != c.ok || !strings.Contains(out, c.want) || strings.Contains(out, "no file of this project") {
			t.Errorf("%s: %s\n%s", c.file, c.text, out)
		}
		_ = os.Remove(filepath.Join(dir, c.file))
	}
}

func TestDoctorNamesTheRightCommandForAnOldSection(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "AGENTS.md", "# A\n")
	write(t, dir, "CLAUDE.md", "# C\n")
	initIn(t, dir, "", true)
	initIn(t, dir, "claude", true)
	write(t, dir, "CLAUDE.md", strings.Replace(read(t, dir, "CLAUDE.md"), "Before any", "Before each", 1))
	if out, _ := doctor(dir); !strings.Contains(out, "section in CLAUDE.md is from another version; run: repokin init claude -write") {
		t.Errorf("%s", out)
	}
}

func TestInitFollowsLinksInTheProject(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "CLAUDE.md", "# C\n")
	if err := os.Symlink(filepath.Join(dir, "CLAUDE.md"), filepath.Join(dir, "AGENTS.md")); err != nil {
		t.Skip(err)
	}
	initIn(t, dir, "", true)
	if !strings.Contains(read(t, dir, "CLAUDE.md"), "find_context") {
		t.Error("the section is missing")
	}
	if st, err := os.Lstat(filepath.Join(dir, "AGENTS.md")); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Error("the link was replaced")
	}
}

func TestShell(t *testing.T) {
	for in, want := range map[string]string{"/usr/bin/repokin": "/usr/bin/repokin", "/my tools/it's/repokin": `'/my tools/it'\''s/repokin'`} {
		if got := shell(in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}

func TestWindowsLineEnds(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "AGENTS.md", "# A\r\n\r\nText.\r\n\r\n## R\r\n")
	initIn(t, dir, "", true)
	s := read(t, dir, "AGENTS.md")
	if !strings.Contains(s, begin+"\r\n") || strings.Count(s, "\n") != strings.Count(s, "\r\n") {
		t.Errorf("%q", s)
	}
	if out, ok := doctor(dir); !ok || strings.Contains(out, "WARN") {
		t.Errorf("%s", out)
	}
}
