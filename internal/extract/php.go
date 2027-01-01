package extract

import (
	"math"
	"regexp"
	"slices"
	"strings"
)

var (
	phpNS     = regexp.MustCompile(`(?m)^\s*(?:<\?php\s+)?namespace\s+([\w\\]+)\s*[;{]`)
	phpUse    = regexp.MustCompile(`(?m)^use\s+([^;(]+);`)
	phpClass  = regexp.MustCompile(`^[ \t]*(?:(?:abstract|final|readonly)\s+)*(class|interface|trait|enum)\s+(\w+)`)
	phpFunc   = regexp.MustCompile(`^[ \t]*(?:(?:abstract|final|public|protected|private|static)\s+)*function\s+&?(\w+)\s*\(`)
	phpConst  = regexp.MustCompile(`^[ \t]*(?:(?:final|public|protected|private)\s+)*const\s+(?:[\w|?\\]+\s+)?([A-Z]\w*)\s*=`)
	phpFQCN   = regexp.MustCompile(`\\?[A-Z]\w*(?:\\\w+)+`)
	phpTable  = regexp.MustCompile(`\$table\s*=\s*['"](\w+)['"]`)
	phpInc    = regexp.MustCompile(`\b(?:require|include)(?:_once)?\b[^;'"\n]*['"]([^'"\n]+\.php)['"]`)
	phpPart   = regexp.MustCompile(`\bget_template_part\(\s*['"]([^'"\n]+)['"](?:\s*,\s*['"]([^'"\n]+)['"])?`)
	testURL   = regexp.MustCompile(`->(get|post|put|patch|delete)(?:Json)?\(\s*(?:'(/?[^'\n]*)'|"(/?[^"\n]*)")`)
	phpVar    = regexp.MustCompile(`\{\$[^{}]+\}|\$\w+(?:->\w+)*`)
	bladeInc  = regexp.MustCompile(`@(?:extends|include|includeIf|includeFirst|component|each|livewire)\(\s*\[?\s*['"]([\w.\-/:]+)['"]|@include(?:When|Unless)\([^,\n]+,\s*['"]([\w.\-/:]+)['"]`)
	bladeComp = regexp.MustCompile(`<x-([a-z][\w.\-]*)`)
	bladeCmt  = regexp.MustCompile(`\{\{--([\s\S]*?)--\}\}`)
)

// notBefore reports whether a bare class name at i is really a member, variable or declaration.
func notBefore(s string, i int) bool {
	if i == 0 {
		return false
	}
	if c := s[i-1]; word(c) || c == '\\' || c == '$' || c == '>' || c == ':' && i > 1 && s[i-2] == ':' {
		return true
	}
	for _, kw := range [...]string{"function ", "class ", "interface ", "trait ", "enum ", "const ", "case ", "namespace "} {
		if strings.HasSuffix(s[:i], kw) {
			return true
		}
	}
	return false
}

var phpModifiers = wordSet("abstract|final|readonly|public|protected|private|static")

// phpStarts returns a filter for lines that begin with a modifier or with one of the words.
func phpStarts(words ...string) func(string, string) bool {
	return func(l, _ string) bool {
		l = strings.TrimLeft(l, " \t")
		n := 0
		for n < len(l) && ascii(l[n]) {
			n++
		}
		return n > 0 && (slices.Contains(words, l[:n]) || phpModifiers[l[:n]])
	}
}

func parsePHP(f *File, src string) {
	code, bare := blank(src, true)
	ix := newLineIndex(src)
	if m := near(phpNS, bare, 200, "namespace"); m != nil {
		f.Namespace = group(bare, m[0], 1)
	}
	match := braces(bare)
	left := 4 * len(bare)         // in broken code no header may end, and each would be read to the end of the file
	block := func(from int) int { // end line of the body that opens after from
		depth := 0
		for i := from; i < len(bare) && left > 0; i++ {
			left--
			switch bare[i] {
			case '(', '[':
				depth++
			case ')', ']':
				depth--
			case ';':
				if depth <= 0 {
					return ix.at(i)
				}
			case '{':
				if depth <= 0 {
					if e, ok := match[i]; ok {
						return ix.at(e)
					}
					return f.Lines
				}
			}
		}
		return ix.at(from)
	}
	for _, m := range onLines(phpClass, bare, math.MaxInt, phpStarts("class", "interface", "trait", "enum")) {
		n := bare[m[4]:m[5]]
		if f.Role == "" && len(f.Classes) < 20 {
			f.Role = docBefore(src, m[2])
		}
		f.Classes = append(f.Classes, n)
		f.Syms = append(f.Syms, Symbol{n, "class", "", ix.at(m[2]), block(m[5])})
	}
	for _, m := range onLines(phpFunc, bare, math.MaxInt, phpStarts("function")) {
		if n := bare[m[2]:m[3]]; n != "__construct" {
			f.Syms = append(f.Syms, Symbol{n, "func", "", ix.at(m[2]), block(m[3])})
		}
	}
	for _, m := range onLines(phpConst, bare, math.MaxInt, phpStarts("const")) {
		f.Syms = append(f.Syms, Symbol{bare[m[2]:m[3]], "const", "", ix.at(m[2]), block(m[3])})
	}

	imported := map[string]string{}
	uses := near(phpUse, bare, 4000, "\nuse ", "\nuse\t")
	for _, m := range uses {
		for _, u := range splitUse(group(bare, m, 1)) {
			imported[u.alias] = u.name
			f.Refs = append(f.Refs, Ref{Kind: Class, Name: u.name})
		}
	}
	for _, m := range near(phpFQCN, bare, 0, "\\") {
		n := bare[m[0]:m[1]]
		if m[0] > 0 && (word(bare[m[0]-1]) || bare[m[0]-1] == '$' || bare[m[0]-1] == '\\') || strings.TrimPrefix(n, "\\") == f.Namespace {
			continue
		}
		for len(uses) > 0 && uses[0][1] <= m[0] {
			uses = uses[1:]
		}
		if len(uses) > 0 && uses[0][0] <= m[0] {
			continue // handled above
		}
		if e := m[1]; e < len(bare) && (bare[e] == '{' || strings.HasPrefix(bare[e:], "\\{")) {
			continue // grouped use
		}
		if n[0] != '\\' { // relative to an import or to the namespace
			head, rest, _ := strings.Cut(n, "\\")
			if base, ok := imported[head]; ok {
				n = base + "\\" + rest
			} else if f.Namespace != "" {
				f.Refs = append(f.Refs, Ref{Class, n, "maybe"}) // an indented import
				n = f.Namespace + "\\" + n
			}
		}
		f.Refs = append(f.Refs, Ref{Kind: Class, Name: strings.TrimPrefix(n, "\\")})
	}
	seen := map[string]bool{}
	for i := 0; i < len(bare); i++ {
		if !word(bare[i]) {
			continue
		}
		a := i
		for i < len(bare) && word(bare[i]) {
			i++
		}
		n := bare[a:i]
		if n[0] < 'A' || n[0] > 'Z' || seen[n] || imported[n] != "" || notBefore(bare, a) || i < len(bare) && bare[i] == '\\' {
			continue
		}
		seen[n] = true
		f.Refs = append(f.Refs, Ref{Kind: SameNS, Name: n})
	}
	phpStrings(f, code)
	if m := phpTable.FindStringSubmatch(code); m != nil {
		f.Table = m[1]
	}
	if strings.HasPrefix(f.Path, "routes/") || strings.Contains(f.Path, "/routes/") {
		parseRoutes(f, code, imported)
	}
}

type use struct{ alias, name string }

// splitUse reads the body of a use statement, including grouped imports.
func splitUse(s string) []use {
	prefix := ""
	if i := strings.IndexByte(s, '{'); i >= 0 {
		prefix = strings.TrimSpace(s[:i])
		s = strings.TrimSuffix(strings.TrimSpace(s[i+1:]), "}")
	}
	if strings.HasPrefix(prefix+s, "function ") || strings.HasPrefix(prefix+s, "const ") {
		return nil
	}
	var out []use
	for _, p := range strings.Split(s, ",") {
		w := strings.Fields(p)
		if len(w) == 0 {
			continue
		}
		n := strings.TrimPrefix(prefix+w[0], "\\")
		a := n[strings.LastIndexByte(n, '\\')+1:]
		if len(w) == 3 && strings.EqualFold(w[1], "as") {
			a = w[2]
		}
		out = append(out, use{a, n})
	}
	return out
}

// docBefore returns the first sentence of the comment that stands directly above position i.
func docBefore(src string, i int) string {
	head := src[:i]
	for again := true; again; { // attributes and modifiers stand between the two
		head = strings.TrimRight(head, " \t\r\n")
		again = false
		if k := wordBefore(head, len(head)); phpModifiers[head[k:]] {
			head, again = head[:k], true
		} else if strings.HasSuffix(head, "]") {
			line := strings.LastIndexByte(head, '\n') + 1
			if k := strings.Index(head[line:], "#["); k >= 0 {
				head, again = head[:line+k], true
			}
		}
	}
	head, ok := strings.CutSuffix(head, "*/")
	a := strings.LastIndex(head, "/**")
	if !ok || a < 0 {
		return ""
	}
	return firstSentence(head[a+3:])
}

func pathChar(c byte) bool {
	return word(c) && c < 0x80 || c == '.' || c == '-' || c == '/' || c == ':'
}

// dotted reports whether s is a lower-case name with at least one dot, as "mail.welcome".
func dotted(s string) bool {
	return s[0] >= 'a' && s[0] <= 'z' && strings.IndexByte(s, '.') > 0 && names(s)
}

// names reports whether s consists of plain names separated by single dots.
func names(s string) bool {
	return !strings.ContainsAny(s, "/:") && !strings.Contains(s, "..") && s[0] != '.' && s[len(s)-1] != '.'
}

// phpStrings collects references that live in string arguments. It looks at
// every string once and decides by the text in front of it.
func phpStrings(f *File, s string) {
	var found [DocPath + 1][]string
	inRoutes, inConfig := strings.HasPrefix(f.Path, "routes/"), strings.HasPrefix(f.Path, "config/")
	for i := 0; i < len(s); i++ {
		if s[i] != '\'' && s[i] != '"' {
			continue
		}
		j := i + 1
		for j < len(s) && pathChar(s[j]) {
			j++
		}
		if j < len(s) && s[j] == '\\' { // 'App\Models\Order' or "App\\Models\\Order::total"
			for j < len(s) && (ascii(s[j]) || s[j] == '\\') {
				j++
			}
			n := strings.TrimPrefix(strings.ReplaceAll(s[i+1:j], `\\`, `\`), `\`)
			if n != "" && n[0] >= 'A' && n[0] <= 'Z' && j < len(s) && (s[j] == s[i] || s[j] == ':') {
				f.Refs = append(f.Refs, Ref{Class, n, "maybe"})
			}
			continue
		}
		if j == i+1 {
			continue
		}
		str := s[i+1 : j]
		closed := j < len(s) && (s[j] == '\'' || s[j] == '"')
		if closed && dotted(str) {
			found[MaybeView] = append(found[MaybeView], str)
		}
		k := before(s, i)
		list := k >= 0 && s[k] == '['
		if list {
			k = before(s, k)
		}
		if k < 0 {
			continue
		}
		a := wordBefore(s, k)
		fn, lead := s[a:k], s[max(0, a-9):a]
		switch {
		case s[k] == ':' && closed && !list:
			if (fn == "view" || fn == "markdown" || fn == "html" || fn == "text") && names(str) {
				found[View] = append(found[View], str)
			}
			continue
		case s[k] != '(' || fn == "":
			continue
		case fn == "config" && !inConfig:
			if n, _, _ := strings.Cut(str, "."); (closed || len(n) < len(str)) && n != "" && !strings.ContainsAny(n, "/:") {
				found[Config] = append(found[Config], n)
			}
			continue
		case list || !closed:
			continue
		}
		member := strings.HasSuffix(lead, "->")
		switch {
		case fn == "render" && strings.HasSuffix(lead, "Inertia::"), fn == "inertia", fn == "component" && member:
			if !strings.ContainsAny(str, ".:") {
				found[Page] = append(found[Page], str)
			}
		case fn == "view", fn == "make" && strings.HasSuffix(lead, "View::"), strings.HasSuffix(fn, "loadView"), member && (fn == "markdown" || fn == "text"):
			found[View] = append(found[View], str)
		case fn == "route", fn == "to_route", fn == "signedRoute", fn == "temporarySignedRoute":
			if !inRoutes && !strings.ContainsAny(str, "/:") {
				found[RouteName] = append(found[RouteName], str)
			}
		case (fn == "create" || fn == "table") && strings.HasSuffix(lead, "Schema::"):
			if !strings.ContainsAny(str, ".-/:") {
				found[Table] = append(found[Table], str)
			}
		}
	}
	for _, m := range near(phpInc, s, 0, "require", "include") {
		found[Include] = append(found[Include], group(s, m, 1))
	}
	for _, m := range near(phpPart, s, 300, "get_template_part") {
		if v := group(s, m, 2); v != "" {
			found[Include] = append(found[Include], group(s, m, 1)+"-"+v+".php")
		}
		found[Include] = append(found[Include], group(s, m, 1)+".php")
	}
	for _, k := range [...]RefKind{Page, View, MaybeView, RouteName, Config, Table, Include} { // named views come before guesses
		for _, n := range found[k] {
			f.Refs = append(f.Refs, Ref{Kind: k, Name: n})
		}
	}
	if f.Test {
		for _, m := range near(testURL, s, 300, "->get", "->post", "->put", "->patch", "->delete") {
			if u := phpVar.ReplaceAllString(group(s, m, 2)+group(s, m, 3), "1"); !strings.Contains(u, "://") {
				f.Refs = append(f.Refs, Ref{URL, "/" + strings.TrimPrefix(u, "/"), group(s, m, 1)})
			}
		}
	}
}

func parseBlade(f *File, src string) {
	if m := bladeCmt.FindStringSubmatchIndex(src); m != nil && strings.TrimSpace(src[:m[0]]) == "" {
		f.Role = firstSentence(src[m[2]:m[3]])
	}
	s := bladeCmt.ReplaceAllStringFunc(src, func(c string) string { return strings.Repeat("\n", strings.Count(c, "\n")) })
	for _, m := range near(bladeInc, s, 300, "@extends", "@include", "@component", "@each", "@livewire") {
		f.Refs = append(f.Refs, Ref{Kind: View, Name: group(s, m, 1) + group(s, m, 2)})
	}
	for _, m := range near(bladeComp, s, 0, "<x-") {
		f.Refs = append(f.Refs, Ref{Kind: Component, Name: strings.TrimRight(group(s, m, 1), ".-")})
	}
	for _, m := range near(phpFQCN, s, 0, "\\") {
		f.Refs = append(f.Refs, Ref{Kind: Class, Name: strings.TrimPrefix(s[m[0]:m[1]], "\\")})
	}
	phpStrings(f, s)
}

var (
	routeCall   = regexp.MustCompile(`Route::(?:[\s\S]*?->)?(get|post|put|patch|delete|options|any|match|resource|apiResource|resources|apiResources|singleton|inertia|view|redirect|permanentRedirect|livewire)\(([\s\S]*)$`)
	routeVerbs  = regexp.MustCompile(`^\s*\[[^\]]*\]\s*,`)
	routeURI    = regexp.MustCompile(`^\s*['"]([^'"]*)['"]`)
	routeAct    = regexp.MustCompile(`\[\s*([\w\\]+)::class\s*,\s*['"](\w+)['"]\s*\]`)
	routeInv    = regexp.MustCompile(`,\s*([\w\\]+)::class`)
	routeOld    = regexp.MustCompile(`,\s*['"]([\w\\]+)@\w+['"]`)
	routeStr    = regexp.MustCompile(`,\s*['"](\w+)['"]`)
	routeNm     = regexp.MustCompile(`->name\(\s*['"]([^'"]+)['"]\)`)
	routeTgt    = regexp.MustCompile(`^[^,]*,\s*['"]([^'"]+)['"]`)
	routeGroup  = regexp.MustCompile(`->group\(\s*(?:static\s+)?(?:function|fn)|Route::group\(`)
	groupPrefix = regexp.MustCompile(`(?:\bprefix\(\s*|['"]prefix['"]\s*=>\s*)['"]([^'"]+)['"]`)
	groupName   = regexp.MustCompile(`(?:\b(?:name|as)\(\s*|['"]as['"]\s*=>\s*)['"]([^'"]+)['"]`)
	groupCtrl   = regexp.MustCompile(`\bcontroller\(\s*([\w\\]+)::class`)
)

// parseRoutes walks a Laravel route file statement by statement and keeps the
// prefix, name and controller of the groups that surround each route.
func parseRoutes(f *File, code string, imported map[string]string) {
	type group struct {
		prefix, name, ctrl string
		depth              int
	}
	base := ""
	if strings.HasSuffix(f.Path, "routes/api.php") {
		base = "api"
	}
	stack := []group{{prefix: base, depth: -1}}
	depth := 0
	var stmt strings.Builder
	class := func(n string) string {
		n = strings.TrimPrefix(n, "\\")
		if v, ok := imported[n]; ok {
			return v
		}
		return n
	}
	finish := func() {
		m := routeCall.FindStringSubmatch(stmt.String())
		stmt.Reset()
		if m == nil {
			return
		}
		verb, rest, top := m[1], m[2], stack[len(stack)-1]
		if verb == "match" {
			rest = routeVerbs.ReplaceAllString(rest, "")
		}
		r := Route{Verb: verb}
		if u := routeURI.FindStringSubmatch(rest); u != nil {
			r.URI = joinURI(top.prefix, u[1])
		}
		if a := routeAct.FindStringSubmatch(rest); a != nil {
			r.Class = class(a[1])
		} else if a := routeInv.FindStringSubmatch(rest); a != nil {
			r.Class = class(a[1])
		} else if a := routeOld.FindStringSubmatch(rest); a != nil {
			r.Class = class(a[1])
			if !strings.Contains(r.Class, "\\") || !strings.HasPrefix(r.Class, "App\\") {
				r.Class = "App\\Http\\Controllers\\" + r.Class
			}
		} else if t := routeTgt.FindStringSubmatch(rest); t != nil && (verb == "inertia" || verb == "view") {
			if verb == "view" {
				r.View = t[1]
			} else {
				r.Page = t[1]
			}
		} else if top.ctrl != "" && routeStr.MatchString(rest) {
			r.Class = top.ctrl
		}
		if nm := routeNm.FindAllStringSubmatch(rest, -1); nm != nil {
			r.Name = top.name + nm[len(nm)-1][1]
		}
		f.Routes = append(f.Routes, r)
	}
	for i := 0; i < len(code); i++ {
		switch ch := code[i]; ch {
		case '\'', '"':
			j := i + 1
			for j < len(code) && code[j] != ch {
				if code[j] == '\\' {
					j++
				}
				j++
			}
			j = min(j+1, len(code))
			stmt.WriteString(code[i:j])
			i = j - 1
		case ';':
			finish()
		case '{':
			s := stmt.String()
			if routeGroup.MatchString(s) {
				g := stack[len(stack)-1]
				g.depth = depth
				for _, m := range groupPrefix.FindAllStringSubmatch(s, -1) {
					g.prefix = strings.TrimPrefix(joinURI(g.prefix, m[1]), "/")
				}
				for _, m := range groupName.FindAllStringSubmatch(s, -1) {
					g.name += m[1]
				}
				if m := groupCtrl.FindStringSubmatch(s); m != nil {
					g.ctrl = class(m[1])
				}
				stack = append(stack, g)
				stmt.Reset()
			} else if strings.Contains(s, "Route::") {
				finish()
			} else {
				stmt.Reset()
			}
			depth++
		case '}':
			depth--
			if len(stack) > 1 && stack[len(stack)-1].depth == depth {
				stack = stack[:len(stack)-1]
			}
			stmt.Reset()
		default:
			stmt.WriteByte(ch)
		}
	}
}

func joinURI(a, b string) string {
	a, b = strings.Trim(a, "/"), strings.Trim(b, "/")
	switch {
	case a == "":
		return "/" + b
	case b == "":
		return "/" + a
	}
	return "/" + a + "/" + b
}
