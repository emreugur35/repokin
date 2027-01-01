package extract

import (
	"math"
	"path"
	"regexp"
	"strings"
)

var (
	jsTop     = regexp.MustCompile(`^( {0,4}|\t{0,2})(?:export\s+)?(?:default\s+)?(?:declare\s+)?(?:abstract\s+)?(?:async\s+)?(?:const\s+)?(function\s*\*?|class|interface|type|enum|const|let|var)\s+([A-Za-z_$][\w$]*)`)
	jsMethod  = regexp.MustCompile(`^([ \t]+)(?:(?:public|private|protected|static|readonly|async|get|set)\s+)*([A-Za-z_$][\w$]*)\s*(?:<[^>\n]*>)?\((?:[^;\n]*(?:\{|,|\())?\s*(?m:$)`)
	twoSpaces = regexp.MustCompile(`(?m)^  [^\s*]`)
	tplVar    = regexp.MustCompile(`\$\{[^}]*\}`)
	fnValue   = regexp.MustCompile(`^\s*(?::[^=]*)?=\s*(?:async\s*)?(?:function\b|\([^)]*\)?|[\w$]+\s*=>|(?:React\.)?(?:useCallback|memo|forwardRef|lazy)\b)`)
	notName   = regexp.MustCompile(`^(?:if|for|while|switch|catch|return|function|constructor|else|do|try|await|new|typeof)$`)
)

// The words that can begin a match of jsTop.
var jsFirst = wordSet("export|default|declare|abstract|async|const|function|class|interface|type|enum|let|var")

// startsTop reports whether jsTop can match on a line.
func startsTop(l, _ string) bool {
	i := 0
	for i < len(l) && i < 5 && (l[i] == ' ' || l[i] == '\t') {
		i++
	}
	j := i
	for j < len(l) && l[j] >= 'a' && l[j] <= 'z' {
		j++
	}
	return jsFirst[l[i:j]]
}

func parseJS(f *File, src string) {
	code, bare := blank(src, false)
	lines := strings.Split(bare, "\n")
	ix := newLineIndex(src)
	if t := strings.TrimSpace(src); strings.HasPrefix(t, "/**") {
		if doc, _, ok := strings.Cut(t[3:], "*/"); ok {
			f.Role = firstSentence(doc)
		}
	} else if strings.HasPrefix(t, "// ") {
		var d []string
		for _, l := range strings.Split(t, "\n") {
			if !strings.HasPrefix(l, "//") {
				break
			}
			d = append(d, strings.TrimPrefix(l, "//"))
		}
		f.Role = firstSentence(strings.Join(d, "\n"))
	}
	deep := 4 // functions inside a component are what an agent has to open
	if strings.Contains(src, "\n  ") && twoSpaces.MatchString(bare) {
		deep = 2
	}
	for _, m := range onLines(jsTop, bare, math.MaxInt, startsTop) {
		ind, kw, name := bare[m[2]:m[3]], strings.Fields(bare[m[4]:m[5]])[0], bare[m[6]:m[7]]
		if name == "extends" || name == "implements" { // export default class extends Controller
			name = strings.TrimSuffix(path.Base(f.Path), path.Ext(f.Path))
		}
		kind := "const"
		switch kw {
		case "function", "function*":
			kind = "func"
		case "class":
			kind = "class"
		case "interface", "type", "enum":
			kind = "type"
		default:
			if fnValue.MatchString(bare[m[7]:min(len(bare), m[7]+200)]) {
				kind = "func"
			}
		}
		if len(ind) > 0 && kind != "func" || len(ind) > deep {
			continue // locals of a function are noise
		}
		a := ix.at(m[6])
		f.Syms = append(f.Syms, Symbol{name, kind, "", a, jsEnd(lines, a, ind)})
	}
	member := map[int]string{} // lines inside of classes, and how far the members are indented
	for _, y := range f.Syms {
		if y.Kind != "class" {
			continue
		}
		ind, body := "", lines[min(y.Start, len(lines)):min(y.End, len(lines))]
		for _, l := range body {
			if t := strings.TrimLeft(l, " \t"); t != "" && len(l) > len(t) && (ind == "" || len(l)-len(t) < len(ind)) {
				ind = l[:len(l)-len(t)]
			}
		}
		for i := range body {
			member[y.Start+1+i] = ind
		}
	}
	if len(member) > 0 {
		for _, m := range onLines(jsMethod, bare, math.MaxInt, func(l, next string) bool {
			return l != "" && (l[0] == ' ' || l[0] == '\t') && (strings.IndexByte(l, '(') >= 0 || strings.HasPrefix(strings.TrimLeft(next, " \t"), "("))
		}) {
			ind, name, a := bare[m[2]:m[3]], bare[m[4]:m[5]], ix.at(m[4])
			if member[a] != ind || notName.MatchString(name) {
				continue
			}
			if e := jsEnd(lines, a, ind); e > a {
				f.Syms = append(f.Syms, Symbol{name, "func", "", a, e})
			}
		}
	}
	jsStrings(f, code)
}

// jsStrings collects imports, URLs and route names. It looks at every string
// once and decides by the text in front of it.
func jsStrings(f *File, s string) {
	for i := 0; i < len(s); i++ {
		q := s[i]
		if q != '\'' && q != '"' && q != '`' || i+1 == len(s) {
			continue
		}
		k := before(s, i)
		fn, call := "", k >= 0 && s[k] == '('
		if call {
			fn = s[wordBefore(s, k):k]
		} else if k >= 0 {
			fn = s[wordBefore(s, k+1) : k+1]
		}
		if s[i+1] == '/' && i+2 < len(s) && letter(s[i+2]) {
			j := i + 2
			for j < len(s) && s[j] != q && s[j] > ' ' {
				j++
			}
			if j < len(s) && s[j] == q {
				verb := ""
				if a := k - len(fn); call && a > 0 && s[a-1] == '.' {
					switch fn {
					case "get", "post", "put", "patch", "delete":
						verb = fn
					}
				}
				f.Refs = append(f.Refs, Ref{URL, tplVar.ReplaceAllString(s[i+1:j], "1"), verb})
				i = j
			}
			continue
		}
		if q == '`' || fn != "from" && fn != "import" && fn != "require" && fn != "route" || fn == "route" != call && fn != "import" && fn != "require" {
			continue
		}
		j := i + 1
		for j < len(s) && s[j] != q && s[j] != '\n' {
			j++
		}
		if j == i+1 || j == len(s) || s[j] != q {
			continue
		}
		switch str := s[i+1 : j]; {
		case fn == "route":
			if strings.Trim(str, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_.-") == "" {
				f.Refs = append(f.Refs, Ref{Kind: RouteName, Name: str})
			}
		case strings.ContainsAny(str, " (){};,<>=+*?|&") || str[0] < '#': // text between two other strings
		case fn != "require" || call:
			f.Refs = append(f.Refs, Ref{Kind: Module, Name: str})
		}
		i = j
	}
}

func letter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// jsEnd finds the last line of a top-level statement that starts on line a.
// Formatted code closes a statement at the indentation it started with, which
// is safer than counting brackets because JSX text may hold stray quotes.
func jsEnd(lines []string, a int, ind string) int {
	depth := 0
	for _, c := range lines[a-1] {
		switch c {
		case '{', '(', '[':
			depth++
		case '}', ')', ']':
			depth--
		}
	}
	t := strings.TrimRight(lines[a-1], " \t")
	if depth <= 0 && !goesOn(t) && strings.Count(t, "`")%2 == 0 && !deeper(lines, a, ind) && !(a < len(lines) && strings.TrimSpace(lines[a]) == "{") {
		return a
	}
	last := a
	for i := a; i < len(lines); i++ {
		l := lines[i]
		t := strings.TrimSpace(l)
		if t == "" {
			continue
		}
		if len(l)-len(strings.TrimLeft(l, " \t")) > len(ind) {
			last = i + 1
			continue
		}
		if strings.IndexByte("{})]`>|&", t[0]) < 0 {
			return last // the next statement began
		}
		last = i + 1
		if e := t[len(t)-1]; e != '{' && e != '(' && e != '[' && e != ',' && !goesOn(t) {
			return last
		}
	}
	return last
}

// deeper reports whether the line behind line a is indented more than ind.
func deeper(lines []string, a int, ind string) bool {
	if a >= len(lines) {
		return false
	}
	t := strings.TrimLeft(lines[a], " \t")
	return t != "" && len(lines[a])-len(t) > len(ind)
}

// goesOn reports whether a statement cannot end with the line t.
func goesOn(t string) bool {
	return t != "" && strings.IndexByte("=|&<", t[len(t)-1]) >= 0 || strings.HasSuffix(t, "=>")
}
