// Package setup connects repokin to a coding agent and checks the connection.
package setup

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"repokin/internal/text"
)

// server is the name of the entry; agents show it in front of the tool names.
// The second name is for a project that has another server with the first one.
const (
	server = "context"
	spare  = "repokin"
)

const (
	begin = "<!-- repokin:start -->"
	end   = "<!-- repokin:end -->"
)

// section is the text for AGENTS.md. In tests a section of its own was followed
// in 6 of 6 questions, a line inside a table in 3 of 6.
func section(name string) string {
	search := "`tool_search_tool`"
	if name == "" {
		search = "the search for tools that you have"
	}
	return begin + `
## Finding code (first step)

Before any grep, glob or file read, call the MCP tool ` + "`" + tool(name) + "`" + ` once with 3-10 English search terms: names you expect in the code and topic words. For a change, add the exact option, constant or number that changes. For a text on the screen, add it word for word in its own language.
It returns the files, line ranges and exact current text for the topic. Answer from that text when it is enough.
Otherwise open only listed ranges it did not show, and use grep for what is missing.
For a review or a security question use the answer only as a list of places and read those files in full.
If the tool is not in your tool list, load it first with ` + search + ` (query: find_context).
` + end + "\n"
}

// tool is the name of find_context as Copilot shows it. Other agents put the name
// of the server in front in another way, so for them, and for projects with several
// entries, it is the plain one.
func tool(name string) string {
	if name == "" {
		return "find_context"
	}
	return name + "-find_context"
}

// client is an agent that starts MCP servers by itself.
type client struct {
	name, file string
	text       func(bin string) string
}

func q(s string) string { b, _ := json.Marshal(s); return string(b) }

// entry is the server entry for .mcp.json. deferTools (Copilot) and alwaysLoad
// (Claude Code) show the tools at once; otherwise the model has to search for them
// first. VS Code 1.151 drops deferTools, so the section above says how to search.
func entry(bin string) string {
	return `{ "type": "stdio", "command": ` + q(bin) + `, "args": ["mcp"], "tools": ["*"], "deferTools": "never", "alwaysLoad": true }`
}

// clients lists the formats, checked against the documentation in January 2027.
var clients = []client{
	{"vscode", ".mcp.json", nil},
	{"claude", ".mcp.json", nil},
	{"cursor", ".cursor/mcp.json", func(b string) string {
		return `{ "mcpServers": { "context": { "type": "stdio", "command": ` + q(b) + `, "args": ["mcp", "-C", "${workspaceFolder}"] } } }` // it may start servers in the user folder
	}},
	{"codex", ".codex/config.toml", func(b string) string {
		return "[mcp_servers.context]\ncommand = " + q(b) + "\nargs = [\"mcp\"]"
	}},
	{"zed", ".zed/settings.json", func(b string) string {
		return `{ "context_servers": { "context": { "command": ` + q(b) + `, "args": ["mcp"], "env": {} } } }`
	}},
	{"opencode", "opencode.json", func(b string) string {
		return `{ "mcp": { "servers": { "context": { "type": "local", "command": [` + q(b) + `, "mcp"], "codemode": false } } } }`
	}},
	{"kilo", "kilo.jsonc", func(b string) string {
		return `{ "mcp": { "context": { "type": "local", "command": [` + q(b) + `, "mcp"], "enabled": true } } }`
	}},
	{"junie", ".junie/mcp/mcp.json", plainEntry},
	{"antigravity", ".agents/mcp_config.json", plainEntry},
	{"cline", "a terminal", func(b string) string {
		return "cline mcp add context --yes -- " + shell(b) + " mcp\nexport CLINE_MESSAGE_BUILDER_MAX_TOOL_RESULT_CHARS=24000   # where Cline or its editor starts; otherwise it cuts the middle out of an answer"
	}},
	{"continue", ".continue/mcpServers/context.yaml", func(b string) string {
		return "name: context\nversion: 0.0.1\nschema: v1\nmcpServers:\n  - name: context\n    command: " + q(b) + "\n    args: [\"mcp\"]"
	}},
}

func plainEntry(b string) string {
	return `{ "mcpServers": { "context": { "command": ` + q(b) + `, "args": ["mcp"] } } }`
}

var plainPath = regexp.MustCompile(`^[\w./:@%+=,-]+$`)

// shell quotes a path for a command line.
func shell(s string) string {
	if plainPath.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Names lists the supported agents.
func Names() string {
	var n []string
	for _, c := range clients {
		n = append(n, c.name)
	}
	return strings.Join(n, ", ")
}

// Init prints what has to be added to the project in root. With write it changes
// .mcp.json and AGENTS.md or CLAUDE.md itself; files of other agents are only printed.
func Init(w io.Writer, root, bin, name string, write bool) error {
	if name == "" {
		name = "vscode"
	}
	var c *client
	for i := range clients {
		if clients[i].name == name {
			c = &clients[i]
		}
	}
	if c == nil {
		return fmt.Errorf("unknown agent %q, known are %s", name, Names())
	}
	if strings.Contains(bin, "go-build") {
		return errors.New("this program was started with go run and will be deleted; build it first: go build -o bin/repokin .")
	}
	dir, err := os.OpenRoot(root) // a link in the project cannot lead a change out of it
	if err != nil {
		return err
	}
	defer dir.Close()
	put := func(file string, b []byte) error {
		if err := dir.WriteFile(target(root, file), b, 0o644); err != nil {
			return fmt.Errorf("%s was not changed: %w", file, err)
		}
		return nil
	}
	bin = filepath.Clean(bin)
	key := server
	if c.text != nil {
		where := "Add to " + c.file
		if !strings.Contains(c.file, ".") {
			where = "Run in " + c.file
		}
		fmt.Fprintf(w, "%s:\n\n%s\n\n", where, c.text(bin))
		key = ""
	} else {
		old, err := os.ReadFile(filepath.Join(root, c.file))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if names := entryNames(old); len(names) > 0 {
			key = shown(append(names, others(root)...))
			next, gone := repair(old, bin)
			switch {
			case len(gone) == 0:
				fmt.Fprintf(w, "%s already starts repokin as %s; not changed. Check it with: repokin doctor\n", c.file, quote(names))
			case next == nil || !write:
				fmt.Fprintf(w, "%s starts a program that does not exist: %s\nPut this path in its place: %s\n\n", c.file, quote(gone), q(bin))
			default:
				if err := put(c.file, next); err != nil {
					return err
				}
				fmt.Fprintf(w, "%s: the program was at a path that does not exist; changed it to %s\n", c.file, q(bin))
			}
		} else {
			key = freeName(old)
			next, err := addEntry(old, key, bin)
			if err != nil || !write {
				if err != nil {
					fmt.Fprintf(w, "%s was not changed: %v\n", c.file, err)
				}
				fmt.Fprintf(w, "Add to %s, inside \"mcpServers\":\n\n%s: %s\n\n", c.file, q(key), entry(bin))
			} else if err := put(c.file, next); err != nil {
				return err
			} else {
				fmt.Fprintf(w, "%s: added the server %q\n", c.file, key)
			}
			key = shown(append(others(root), key))
		}
	}
	doc := instructionFile(root, name)
	old, err := os.ReadFile(filepath.Join(root, doc))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if neutral(string(old)) {
		key = "" // right for every agent, so it stays
	} else if name == "claude" && (doc != "AGENTS.md" || !strings.Contains(string(old), begin)) {
		key = "" // Copilot does not read it, or nobody wrote it for Copilot yet
	}
	next, state := addSection(string(old), section(key))
	switch {
	case state == "own":
		fmt.Fprintf(w, "%s already mentions find_context; not changed\n", doc)
	case !write:
		fmt.Fprintf(w, "Add near the top of %s:\n\n%s\n", doc, section(key))
		files := c.file + " and " + doc
		if c.text != nil {
			files = doc + ". The other step is up to you"
		}
		fmt.Fprintf(w, "Run again with -write to let repokin change %s.\n", files)
	case next == string(old):
		fmt.Fprintf(w, "%s is up to date\n", doc)
	default:
		if err := put(doc, []byte(next)); err != nil {
			return err
		}
		fmt.Fprintf(w, "%s: %s the section \"Finding code\"\n", doc, state)
	}
	if name != "claude" && doc == "CLAUDE.md" {
		fmt.Fprintln(w, "Many agents read only AGENTS.md, which this project does not have. Link it: ln -s CLAUDE.md AGENTS.md")
	}
	return nil
}

// target follows links inside of the project, also those with a full path. For
// any other link it returns the name itself, which os.Root then refuses.
func target(root, file string) string {
	top, err := filepath.EvalSymlinks(root)
	if err != nil {
		return file
	}
	p, err := filepath.EvalSymlinks(filepath.Join(root, file))
	if err != nil {
		return file
	}
	if r, err := filepath.Rel(top, p); err == nil && filepath.IsLocal(r) {
		return r
	}
	return file
}

// shown is the server name that the section can use, or "" when the agents of
// the project know the server by different names.
func shown(names []string) string {
	for _, n := range names {
		if n != names[0] {
			return ""
		}
	}
	return names[0]
}

// others returns an empty name when the file of another agent starts repokin: each
// agent shows the tool in its own way, so only the plain name is right for all.
func others(root string) []string {
	for _, c := range clients {
		if c.text != nil && len(starts(root, c.file)) > 0 {
			return []string{""}
		}
	}
	return nil
}

// neutral reports whether a file has the section that is right for every agent,
// from this version or an earlier one.
func neutral(s string) bool {
	_, s, _ = strings.Cut(s, begin)
	s, _, ok := strings.Cut(s, end)
	return ok && strings.Contains(s, "`"+tool("")+"`")
}

func quote(l []string) string {
	out := make([]string, len(l))
	for i, s := range l {
		out[i] = q(s)
	}
	return strings.Join(out, ", ")
}

func exists(root, name string) bool {
	_, err := os.Stat(filepath.Join(root, name))
	return err == nil
}

// forClaude returns the file that Claude Code reads in place of AGENTS.md, or "".
// It reads AGENTS.md when there is none of these, or when one of them imports it.
func forClaude(root string) string {
	a, _ := os.Stat(filepath.Join(root, "AGENTS.md"))
	first := ""
	for _, n := range []string{"CLAUDE.md", ".claude/CLAUDE.md", "CLAUDE.local.md"} {
		st, err := os.Stat(filepath.Join(root, n))
		if err != nil {
			continue
		}
		b, _ := os.ReadFile(filepath.Join(root, n))
		if a != nil && (os.SameFile(a, st) || strings.Contains(string(b), "@AGENTS.md") || strings.Contains(string(b), "@../AGENTS.md")) {
			return ""
		}
		if first == "" {
			first = n
		}
	}
	return first
}

// instructionFile is the file that the agent reads. A second file is never made,
// because some agents then stop reading the first one.
func instructionFile(root, agent string) string {
	if own := forClaude(root); own != "" && (agent == "claude" || own == "CLAUDE.md" && !exists(root, "AGENTS.md")) {
		return own
	}
	return "AGENTS.md"
}

type config struct {
	Servers map[string]struct {
		Command    string `json:"command"`
		Args       []any  `json:"args"`
		DeferTools any    `json:"deferTools"`
	} `json:"mcpServers"`
}

// ours reports whether a command starts repokin, also under the name that this
// program has now.
func ours(command string) bool {
	name := strings.ToLower(filepath.Base(command))
	self, _ := os.Executable()
	return strings.HasPrefix(name, "repokin") || self != "" && name == strings.ToLower(filepath.Base(self))
}

// entryNames returns the names under which a .mcp.json starts repokin.
func entryNames(b []byte) []string {
	var c config
	if json.Unmarshal(b, &c) != nil {
		return nil
	}
	var out []string
	for n, s := range c.Servers {
		if ours(s.Command) {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// vscodeNames is the same for .vscode/mcp.json, which uses another key.
func vscodeNames(root string) []string {
	b, _ := os.ReadFile(filepath.Join(root, ".vscode", "mcp.json"))
	return entryNames(bytes.Replace(comment.ReplaceAll(b, nil), []byte(`"servers"`), []byte(`"mcpServers"`), 1))
}

func freeName(b []byte) string {
	var c config
	if json.Unmarshal(b, &c) == nil {
		if _, taken := c.Servers[server]; taken {
			return spare
		}
	}
	return server
}

// repair returns the paths in a .mcp.json at which repokin no longer is, and the
// file with bin in their place, or nil when that cannot be done safely.
func repair(old []byte, bin string) (next []byte, gone []string) {
	var c config
	_ = json.Unmarshal(old, &c)
	s, safe, seen := string(old), true, map[string]bool{}
	for _, n := range entryNames(old) {
		p := c.Servers[n].Command
		if _, err := os.Stat(p); !filepath.IsAbs(p) || !errors.Is(err, os.ErrNotExist) || seen[p] {
			continue
		}
		seen[p] = true
		gone = append(gone, p)
		safe = safe && strings.Contains(s, q(p))
		s = strings.ReplaceAll(s, q(p), q(bin))
	}
	if !safe {
		return nil, gone
	}
	return []byte(s), gone
}

var serversKey = regexp.MustCompile(`"mcpServers"\s*:\s*\{`)

// addEntry inserts the server and leaves every other byte of the file alone.
func addEntry(old []byte, name, bin string) ([]byte, error) {
	line := "\n    " + q(name) + ": " + entry(bin)
	if len(strings.TrimSpace(string(old))) == 0 {
		return []byte("{\n  \"mcpServers\": {" + line + "\n  }\n}\n"), nil
	}
	var c config
	if err := json.Unmarshal(old, &c); err != nil {
		return nil, errors.New("it is not plain JSON")
	}
	if _, taken := c.Servers[name]; taken {
		return nil, fmt.Errorf("it already has another server named %q", name)
	}
	s := string(old)
	at := serversKey.FindStringIndex(s)
	if at == nil {
		return nil, errors.New("it has no \"mcpServers\"")
	}
	if len(c.Servers) > 0 {
		line += ","
	} else {
		line += "\n  "
	}
	s = s[:at[1]] + line + s[at[1]:]
	var check config
	if err := json.Unmarshal([]byte(s), &check); err != nil || len(check.Servers) != len(c.Servers)+1 {
		return nil, errors.New("its layout is unusual")
	}
	return []byte(s), nil
}

// addSection puts the section behind the first heading and its opening text, or
// replaces an earlier version of it. The place is in front of the next heading;
// when that is far away, directly behind the first one, because every other line
// could be inside a table, a list or an example.
func addSection(old, sec string) (string, string) {
	if unix := strings.ReplaceAll(old, "\r\n", "\n"); unix != old && strings.ReplaceAll(unix, "\n", "\r\n") == old { // written on Windows
		next, state := addSection(unix, sec)
		return strings.ReplaceAll(next, "\n", "\r\n"), state
	}
	if a, rest, ok := strings.Cut(old, begin); ok {
		if _, b, ok := strings.Cut(rest, end); ok {
			return a + strings.TrimSuffix(sec, "\n") + b, "updated"
		}
	}
	if strings.Contains(old, "find_context") {
		return old, "own"
	}
	if strings.TrimSpace(old) == "" {
		return sec, "added"
	}
	lines := strings.SplitAfter(old, "\n")
	title, at, fence := 0, 0, false
	for i, l := range lines[:min(len(lines), 30)] {
		if t := strings.TrimSpace(l); strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fence = !fence
		}
		if fence || !strings.HasPrefix(l, "#") {
			continue
		}
		if title > 0 {
			at = i
			break
		}
		if title, at = i+1, i+1; !strings.HasPrefix(l, "# ") {
			title, at = 0, i // no title, so in front of the first part
			break
		}
	}
	if title > 0 && at == title && len(lines) <= 30 && !fence {
		at = len(lines)
	}
	head := strings.Join(lines[:at], "")
	if strings.TrimSpace(head) != "" {
		head = strings.TrimRight(head, "\n") + "\n\n"
	}
	rest := strings.TrimLeft(strings.Join(lines[at:], ""), "\n")
	if rest != "" {
		rest = "\n" + rest
	}
	return head + sec + rest, "added"
}

var (
	command  = regexp.MustCompile(`\b(?:command|path)["']?\s*[:=]\s*\[?\s*("(?:[^"\\\n]|\\.)*")`)
	comment  = regexp.MustCompile(`(?m)"(?:[^"\\\n]|\\.)*"|'[^'\n]*'|//.*$|/\*(?s:.*?)\*/|(?:^|\s)#.*$`) // or a string, which is kept
	argument = regexp.MustCompile(`(?m)["']mcp["']\s*[\],]|[\[,]\s*mcp\s*[\],]|^\s*-\s*["']?mcp["']?\s*$`)
)

// uncommented returns the text of a settings file without its comments.
func uncommented(root, file string) []byte {
	b, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
	return comment.ReplaceAllFunc(b, func(m []byte) []byte {
		if m[0] == '"' || m[0] == '\'' {
			return m
		}
		return nil
	})
}

// starts returns the paths of repokin in the file of another agent, or an empty
// path when it names repokin without a full one. The files have different
// formats, but all of them hold the path in quotes behind "command" or "path".
func starts(root, file string) []string {
	b := uncommented(root, file)
	var out []string
	for _, m := range command.FindAllSubmatch(b, -1) {
		var s string
		if json.Unmarshal(m[1], &s) == nil && ours(s) && s != filepath.Base(s) && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	if out == nil && strings.Contains(string(b), "repokin") {
		out = []string{""}
	}
	return out
}

// Doctor checks the files of a project and prints one line per finding. It
// reports false when something keeps the agent from using repokin.
func Doctor(w io.Writer, root string) bool {
	good := true
	say := func(level, format string, a ...any) {
		if level == "FAIL" {
			good = false
		}
		fmt.Fprintf(w, "%-4s  %s\n", level, fmt.Sprintf(format, a...))
	}
	program := func(where, path, repair string) {
		st, err := os.Stat(path)
		switch {
		case !filepath.IsAbs(path):
			say("WARN", "%s: the command is not a full path, so it depends on the PATH of the editor", where)
		case err != nil:
			say("FAIL", "%s: the program does not exist at the given path; %s", where, repair)
		case st.Mode()&0o111 == 0:
			say("FAIL", "%s: the program is not executable", where)
		default:
			say("OK", "%s: program found", where)
		}
	}
	other := false // another agent of the list is connected
	agent := func(file, repair string) {
		for _, p := range starts(root, file) {
			if other = true; p == "" {
				say("OK", "%s names repokin", file)
				continue
			}
			program(file, p, repair)
			if !argument.Match(uncommented(root, file)) {
				say("FAIL", "%s: the argument \"mcp\" is missing, without it the program only prints its help", file)
			}
		}
	}
	for _, c := range clients {
		if c.text != nil && strings.Contains(c.file, ".") {
			agent(c.file, "run repokin init "+c.name+" with the program that you use now and copy the path")
		}
	}
	const vscode = ".vscode/mcp.json"
	agent(vscode, "put the path of the program that you use now in its place")
	name := server
	b, err := os.ReadFile(filepath.Join(root, ".mcp.json"))
	var c config
	names := entryNames(b)
	switch {
	case err != nil && other:
		say("OK", "no .mcp.json; Claude Code and new sessions of Copilot need it")
		if l := append(vscodeNames(root), others(root)...); len(l) > 0 {
			name = shown(l)
		}
	case err != nil:
		say("FAIL", "no file of this project starts repokin; run: repokin init -write (VS Code, Claude Code) or repokin init <agent>. Settings of your user account are not checked here")
	case json.Unmarshal(b, &c) != nil:
		say("FAIL", ".mcp.json is not plain JSON, so agents may skip it")
	case len(names) == 0 && strings.Contains(string(b), `"servers"`) && len(c.Servers) == 0:
		say("FAIL", ".mcp.json uses the key \"servers\"; it must be \"mcpServers\"")
	case len(names) == 0 && other:
		say("WARN", ".mcp.json does not start repokin; VS Code and Claude Code need that. Run: repokin init -write")
	case len(names) == 0:
		say("FAIL", ".mcp.json does not start repokin; run: repokin init -write")
	default:
		name = shown(append(names, others(root)...))
		for _, n := range names {
			s, where := c.Servers[n], fmt.Sprintf("server %q", n)
			program(where, s.Command, "run repokin init -write with the program that you use now")
			if len(s.Args) == 0 || s.Args[0] != "mcp" {
				say("FAIL", "%s: \"args\" must start with \"mcp\", without it the program does not serve", where)
			}
			if s.DeferTools != "never" {
				say("WARN", "%s: add \"deferTools\": \"never\", otherwise Copilot may hide the tools until the model searches for them", where)
			}
		}
		if n := len(c.Servers) - len(names); n > 0 {
			say("OK", "%d other servers in .mcp.json; each adds its tools to every request", n)
		}
	}
	if len(names) > 0 && len(starts(root, vscode)) > 0 {
		say("WARN", "%s also starts repokin; one entry in .mcp.json is enough", vscode)
	}
	docs := []string{instructionFile(root, "")}
	own := forClaude(root)
	if own != "" && own != docs[0] && exists(root, docs[0]) {
		docs = append(docs, own)
	}
	told := false
	for _, d := range docs {
		b, _ := os.ReadFile(filepath.Join(root, d))
		told = told || strings.Contains(string(b), "find_context")
	}
	for _, doc := range docs {
		b, err := os.ReadFile(filepath.Join(root, doc))
		s := string(b)
		switch at := strings.Index(s, "find_context"); {
		case err != nil:
			say("FAIL", "no AGENTS.md or CLAUDE.md, so nothing tells the model to call the tool; run: repokin init -write")
		case at < 0 && !told:
			say("FAIL", "%s does not mention find_context; run: repokin init -write", doc)
		case at < 0 && doc == own:
			say("WARN", "%s does not mention find_context, and because of it Claude Code does not read AGENTS.md; run: repokin init claude -write", doc)
		case at < 0:
			say("WARN", "%s does not mention find_context, so agents that read it will not call the tool; run: repokin init -write", doc)
		case !strings.Contains(s, tool(name)) && !strings.Contains(s, "`find_context`"):
			say("WARN", "%s names the tool with another prefix than the server, which is %q", doc, name)
		case strings.Count(s[:at], "\n") > 60:
			say("WARN", "%s mentions find_context only in line %d; near the top it is followed more often", doc, strings.Count(s[:at], "\n")+1)
		default:
			say("OK", "%s tells the model to call the tool", doc)
		}
		want := name
		if neutral(s) {
			want = ""
		}
		if next, state := addSection(s, section(want)); state == "updated" && next != s {
			run := "repokin init -write"
			if doc == own && len(docs) > 1 {
				run = "repokin init claude -write"
			}
			say("WARN", "the section in %s is from another version; run: %s", doc, run)
		}
		if n := text.Tokens(s); n > 4000 {
			say("WARN", "%s has about %d tokens and is sent with every request; move details to docs/", doc, n)
		}
	}
	if b, err := os.ReadFile(filepath.Join(root, "CLAUDE.md")); err == nil && docs[0] == "AGENTS.md" && strings.Contains(string(b), "@AGENTS.md") {
		if st, err := os.Lstat(filepath.Join(root, "CLAUDE.md")); err == nil && st.Mode().IsRegular() {
			say("WARN", "CLAUDE.md imports AGENTS.md, and VS Code then loads it twice; make CLAUDE.md a link to AGENTS.md instead")
		}
	}
	return good
}
