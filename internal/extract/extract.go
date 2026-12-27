// Package extract turns one source file into symbols, search words and unresolved references.
package extract

import (
	"path"
	"regexp"
	"sort"
	"strings"

	"repokin/internal/text"
)

// Symbol is a named part of a file with its inclusive line range.
type Symbol struct {
	Name       string
	Kind       string // class, func, const, type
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
	DocPath                  // path written in a document
)

// Ref is one reference as written in the source.
type Ref struct {
	Kind RefKind
	Name string
	Verb string // HTTP verb for URL references
}

// Route is one entry of a Laravel route file.
type Route struct {
	Verb, URI, Name, Class, Page, View string
}

// File is everything known about one file without looking at the others.
type File struct {
	Path      string
	Lang      string
	Lines     int
	Role      string // first sentence of the file's own comment, or the document title
	Syms      []Symbol
	Refs      []Ref
	Routes    []Route
	Namespace string
	Classes   []string // PHP classes declared here
	Table     string   // explicit $table of a model
	Words     map[string]int
	Headings  []string // documents only
}

// Lang names the language family of a path.
func Lang(p string) string {
	if strings.HasSuffix(p, ".blade.php") {
		return "blade"
	}
	switch path.Ext(p) {
	case ".php":
		return "php"
	case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".mts", ".cts", ".vue", ".svelte":
		return "js"
	case ".md":
		return "doc"
	case ".css", ".scss":
		return "css"
	}
	return "other"
}

// IsTest reports whether a path is a test by the usual naming conventions.
func IsTest(p string) bool { return testPath.MatchString(p) }

var testPath = regexp.MustCompile(`(?:^|/)(?:tests?|__tests__|spec|e2e)/|\.(?:test|spec)\.\w+$|_test\.\w+$|(?:^|/)test_\w+\.py$|Test\.(?:php|java|kt)$`)

// Parse reads one file. It never fails: broken code gives fewer symbols.
func Parse(p, src string) *File {
	f := &File{Path: p, Lang: Lang(p), Lines: strings.Count(src, "\n") + 1, Words: map[string]int{}}
	if strings.HasSuffix(src, "\n") {
		f.Lines--
	}
	text.EachWord(src, func(w string) {
		if len(w) <= 40 {
			f.Words[w]++
		}
	})
	switch f.Lang {
	case "php":
		parsePHP(f, src)
	case "blade":
		parseBlade(f, src)
	case "js":
		parseJS(f, src)
	case "doc":
		parseDoc(f, src)
	case "other":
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
	return f
}

// lineIndex converts byte offsets to line numbers.
type lineIndex []int

func newLineIndex(s string) lineIndex {
	l := lineIndex{0}
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			l = append(l, i+1)
		}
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
var mdHead = regexp.MustCompile(`(?m)^(#{1,4})\s+(.+)$`)

func parseDoc(f *File, src string) {
	for _, m := range mdHead.FindAllStringSubmatch(src, 60) {
		h := strings.Trim(strings.TrimSpace(m[2]), "#` ")
		if f.Role == "" && len(m[1]) == 1 {
			f.Role = h
		}
		f.Headings = append(f.Headings, h)
	}
	for _, m := range mdPath.FindAllString(src, -1) {
		for _, x := range expandBraces(strings.Join(strings.Fields(m), "")) {
			f.Refs = append(f.Refs, Ref{Kind: DocPath, Name: x})
		}
	}
}

// expandBraces turns "a/{b,c}.php" into "a/b.php" and "a/c.php".
func expandBraces(s string) []string {
	i := strings.IndexByte(s, '{')
	if i < 0 {
		return []string{s}
	}
	j := strings.IndexByte(s[i:], '}')
	if j < 0 {
		return []string{s}
	}
	var out []string
	for _, x := range strings.Split(s[i+1:i+j], ",") {
		out = append(out, expandBraces(s[:i]+x+s[i+j+1:])...)
		if len(out) > 60 {
			break
		}
	}
	return out
}

var otherSym = regexp.MustCompile(`(?m)^([ \t]*)(?:(?:export|public|private|protected|internal|static|async|abstract|final|sealed|open|override|virtual|inline|pub(?:\([a-z]+\))?|unsafe|partial|data)\s+)*(func|def|class|struct|interface|enum|trait|impl|fn|fun|type|module|object|protocol|extension|record)\s+(?:\([^)\n]*\)\s*)?([A-Za-z_]\w*)`)

// parseOther finds definitions in languages without a dedicated extractor.
func parseOther(f *File, src string) {
	lines := strings.Split(src, "\n")
	ix := newLineIndex(src)
	for _, m := range otherSym.FindAllStringSubmatchIndex(src, 2000) {
		kind, ind := "func", src[m[2]:m[3]]
		switch src[m[4]:m[5]] {
		case "class", "struct", "interface", "enum", "trait", "impl", "module", "object", "protocol", "extension", "record":
			kind = "class"
		case "type":
			kind = "type"
		}
		a := ix.at(m[6])
		f.Syms = append(f.Syms, Symbol{src[m[6]:m[7]], kind, a, blockEnd(lines, a, ind)})
	}
}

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
		if w <= len(ind) {
			if c := t[0]; c == '}' || c == ')' || c == ']' || strings.HasPrefix(t, "end") {
				if e := t[len(t)-1]; e == '{' || e == '(' || e == '[' || e == ':' {
					last = i + 1
					continue
				}
				return i + 1
			}
			if t[0] == '{' {
				last = i + 1
				continue
			}
			return last
		}
		last = i + 1
	}
	return last
}
