// Package extract turns one source file into symbols, search words and unresolved references.
package extract

import (
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"

	"repokin/internal/text"
)

// Symbol is a named part of a file with its inclusive line range.
type Symbol struct {
	Name       string
	Kind       string // class, func, const, type
	In         string // class or receiver around it, when known
	Start, End int
}

// RefKind says what a reference names; the graph package resolves it to a file.
type RefKind uint8

// Reference kinds.
const (
	Class     RefKind = iota // fully qualified PHP class
	SameNS                   // bare class name that may live in the same namespace
	Module                   // JS import path
	View                     // Blade view name
	MaybeView                // dotted string that may be a view name
	Component                // Blade <x-...> component
	Page                     // Inertia page
	RouteName                // named route
	URL                      // site path in a string
	Config                   // config file name
	Table                    // table named by a migration
	Include                  // require/include of a file
	GoName                   // "import/path#Name", or "#Name" for the same package
	GoMember                 // field or method name behind a dot
	PyModule                 // "pkg.module#name", with leading dots when relative
	RustPath                 // "crate::a::B", or "mod::a" for a declaration
	Namespace                // namespace or package that is imported as a whole
	Type                     // type name that needs no import
	DocPath                  // path written in a document
)

// Ref is one reference as written in the source.
type Ref struct {
	Kind RefKind
	Name string
	Verb string // HTTP verb for URL references; "maybe" for a class name that is a guess
}

// Route is one URL of the application and what answers it.
type Route struct {
	Verb, URI, Name, Class, Page, View string
	Self                               bool // the file itself answers it
}

// Heading is one heading of a document.
type Heading struct {
	Line int
	Text string
}

// File is everything known about one file without looking at the others.
type File struct {
	Path      string
	Lang      string
	Lines     int
	Test      bool
	Role      string // first sentence of the file's own comment, or the document title
	Syms      []Symbol
	Refs      []Ref
	Routes    []Route
	Namespace string
	Classes   []string // names that other files of the namespace can use
	Types     []string // names that other files use without an import, in Swift, Ruby and Elixir
	Table     string   // explicit $table of a model
	Words     map[string]int
	Headings  []Heading // documents only
	Lists     []List
	Nums      map[string][]int32 // lines of whole numbers
	Broken    bool               // the extractor failed; only the words are known
}

var langs = map[string]string{
	".php": "php", ".ts": "js", ".tsx": "js", ".js": "js", ".jsx": "js", ".mjs": "js", ".cjs": "js", ".mts": "js", ".cts": "js", ".vue": "js", ".svelte": "js", ".astro": "js",
	".md": "doc", ".mdx": "doc", ".rst": "doc", ".css": "css", ".scss": "css", ".sass": "css", ".less": "css",
	".go": "go", ".py": "py", ".pyi": "py", ".java": "java", ".groovy": "java", ".kt": "kotlin", ".kts": "kotlin", ".scala": "scala", ".cs": "csharp",
	".rs": "rust", ".rb": "ruby", ".rake": "ruby", ".swift": "swift", ".dart": "dart", ".ex": "elixir", ".exs": "elixir", ".lua": "lua",
	".c": "c", ".h": "c", ".cc": "c", ".cpp": "c", ".cxx": "c", ".hpp": "c", ".hh": "c", ".hxx": "c", ".m": "c", ".mm": "c",
	".sh": "shell", ".bash": "shell", ".zsh": "shell", ".proto": "proto", ".graphql": "graphql", ".gql": "graphql",
	".twig": "template", ".jinja": "template", ".jinja2": "template", ".j2": "template", ".html": "template", ".erb": "template", ".tmpl": "template", ".gohtml": "template", ".hbs": "template", ".ejs": "template",
}

// Lang names the language family of a path, or "" when it is not indexed.
func Lang(p string) string {
	if strings.HasSuffix(p, ".blade.php") {
		return "blade"
	}
	ext := strings.ToLower(path.Ext(p))
	if len(ext) == 2 && ext[1] >= '1' && ext[1] <= '8' && strings.Count(path.Base(p), ".") == 1 {
		return "doc" // a manual page such as tar.1, but not app.log.1
	}
	if l := langs[ext]; l != "" {
		return l
	}
	return confLang(p)
}

// IsTest reports whether a path is a test by the usual naming conventions.
func IsTest(p string) bool {
	known := strings.Contains(p, "est") || strings.Contains(p, "spec") || strings.Contains(p, "e2e") // the pattern alone is slow
	return known && testPath.MatchString(p)
}

var testPath = regexp.MustCompile(`(?:^|/)(?:[Tt]ests?|__tests__|spec|e2e|[\w.]*\.Tests?)/|\.(?:test|spec)\.\w+$|(?:^|/)src/(?:test[A-Z]\w*|\w+Test)/(?:java|kotlin|groovy|scala|resources)/|_test\.\w+$|_spec\.(?:rb|lua|[cm]?[jt]sx?)$|(?:^|/)test_\w+\.py$|Tests?\.(?:php|java|kt|scala|cs|swift)$`)

// Parse reads one file. It never fails: broken code gives fewer symbols, and a
// mistake in an extractor costs one file and not the whole program.
func Parse(p, src string) (f *File) {
	defer func() {
		if recover() != nil {
			f = plain(p, src)
			f.Broken = true
		}
	}()
	return parse(p, src)
}

// MaxWord is the length of the longest word that is kept.
const MaxWord = 40

// plain knows a file by its words only.
func plain(p, src string) *File {
	f := &File{Path: p, Lang: Lang(p), Test: IsTest(p), Lines: strings.Count(src, "\n") + 1}
	if strings.HasSuffix(src, "\n") {
		f.Lines--
	}
	c := counters.Get().(*text.Counter)
	f.Words = c.Count(src)
	if c.Len() < 200_000 { // a very large project starts again with an empty one
		counters.Put(c)
	}
	return f
}

// counters holds one word table for each file that is parsed at the same time.
var counters = sync.Pool{New: func() any { return text.NewCounter(MaxWord) }}

// marker matches the lines that git writes around the two sides of a merge conflict.
var marker = regexp.MustCompile(`(?m)^(?:<{7}|={7}|>{7}|\|{7})(?:[ \r].*)?$`)

func parse(p, src string) *File {
	f := plain(p, src)
	if f.Lang == "script" {
		f.Lang = scriptLang(src)
	}
	if strings.Contains(src, "\n<<<<<<< ") {
		src = marker.ReplaceAllStringFunc(src, func(l string) string { return strings.Repeat(" ", len(l)) })
	}
	switch f.Lang {
	case "php":
		parsePHP(f, src)
	case "blade":
		parseBlade(f, src)
	case "js":
		parseJS(f, src)
	case "doc":
		parseDoc(f, src)
	case "go":
		parseGo(f, src)
	case "py":
		parsePython(f, src)
	case "", "conf":
		return f
	default:
		parseOther(f, src)
	}
	seen := map[Ref]bool{}
	refs := f.Refs[:0]
	for _, r := range f.Refs {
		if r.Name != "" && !seen[r] {
			seen[r] = true
			refs = append(refs, r)
		}
	}
	f.Refs = refs
	sort.SliceStable(f.Syms, func(i, j int) bool { return f.Syms[i].Start < f.Syms[j].Start })
	values(f, src)
	release(f)
	return f
}

// release copies the names of a file out of its text. Otherwise one name would
// keep the whole text in memory, and its copy without comments as well.
func release(f *File) {
	own := func(l ...*string) {
		for _, s := range l {
			*s = strings.Clone(*s)
		}
	}
	own(&f.Role, &f.Namespace, &f.Table)
	f.Syms, f.Refs = slices.Clone(f.Syms), slices.Clone(f.Refs) // behind the end are those that were sorted out
	for i := range f.Syms {
		own(&f.Syms[i].Name, &f.Syms[i].In)
	}
	for i := range f.Refs {
		own(&f.Refs[i].Name, &f.Refs[i].Verb)
	}
	for i := range f.Routes {
		r := &f.Routes[i]
		own(&r.Verb, &r.URI, &r.Name, &r.Class, &r.Page, &r.View)
	}
	for i := range f.Headings {
		own(&f.Headings[i].Text)
	}
	for i := range f.Lists {
		own(&f.Lists[i].Name)
		for k := range f.Lists[i].Items {
			own(&f.Lists[i].Items[k])
		}
	}
	for _, l := range [...][]string{f.Classes, f.Types} {
		for i := range l {
			own(&l[i])
		}
	}
	if f.Nums != nil { // a map takes over the key of every assignment, so it needs a new one
		nums := make(map[string][]int32, len(f.Nums))
		for n, l := range f.Nums {
			nums[strings.Clone(n)] = l
		}
		f.Nums = nums
	}
}

// lineIndex converts byte offsets to line numbers.
type lineIndex []int

func newLineIndex(s string) lineIndex {
	l := make(lineIndex, 1, strings.Count(s, "\n")+1)
	for i := lineEnd(s, 0); i < len(s); i = lineEnd(s, i+1) {
		l = append(l, i+1)
	}
	return l
}

func (l lineIndex) at(off int) int { return sort.SearchInts(l, off+1) }

// braces maps the offset of every "{" to the "}" that closes it.
func braces(bare string) map[int]int {
	m := map[int]int{}
	var open []int
	for i := 0; i < len(bare); i++ {
		switch bare[i] {
		case '{':
			open = append(open, i)
		case '}':
			if n := len(open); n > 0 {
				m[open[n-1]] = i
				open = open[:n-1]
			}
		}
	}
	return m
}

func firstSentence(doc string) string {
	var parts []string
	for _, l := range strings.Split(doc, "\n") {
		l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "*/"))
		if strings.HasPrefix(l, "@") {
			break
		}
		if l != "" {
			parts = append(parts, l)
		} else if len(parts) > 0 {
			break
		}
	}
	s := strings.Join(parts, " ")
	for i := 0; i+1 < len(s); i++ {
		if (s[i] == '.' || s[i] == ':') && s[i+1] == ' ' && i > 12 {
			return s[:i]
		}
	}
	return strings.TrimRight(s, ".")
}

var mdPath = regexp.MustCompile(`(?:[\w.\-]|/|\{[\w.,\-/ \n]+\})+\.(?:blade\.php|php|tsx?|jsx?|vue|css|go|py|rb|rs|java|kt|swift|sh|md)\b`)
var mdHead = regexp.MustCompile(`^(#{1,4})\s+(.+)$`)

func parseDoc(f *File, src string) {
	fence := false
	lines := strings.Split(src, "\n")
	ext := strings.ToLower(path.Ext(f.Path))
	for i, l := range lines {
		h, top := "", false
		switch ext {
		case ".md", ".mdx":
			if t := strings.TrimSpace(l); strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
				fence = !fence
			}
			if fence || !strings.HasPrefix(l, "#") {
				continue // a "#" in a code block is a comment
			}
			if m := mdHead.FindStringSubmatch(l); m != nil {
				h, top = strings.Trim(strings.TrimSpace(m[2]), "#` "), len(m[1]) == 1
			}
		case ".rst", ".txt":
			h, top = underlined(lines, i), true
		default:
			h = manual(lines, i)
		}
		if h == "" || len(f.Headings) == 400 {
			continue
		}
		if f.Role == "" && top {
			f.Role = h
		}
		f.Headings = append(f.Headings, Heading{i + 1, h})
	}
	mdPaths(src, func(part string) {
		for _, m := range mdPath.FindAllString(part, -1) {
			for _, x := range Braces(strings.Join(strings.Fields(m), "")) {
				f.Refs = append(f.Refs, Ref{Kind: DocPath, Name: x})
			}
		}
	})
}

// mdPaths calls do for the parts of a document that can hold a match of mdPath:
// characters of a path and lists in braces, with a dot before a letter.
func mdPaths(s string, do func(string)) {
	inPath := func(c byte) bool { return ascii(c) || c == '.' || c == '-' || c == '/' }
	for i := 0; i < len(s); i++ {
		from, dot := i, false
		for ; i < len(s); i++ {
			if s[i] == '{' {
				j := i + 1
				for j < len(s) && (inPath(s[j]) || s[j] == ',' || s[j] == ' ' || s[j] == '\n') {
					dot = dot || s[j] == '.'
					j++
				}
				if j == i+1 || j == len(s) || s[j] != '}' {
					break
				}
				i = j
			} else if !inPath(s[i]) {
				break
			} else if s[i] == '.' && i+1 < len(s) && letter(s[i+1]) {
				dot = true
			}
		}
		if dot {
			do(s[from:i])
		}
	}
}

// underlined returns the heading on a line that has a row of === or --- below it.
func underlined(lines []string, i int) string {
	t := strings.TrimSpace(lines[i])
	if t == "" || lines[i][0] == ' ' || i+1 == len(lines) || strings.Trim(t, "=-~^\"'*+#`:. ") == "" {
		return ""
	}
	if u := strings.TrimSpace(lines[i+1]); len(u) >= 3 && len(u) >= len([]rune(t)) && strings.Trim(u, u[:1]) == "" && strings.Contains("=-~^\"'*+#", u[:1]) {
		return t
	}
	return ""
}

var roff = strings.NewReplacer(`\-`, "-", `\fB`, "", `\fI`, "", `\fR`, "", `\fP`, "", `"`, "")

// manual returns the section or the option that starts on a line of a manual page.
func manual(lines []string, i int) string {
	l := lines[i]
	if len(l) < 3 || l[0] != '.' || !strings.Contains(".SH .SS .TP .It ", l[:3]+" ") {
		return ""
	}
	if l = l[3:]; l == "" && i+1 < len(lines) { // .TP has the option on its next line, as in .B --size
		if l = lines[i+1]; strings.HasPrefix(l, ".") {
			_, l, _ = strings.Cut(l, " ")
		}
	}
	return strings.TrimSpace(roff.Replace(l))
}

// Braces turns "a/{b,c}.php" into "a/b.php" and "a/c.php".
func Braces(s string) []string {
	i := strings.IndexByte(s, '{')
	if i < 0 || len(s) > 1000 { // a real list of files is short
		return []string{s}
	}
	j := strings.IndexByte(s[i:], '}')
	if j < 0 {
		return []string{s}
	}
	var out []string
	for _, x := range strings.Split(s[i+1:i+j], ",") {
		out = append(out, Braces(s[:i]+x+s[i+j+1:])...)
		if len(out) > 60 {
			break
		}
	}
	return out
}

// valueEnd finds the last line of a value that starts on line a: val sizes = listOf(
func valueEnd(lines []string, a int, ind string) int {
	l := strings.TrimRight(lines[a-1], " \t")
	if deeper(lines, a, ind) || l != "" && strings.IndexByte("([{", l[len(l)-1]) >= 0 || a < len(lines) && strings.HasPrefix(lines[a], ind+"{") {
		return blockEnd(lines, a, ind)
	}
	return a
}

// Words that go on with a block at the indentation of its first line.
var clause = wordSet("rescue|ensure|else|after|catch")

// blockEnd finds the last line of the block that starts on line a, by indentation.
func blockEnd(lines []string, a int, ind string) int {
	last := a
	for i := a; i < len(lines); i++ {
		l := lines[i]
		t := strings.TrimSpace(l)
		if t == "" {
			continue
		}
		w := len(l) - len(strings.TrimLeft(l, " \t"))
		if w < len(ind) {
			return last // the end of a block around this one
		}
		if w == len(ind) {
			if c := t[0]; c == '}' || c == ')' || c == ']' || strings.HasPrefix(t, "end") {
				if e := t[len(t)-1]; e == '{' || e == '(' || e == '[' || e == ':' || strings.HasSuffix(t, "->") {
					last = i + 1
					continue
				}
				if i+1 < len(lines) && strings.HasPrefix(strings.TrimLeft(lines[i+1], " \t?"), ".") && deeper(lines, i+1, ind) {
					last = i + 1
					continue // }\n    .map { }
				}
				return i + 1
			}
			if t == "private" || t == "protected" || t == "public" {
				continue // in Ruby often as far left as the class around it
			}
			if t[0] == '{' || clause[firstWord(t)] {
				last = i + 1
				continue
			}
			return last
		}
		last = i + 1
	}
	return last
}
