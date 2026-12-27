package extract

import (
	"regexp"
	"strings"
)

var (
	phpNS     = regexp.MustCompile(`(?m)^\s*(?:<\?php\s+)?namespace\s+([\w\\]+)\s*[;{]`)
	phpUse    = regexp.MustCompile(`(?m)^use\s+([^;(]+);`)
	phpClass  = regexp.MustCompile(`(?m)^[ \t]*(?:(?:abstract|final|readonly)\s+)*(class|interface|trait|enum)\s+(\w+)`)
	phpFunc   = regexp.MustCompile(`(?m)^[ \t]*(?:(?:abstract|final|public|protected|private|static)\s+)*function\s+&?(\w+)\s*\(`)
	phpConst  = regexp.MustCompile(`(?m)^[ \t]*(?:(?:final|public|protected|private)\s+)*const\s+(?:[\w|?\\]+\s+)?([A-Z]\w*)\s*=`)
	phpFQCN   = regexp.MustCompile(`\\?[A-Z]\w*(?:\\\w+)+`)
	phpBare   = regexp.MustCompile(`[A-Z]\w*`)
	phpDoc    = regexp.MustCompile(`/\*\*([\s\S]*?)\*/\s*(?:#\[[^\n]*\]\s*)*(?:(?:abstract|final|readonly)\s+)*(?:class|interface|trait|enum)\s`)
	phpTable  = regexp.MustCompile(`\$table\s*=\s*['"](\w+)['"]`)
	phpSchema = regexp.MustCompile(`Schema::(?:create|table)\(\s*['"](\w+)['"]`)
	phpConfig = regexp.MustCompile(`\bconfig\(\s*\[?\s*['"]([\w\-]+)[.'"]`)
	phpRoute  = regexp.MustCompile(`\b(?:route|to_route|signedRoute|temporarySignedRoute)\(\s*['"]([\w.\-]+)['"]`)
	phpView   = regexp.MustCompile(`(?:\bview|View::make|loadView|->view|->markdown|->text)\(\s*['"]([\w.\-/:]+)['"]|\b(?:view|markdown|html|text):\s*['"]([\w\-]+(?:\.[\w\-]+)*)['"]`)
	phpDotted = regexp.MustCompile(`['"]([a-z][\w\-]*(?:\.[\w\-]+)+)['"]`)
	phpPage   = regexp.MustCompile(`(?:Inertia::render|\binertia|->component)\(\s*['"]([\w/\-]+)['"]`)
	phpInc    = regexp.MustCompile(`\b(?:require|include)(?:_once)?\b[^;'"\n]*['"]([^'"\n]+\.php)['"]`)
	phpPart   = regexp.MustCompile(`\bget_template_part\(\s*['"]([^'"\n]+)['"](?:\s*,\s*['"]([^'"\n]+)['"])?`)
	testURL   = regexp.MustCompile(`->(get|post|put|patch|delete)(?:Json)?\(\s*(?:'(/?[^'\n]*)'|"(/?[^"\n]*)")`)
	phpVar    = regexp.MustCompile(`\{\$[^}]+\}|\$\w+(?:->\w+)*`)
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

func parsePHP(f *File, src string) {
	code, bare := blank(src, true)
	ix := newLineIndex(src)
	if m := phpDoc.FindStringSubmatch(src); m != nil {
		if i := strings.LastIndex(m[1], "/**"); i >= 0 {
			m[1] = m[1][i+3:]
		}
		f.Role = firstSentence(m[1])
	}
	if m := phpNS.FindStringSubmatch(bare); m != nil {
		f.Namespace = m[1]
	}
	match := braces(bare)
	block := func(from int) int { // end line of the body that opens after from
		depth := 0
		for i := from; i < len(bare); i++ {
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
	for _, m := range phpClass.FindAllStringSubmatchIndex(bare, -1) {
		n := bare[m[4]:m[5]]
		f.Classes = append(f.Classes, n)
		f.Syms = append(f.Syms, Symbol{n, "class", ix.at(m[2]), block(m[5])})
	}
	for _, m := range phpFunc.FindAllStringSubmatchIndex(bare, -1) {
		if n := bare[m[2]:m[3]]; n != "__construct" {
			f.Syms = append(f.Syms, Symbol{n, "func", ix.at(m[2]), block(m[3])})
		}
	}
	for _, m := range phpConst.FindAllStringSubmatchIndex(bare, -1) {
		f.Syms = append(f.Syms, Symbol{bare[m[2]:m[3]], "const", ix.at(m[2]), block(m[3])})
	}

	imported := map[string]string{}
	for _, m := range phpUse.FindAllStringSubmatch(bare, -1) {
		for _, u := range splitUse(m[1]) {
			imported[u.alias] = u.name
			f.Refs = append(f.Refs, Ref{Kind: Class, Name: u.name})
		}
	}
	for _, m := range phpFQCN.FindAllStringIndex(bare, -1) {
		n := bare[m[0]:m[1]]
		if m[0] > 0 && (word(bare[m[0]-1]) || bare[m[0]-1] == '$' || bare[m[0]-1] == '\\') || strings.TrimPrefix(n, "\\") == f.Namespace {
			continue
		}
		if n[0] != '\\' { // relative to an import or to the namespace
			head, rest, _ := strings.Cut(n, "\\")
			if base, ok := imported[head]; ok {
				n = base + "\\" + rest
			}
		}
		if e := m[1]; e < len(bare) && (bare[e] == '{' || strings.HasPrefix(bare[e:], "\\{")) {
			continue // grouped use, handled above
		}
		f.Refs = append(f.Refs, Ref{Kind: Class, Name: strings.TrimPrefix(n, "\\")})
	}
	seen := map[string]bool{}
	for _, m := range phpBare.FindAllStringIndex(bare, -1) {
		n := bare[m[0]:m[1]]
		if seen[n] || imported[n] != "" || notBefore(bare, m[0]) || m[1] < len(bare) && bare[m[1]] == '\\' {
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

// phpStrings collects references that live in string arguments.
func phpStrings(f *File, s string) {
	add := func(k RefKind, n string) { f.Refs = append(f.Refs, Ref{Kind: k, Name: n}) }
	for _, m := range phpPage.FindAllStringSubmatch(s, -1) {
		add(Page, m[1])
	}
	for _, m := range phpView.FindAllStringSubmatch(s, -1) {
		add(View, m[1]+m[2])
	}
	for _, m := range phpDotted.FindAllStringSubmatch(s, -1) {
		add(MaybeView, m[1])
	}
	if !strings.HasPrefix(f.Path, "routes/") {
		for _, m := range phpRoute.FindAllStringSubmatch(s, -1) {
			add(RouteName, m[1])
		}
	}
	if !strings.HasPrefix(f.Path, "config/") {
		for _, m := range phpConfig.FindAllStringSubmatch(s, -1) {
			add(Config, m[1])
		}
	}
	for _, m := range phpSchema.FindAllStringSubmatch(s, -1) {
		add(Table, m[1])
	}
	for _, m := range phpInc.FindAllStringSubmatch(s, -1) {
		add(Include, m[1])
	}
	for _, m := range phpPart.FindAllStringSubmatch(s, -1) {
		if m[2] != "" {
			add(Include, m[1]+"-"+m[2]+".php")
		}
		add(Include, m[1]+".php")
	}
	if IsTest(f.Path) {
		for _, m := range testURL.FindAllStringSubmatch(s, -1) {
			if u := phpVar.ReplaceAllString(m[2]+m[3], "1"); !strings.Contains(u, "://") {
				f.Refs = append(f.Refs, Ref{URL, "/" + strings.TrimPrefix(u, "/"), m[1]})
			}
		}
	}
}

func parseBlade(f *File, src string) {
	if m := bladeCmt.FindStringSubmatchIndex(src); m != nil && strings.TrimSpace(src[:m[0]]) == "" {
		f.Role = firstSentence(src[m[2]:m[3]])
	}
	s := bladeCmt.ReplaceAllStringFunc(src, func(c string) string { return strings.Repeat("\n", strings.Count(c, "\n")) })
	for _, m := range bladeInc.FindAllStringSubmatch(s, -1) {
		f.Refs = append(f.Refs, Ref{Kind: View, Name: m[1] + m[2]})
	}
	for _, m := range bladeComp.FindAllStringSubmatch(s, -1) {
		f.Refs = append(f.Refs, Ref{Kind: Component, Name: strings.TrimRight(m[1], ".-")})
	}
	for _, m := range phpFQCN.FindAllString(s, -1) {
		f.Refs = append(f.Refs, Ref{Kind: Class, Name: strings.TrimPrefix(m, "\\")})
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
