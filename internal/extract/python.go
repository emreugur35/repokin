package extract

import (
	"regexp"
	"strings"
)

var (
	pyDef    = regexp.MustCompile(`^(?:async\s+)?(def|class)\s+([\w\pL\pM\pN]+)`)
	pyValue  = regexp.MustCompile(`^(?:type\s+)?(\w+)\s*(?::[^=]+)?=(?:[^=]|$)`)
	pyRoute  = regexp.MustCompile(`^@[\w.]+\.(get|post|put|patch|delete|route|api_route|websocket)\(\s*['"](/[^'"]*)['"]`)
	pyPrefix = regexp.MustCompile(`(?:APIRouter|Blueprint)\([^)]*?\b(?:url_)?prefix\s*=\s*['"](/[^'"]*)['"]`)
	pyURL    = regexp.MustCompile(`\.(get|post|put|patch|delete)\(\s*f?['"](/[^'"\s]*)['"]`)
	pyTpl    = regexp.MustCompile(`\b(?:render|render_template|render_to_string|get_template|TemplateResponse)\([^'"\n)]*['"]([\w./\-]+\.\w+)['"]`)
	pyVar    = regexp.MustCompile(`\{[^{}]*\}`)
)

// What pyValue takes for a name in "else: x = 1", and names that say nothing.
var noValue = wordSet("else|try|finally|_|__all__")

func parsePython(f *File, src string) {
	code, bare := blankFor(src, styles["py"])
	lines, text := strings.Split(bare, "\n"), strings.Split(code, "\n")
	f.Role = pyDoc(src)
	type block struct {
		indent int
		class  string // "" for a function
		local  bool   // inside a function, or one itself
	}
	inside := brackets(lines, text)
	var open []block
	first := 0 // first decorator above the next definition
	prefix := ""
	if m := near(pyPrefix, code, 400, "APIRouter", "Blueprint"); len(m) == 1 {
		prefix = group(code, m[0], 1)
	}
	for i := 0; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		if t == "" || inside[i] {
			continue
		}
		ind := len(lines[i]) - len(strings.TrimLeft(lines[i], " \t"))
		for len(open) > 0 && open[len(open)-1].indent >= ind {
			open = open[:len(open)-1]
		}
		var around block
		if len(open) > 0 {
			around = open[len(open)-1]
		}
		switch {
		case strings.HasPrefix(t, "import ") || strings.HasPrefix(t, "from "):
			j := i
			for j+1 < len(lines) && j < i+200 && (inside[j+1] || strings.HasSuffix(t, "\\")) {
				j++
				t = strings.TrimSuffix(t, "\\") + " " + strings.TrimSpace(lines[j])
			}
			pyImport(f, t)
			i = j
			continue
		case t[0] == '@':
			if first == 0 {
				first = i + 1
			}
			if m := pyRoute.FindStringSubmatch(strings.TrimSpace(text[i])); m != nil {
				verb := m[1]
				if strings.Contains(verb, "route") || verb == "websocket" {
					verb = ""
				}
				f.selfRoute(verb, joinURI(prefix, m[2]))
			}
			continue
		}
		m := pyDef.FindStringSubmatch(t)
		if m == nil {
			if !around.local { // all names at the left edge; in a class or an "if" only constants
				if c := pyValue.FindStringSubmatch(t); c != nil && !noValue[c[1]] && (ind == 0 || len(c[1]) > 2 && c[1] == strings.ToUpper(c[1])) {
					f.Syms = append(f.Syms, Symbol{Name: c[1], Kind: "const", In: around.class, Start: i + 1, End: pyEnd(lines, text, inside, i, ind)})
				}
			}
			if first > 0 && ind == 0 {
				first = 0
			}
			continue
		}
		start := i + 1
		if first > 0 {
			start, first = first, 0
		}
		s := Symbol{Name: m[2], Kind: "func", In: around.class, Start: start, End: pyEnd(lines, text, inside, i, ind)}
		class := ""
		if m[1] == "class" {
			s.Kind, class = "class", m[2]
		}
		if len(open) == 0 || s.In != "" { // a function inside a function is a detail
			f.Syms = append(f.Syms, s)
		}
		open = append(open, block{ind, class, around.local || class == ""})
	}
	for _, m := range near(pyTpl, code, 200, "render", "get_template", "TemplateResponse") {
		f.Refs = append(f.Refs, Ref{Kind: Include, Name: group(code, m, 1)})
	}
	pyStrings(f, code)
	if f.Test {
		for _, m := range near(pyURL, code, 200, ".get", ".post", ".put", ".patch", ".delete") {
			f.Refs = append(f.Refs, Ref{URL, pyVar.ReplaceAllString(group(code, m, 2), "1"), group(code, m, 1)})
		}
	}
}

// pyStrings collects the strings that name a template or a module: "orders/list.html",
// "shop.orders.total". Settings, class-based views and mocks write them like that.
func pyStrings(f *File, s string) {
	for i := 0; i < len(s); i++ {
		if s[i] != '\'' && s[i] != '"' {
			continue
		}
		j, dot := i+1, false
		for j < len(s) && (ascii(s[j]) || s[j] == '.' || s[j] == '/' || s[j] == '-') {
			dot = dot || s[j] == '.'
			j++
		}
		if !dot || j == len(s) || s[j] != s[i] {
			continue
		}
		if n := s[i+1 : j]; strings.HasSuffix(n, ".html") {
			if !f.Test {
				f.Refs = append(f.Refs, Ref{Kind: MaybeView, Name: n})
			}
		} else if (letter(n[0]) || n[0] == '_') && names(n) && strings.IndexByte(n, '-') < 0 && strings.Count(n, ".") < 9 {
			f.Refs = append(f.Refs, Ref{Kind: PyModule, Name: n})
		}
		i = j
	}
}

// pyImport reads one import statement on a single line.
func pyImport(f *File, t string) {
	add := func(n string) { f.Refs = append(f.Refs, Ref{Kind: PyModule, Name: n}) }
	if rest, ok := strings.CutPrefix(t, "import "); ok {
		for _, p := range strings.Split(rest, ",") {
			if w := strings.Fields(p); len(w) > 0 {
				add(w[0] + "#")
			}
		}
		return
	}
	mod, names, ok := strings.Cut(strings.TrimPrefix(t, "from "), " import")
	if !ok {
		return
	}
	mod = strings.ReplaceAll(mod, " ", "")
	for _, p := range strings.Split(strings.Trim(strings.TrimSpace(names), "()"), ",") {
		if w := strings.Fields(p); len(w) > 0 {
			add(mod + "#" + strings.Trim(w[0], "*();"))
		}
	}
}

// brackets marks the lines that continue an open bracket or a long string. A
// definition always starts anew, so one missing bracket cannot hide the rest of a file.
func brackets(lines, text []string) []bool {
	out := make([]bool, len(lines))
	depth := 0
	for i, l := range lines {
		if depth > 0 {
			if t := strings.TrimLeft(l, " \t"); strings.HasPrefix(t, "def ") || strings.HasPrefix(t, "class ") || strings.HasPrefix(t, "async def ") || strings.HasPrefix(l, "@") {
				depth = 0
			}
		}
		k := len(text[i]) - len(strings.TrimLeft(text[i], " \t"))
		out[i] = depth > 0 || k < len(l) && l[k] == ' ' // """.strip()
		for k := 0; k < len(l); k++ {
			switch l[k] {
			case '(', '[', '{':
				depth++
			case ')', ']', '}':
				depth = max(0, depth-1)
			}
		}
	}
	return out
}

// pyEnd returns the last line of the block or statement that starts on line i
// (from 0). In lines the strings are blank, in text they are not.
func pyEnd(lines, text []string, inside []bool, i, ind int) int {
	last := i
	for j := i + 1; j < len(lines); j++ {
		if t := strings.TrimLeft(lines[j], " \t"); t != "" {
			if !inside[j] && len(lines[j])-len(t) <= ind {
				break
			}
			last = j
		} else if strings.TrimSpace(text[j]) != "" { // a part of a long string
			last = j
		}
	}
	return last + 1
}

// pyDoc returns the first sentence of the module comment, or of the first class.
func pyDoc(src string) string {
	s := strings.TrimLeft(src, "\ufeff \t\n")
	for strings.HasPrefix(s, "#") {
		_, rest, _ := strings.Cut(s, "\n")
		s = strings.TrimLeft(rest, " \t\n")
	}
	s = strings.TrimLeft(s, "rRuU")
	for _, q := range [...]string{`"""`, `'''`} {
		if r, ok := strings.CutPrefix(s, q); ok {
			if d, _, ok := strings.Cut(r, q); ok {
				return firstSentence(d)
			}
		}
	}
	return ""
}
