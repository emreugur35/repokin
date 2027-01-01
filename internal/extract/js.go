package extract

import (
	"math"
	"path"
	"regexp"
	"strings"
)

var (
	jsTop     = regexp.MustCompile(`^( {0,8}|\t{0,2})(?:export\s+)?(?:default\s+)?(?:declare\s+)?(?:abstract\s+)?(?:async\s+)?(?:const\s+)?(?:(function\s*\*?|class|interface|type|enum|const|let|var|namespace|module)\s+([A-Za-z_$][\w$]*)|(?:global|module\s*['"][^\n{]*)\s*\{)`)
	jsDefault = regexp.MustCompile(`^export\s+default\s+(?:async\b|function\b|\(|[\w$]+\s*=>)`)
	jsSet     = regexp.MustCompile(`^(?:[\w$]+\.)+([A-Za-z_$][\w$]*)\s*=(?:\s*(?:[\w$]+\.)+[\w$]+\s*=)*`) // res.set = res.header =
	jsNamed   = regexp.MustCompile(`\bfunction\s*\*?\s*([A-Za-z_$][\w$]*)\s*\(`)
	twoSpaces = regexp.MustCompile(`(?m)^  [^\s*]`)
	tplVar    = regexp.MustCompile(`\$\{[^}]*\}`)
	fnValue   = regexp.MustCompile(`^\s*[?!]?(?::[^=\n]*(?:[<({\[|&]\r?\n[^=]*)?)?=\s*(?:async\s*)?(?:function\b|([<(])|[\w$]+\s*=>|(?:React\.)?(?:useCallback|memo|forwardRef|lazy)\b)`)
	notName   = regexp.MustCompile(`^(?:if|for|while|switch|catch|return|function|constructor|else|do|try|await|new|typeof)$`)
)

// The words that can begin a match of jsTop.
var jsFirst = wordSet("export|default|declare|abstract|async|const|function|class|interface|type|enum|let|var|namespace|module|global")

// startsTop reports whether jsTop can match on a line.
func startsTop(l, _ string) bool {
	i := 0
	for i < len(l) && i < 9 && (l[i] == ' ' || l[i] == '\t') {
		i++
	}
	j := i
	for j < len(l) && l[j] >= 'a' && l[j] <= 'z' {
		j++
	}
	return jsFirst[l[i:j]]
}

// Words that may stand before the name of a class member.
var jsModifiers = wordSet("public|private|protected|static|override|readonly|abstract|declare|accessor|async|get|set")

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
	own := strings.TrimSuffix(path.Base(f.Path), path.Ext(f.Path)) // the name of an export without one
	top := scriptIndent(f.Path, lines)
	var classes []Symbol
	seen := map[int]bool{} // lines with a definition
	for _, m := range onLines(jsTop, bare, math.MaxInt, startsTop) {
		ind, kw, name, a := bare[m[2]:m[3]], "module", group(bare, m, 3), ix.at(m[1]-1)
		if name != "" {
			kw = strings.Fields(bare[m[4]:m[5]])[0]
		}
		inner := len(ind) - len(top[a])
		if inner > deep {
			continue
		}
		if name == "extends" || name == "implements" { // export default class extends Controller
			name = own
		}
		kind := "const"
		switch kw {
		case "function", "function*":
			kind = "func"
		case "class", "namespace", "module":
			kind = "class"
		case "interface", "type", "enum":
			kind = "type"
		default:
			if isFunc(bare[m[1]:min(len(bare), m[1]+longHead)]) {
				kind = "func"
			}
		}
		if inner > 0 && kind != "func" {
			continue // locals of a function are noise
		}
		y := Symbol{name, kind, "", a, jsEnd(lines, a, ind)}
		if name != "" {
			f.Syms = append(f.Syms, y)
		}
		if kw == "class" {
			classes = append(classes, y)
		} else if kind == "class" && y.End > a { // what stands in a namespace is no local
			if top == nil {
				top = map[int]string{}
			}
			in := shallowest(lines, y)
			for i := a + 1; i < y.End; i++ {
				top[i] = in
			}
		}
		seen[a], seen[ix.at(m[0])] = true, true
	}
	for i, l := range lines { // res.send = function send(body) {
		if l == "" || !letter(l[0]) && l[0] != '_' && l[0] != '$' || seen[i+1] {
			continue
		}
		name := ""
		if strings.HasPrefix(l, "export") && jsDefault.MatchString(l) {
			if at := ix[i] + strings.Index(l, "default") + len("default"); isFunc("=" + bare[at:min(len(bare), at+longHead)]) {
				name = own
			}
		} else if strings.IndexByte(l, '=') > 0 {
			rest := bare[ix[i]:min(len(bare), ix[i]+longHead)]
			if m := jsSet.FindStringSubmatchIndex(rest[:min(len(rest), 200)]); m != nil {
				if name = l[m[2]:m[3]]; !isFunc(rest[m[1]-1:]) {
					name = ""
				} else if name == "exports" {
					name = own
				}
			}
		}
		if l = l[:min(len(l), 200)]; (name == "" || name == own) && strings.Contains(l, "function") {
			if m := jsNamed.FindStringSubmatch(l); m != nil {
				name = m[1]
			}
		}
		if name != "" {
			f.Syms = append(f.Syms, Symbol{name, "func", "", i + 1, jsEnd(lines, i+1, "")})
		}
	}
	for _, y := range classes {
		ind := shallowest(lines, y)
		for i := y.Start; i < y.End && ind != ""; i++ {
			l := lines[i]
			if indent(l) != ind {
				continue
			}
			name, rest := jsMember(l[len(ind):])
			if name == "" || rest == "" || notName.MatchString(name) {
				continue
			}
			e := jsEnd(lines, i+1, ind)
			if rest[0] == '(' || rest[0] == '<' {
				if e == i+1 && !strings.HasSuffix(strings.TrimRight(l, " \t\r"), "}") {
					continue // a head without a body
				}
			} else if at := ix[i] + len(l) - len(rest); !isFunc(bare[at:min(len(bare), at+longHead)]) {
				continue
			}
			f.Syms = append(f.Syms, Symbol{name, "func", "", i + 1, e})
		}
	}
	jsStrings(f, code, bare)
}

// longHead is how far the parameters of a function are read.
const longHead = 2000

// isFunc reports whether the value in s, the text behind a name, is a function: "= async (a) => {".
func isFunc(s string) bool {
	m := fnValue.FindStringSubmatchIndex(s[:min(len(s), 400)]) // a pattern is slow on a long text
	if m == nil || m[2] < 0 {
		return m != nil
	}
	i := m[2]
	if s[i] == '<' { // type parameters, or JSX
		for depth := 0; i < len(s); i++ {
			if s[i] == '<' {
				depth++
			} else if s[i] == '>' && s[i-1] != '=' {
				if depth--; depth == 0 {
					break
				}
			}
		}
		if i = len(s) - len(strings.TrimLeft(s[min(i+1, len(s)):], " \t\r\n")); i == len(s) || s[i] != '(' {
			return false
		}
	}
	for depth := 0; i < len(s); i++ {
		switch s[i] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth--; depth == 0 { // (a + b) / 2 is none
				rest := strings.TrimLeft(s[i+1:], " \t\r\n")
				return strings.HasPrefix(rest, "=>") || strings.HasPrefix(rest, ":")
			}
		}
	}
	return true
}

// scriptIndent returns how far the code on each line of an indented script element stands from the edge.
func scriptIndent(p string, lines []string) map[int]string {
	if e := path.Ext(p); e != ".vue" && e != ".svelte" && e != ".astro" {
		return nil
	}
	top, ind, inside := map[int]string{}, "", false
	for i, l := range lines {
		switch {
		case strings.HasPrefix(l, "<script"):
			ind, inside = "", true
		case strings.HasPrefix(l, "</script"):
			inside = false
		case inside && strings.TrimSpace(l) != "":
			if ind == "" {
				ind = indent(l)
				inside = ind != ""
			}
			top[i+1] = ind
		}
	}
	return top
}

// jsMember reads the name of a class member, and what stands behind it on the line.
func jsMember(l string) (name, rest string) {
	for {
		l = strings.TrimLeft(l, " \t*#")
		i := 0
		for i < len(l) && (ascii(l[i]) || l[i] == '$') {
			i++
		}
		name, rest = l[:i], strings.TrimLeft(l[i:], " \t")
		if !jsModifiers[name] || rest == "" || strings.IndexByte("(<=:;?!", rest[0]) >= 0 {
			return name, rest
		}
		l = rest
	}
}

// indent returns the white space at the start of a line.
func indent(l string) string { return l[:len(l)-len(strings.TrimLeft(l, " \t"))] }

// shallowest returns the smallest indentation between the first and the last line of a block.
func shallowest(lines []string, y Symbol) string {
	ind := ""
	for i := y.Start; i < y.End-1; i++ {
		if w := indent(lines[i]); w != "" && len(w) < len(lines[i]) && (ind == "" || len(w) < len(ind)) {
			ind = w
		}
	}
	return ind
}

// jsStrings collects imports, URLs and route names. It looks at every string
// once and decides by the text in front of it. In bare the strings are blank.
func jsStrings(f *File, s, bare string) {
	for i := 0; i < len(s); i++ {
		q := s[i]
		if q != '\'' && q != '"' && q != '`' || i+1 == len(s) {
			continue
		}
		k := before(s, i)
		fn, call := "", k >= 0 && s[k] == '('
		if call {
			if fn = s[wordBefore(s, k):k]; fn == "mock" { // vi.mock('./order') and jest.mock
				fn = "require"
			}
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
		case strings.ContainsAny(str, " {};,<>*|") || str[0] < '#': // text between two other strings
		case strings.ContainsAny(str, "()=+?&") && strings.IndexByte("./@~$", str[0]) < 0: // but "./(shop)/+page.svelte" is a path
		case bare[k] != s[k]: // an import in a template string is an example or a test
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
	depth := opened(lines[a-1])
	first := strings.TrimRight(lines[a-1], " \t\r")
	if depth <= 0 && !goesOn(first) && strings.Count(first, "`")%2 == 0 && !deeper(lines, a, ind) && !(a < len(lines) && strings.TrimSpace(lines[a]) == "{") {
		return a
	}
	last := a
	for i := a; i < len(lines); i++ {
		l := lines[i]
		t := strings.TrimSpace(l)
		if t == "" {
			continue
		}
		w := len(indent(l))
		if w > len(ind) {
			last = i + 1
			continue
		}
		if t[0] == '`' {
			if depth += opened(t); depth > 0 { // the text in the middle of a function ends
				last = i + 1
				continue
			}
		} else if w < len(ind) || strings.IndexByte("{})]>|&", t[0]) < 0 && (i > a || !goesOn(first)) {
			return last // the next statement began, or the block around it ends
		}
		last = i + 1
		if e := t[len(t)-1]; e != '{' && e != '(' && e != '[' && e != ',' && !goesOn(t) && !deeper(lines, i+1, ind) {
			return last
		}
	}
	return last
}

// opened returns how many brackets a line opens and does not close.
func opened(l string) (n int) {
	for i := 0; i < len(l); i++ {
		switch l[i] {
		case '{', '(', '[':
			n++
		case '}', ')', ']':
			n--
		}
	}
	return n
}

// deeper reports whether the line behind line a and its comments is indented more than ind.
func deeper(lines []string, a int, ind string) bool {
	for a < len(lines) && lines[a] != "" && strings.TrimSpace(lines[a]) == "" {
		a++
	}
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
