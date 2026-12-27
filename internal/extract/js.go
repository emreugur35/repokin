package extract

import (
	"regexp"
	"strings"
)

var (
	jsImport = regexp.MustCompile("(?:^|[\\s;}])(?:import|export)\\s[^'\"`;]*?from\\s*['\"]([^'\"\\n]+)['\"]|(?:^|[\\s;}])import\\s*['\"]([^'\"\\n]+)['\"]|\\b(?:import|require)\\(\\s*(?:/\\*.*?\\*/\\s*)?['\"]([^'\"\\n]+)['\"]\\s*\\)")
	jsTop    = regexp.MustCompile(`(?m)^(\s{0,2})(?:export\s+)?(?:default\s+)?(?:declare\s+)?(?:abstract\s+)?(?:async\s+)?(function\s*\*?|class|interface|type|enum|const|let|var)\s+([A-Za-z_$][\w$]*)`)
	jsMethod = regexp.MustCompile(`(?m)^(\s+)(?:(?:public|private|protected|static|readonly|async|get|set)\s+)*([A-Za-z_$][\w$]*)\s*(?:<[^>\n]*>)?\([^;\n]*(?:\{|,|\()\s*$`)
	jsURL    = regexp.MustCompile("(?:\\.(get|post|put|patch|delete)\\(\\s*)?(?:'(/[A-Za-z][^'\\s]*)'|\"(/[A-Za-z][^\"\\s]*)\"|`(/[A-Za-z][^`\\s]*)`)")
	jsRoute  = regexp.MustCompile(`\broute\(\s*['"]([\w.\-]+)['"]`)
	tplVar   = regexp.MustCompile(`\$\{[^}]*\}`)
	fnValue  = regexp.MustCompile(`^\s*(?::[^=]*)?=\s*(?:async\s*)?(?:function\b|\([^)]*\)?|[\w$]+\s*=>|(?:React\.)?(?:useCallback|memo|forwardRef|lazy)\b)`)
	notName  = regexp.MustCompile(`^(?:if|for|while|switch|catch|return|function|constructor|else|do|try|await|new|typeof)$`)
)

func parseJS(f *File, src string) {
	code, bare := blank(src, false)
	lines := strings.Split(bare, "\n")
	ix := newLineIndex(src)
	if t := strings.TrimSpace(src); strings.HasPrefix(t, "/**") {
		if j := strings.Index(t, "*/"); j > 0 {
			f.Role = firstSentence(t[3:j])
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
	inClass := false
	for _, m := range jsTop.FindAllStringSubmatchIndex(bare, -1) {
		ind, kw, name := strings.TrimLeft(bare[m[2]:m[3]], "\n"), strings.Fields(bare[m[4]:m[5]])[0], bare[m[6]:m[7]]
		kind := "const"
		switch kw {
		case "function", "function*":
			kind = "func"
		case "class":
			kind, inClass = "class", true
		case "interface", "type", "enum":
			kind = "type"
		default:
			if fnValue.MatchString(bare[m[7]:min(len(bare), m[7]+200)]) {
				kind = "func"
			}
		}
		if len(ind) > 0 && kind != "func" {
			continue // locals of a function are noise
		}
		a := ix.at(m[6])
		f.Syms = append(f.Syms, Symbol{name, kind, a, jsEnd(lines, a, ind)})
	}
	if inClass {
		for _, m := range jsMethod.FindAllStringSubmatchIndex(bare, -1) {
			ind, name := bare[m[2]:m[3]], bare[m[4]:m[5]]
			ind = ind[strings.LastIndexByte(ind, '\n')+1:]
			if len(ind) > 4 || notName.MatchString(name) {
				continue
			}
			a := ix.at(m[4])
			if e := jsEnd(lines, a, ind); e > a {
				f.Syms = append(f.Syms, Symbol{name, "func", a, e})
			}
		}
	}
	for _, m := range jsImport.FindAllStringSubmatch(code, -1) {
		f.Refs = append(f.Refs, Ref{Kind: Module, Name: m[1] + m[2] + m[3]})
	}
	for _, m := range jsURL.FindAllStringSubmatch(code, -1) {
		f.Refs = append(f.Refs, Ref{URL, tplVar.ReplaceAllString(m[2]+m[3]+m[4], "1"), m[1]})
	}
	for _, m := range jsRoute.FindAllStringSubmatch(code, -1) {
		f.Refs = append(f.Refs, Ref{Kind: RouteName, Name: m[1]})
	}
}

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
	if depth <= 0 && !strings.HasSuffix(t, "=") && !strings.HasSuffix(t, "=>") && !strings.HasSuffix(t, "|") {
		return a
	}
	for i := a; i < len(lines); i++ {
		l := lines[i]
		t := strings.TrimSpace(l)
		if t == "" || len(l)-len(strings.TrimLeft(l, " \t")) > len(ind) {
			continue
		}
		if c := t[0]; c != '}' && c != ')' && c != ']' && c != '`' {
			return i // the next statement began: the block ended just above
		}
		if e := t[len(t)-1]; e != '{' && e != '(' && e != '[' && e != ',' && !strings.HasSuffix(t, "=>") && !strings.HasSuffix(t, "=") {
			return i + 1
		}
	}
	return len(lines)
}
