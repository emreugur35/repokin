package extract

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"regexp"
	"strconv"
	"strings"
)

var (
	goVersion = regexp.MustCompile(`^v\d+$`)
	goDecl    = regexp.MustCompile(`^(func|type|var|const)\s+(?:\(\s*(?:\w+\s+)?\*?(\w+)[^)]*\)\s*)?(\w+)`)
)

// everyday holds method names that say nothing about the package, because values of the standard library have them too.
var everyday = wordSet("Add|Addr|Clone|Close|Equal|Error|Get|Header|Lock|Read|Reset|Set|Size|Start|Stop|String|Value|Write|WriteTo")

// parseGo uses the parser of the standard library. Broken files give a partial
// tree; only a file without a package clause gives nothing.
func parseGo(f *File, src string) {
	fset := token.NewFileSet()
	t, err := parser.ParseFile(fset, "", src, parser.ParseComments|parser.AllErrors) // without AllErrors, ten errors empty the tree
	if t == nil || t.Name == nil {
		return
	}
	at := func(p token.Pos) int { return min(max(1, fset.PositionFor(p, false).Line), f.Lines) }
	f.Namespace = strings.TrimSuffix(t.Name.Name, "_test")
	if t.Doc != nil {
		f.Role = firstSentence(t.Doc.Text())
	}
	sym := func(name, kind, in string, n ast.Node, doc *ast.CommentGroup) {
		if name == "_" {
			return
		}
		f.Syms = append(f.Syms, Symbol{Name: name, Kind: kind, In: in, Start: at(n.Pos()), End: max(at(n.Pos()), at(n.End()-1))})
		if f.Role == "" && doc != nil && (kind == "func" || kind == "type") {
			f.Role = firstSentence(doc.Text())
		}
	}
	for _, d := range t.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			in := ""
			if d.Recv != nil && len(d.Recv.List) > 0 {
				in = receiver(d.Recv.List[0].Type)
			}
			sym(d.Name.Name, "func", in, d, d.Doc)
		case *ast.GenDecl:
			for _, s := range d.Specs {
				var n ast.Node = s
				if !d.Lparen.IsValid() {
					n = d // include the keyword of a single declaration
				}
				switch s := s.(type) {
				case *ast.TypeSpec:
					doc := s.Doc
					if doc == nil {
						doc = d.Doc
					}
					sym(s.Name.Name, "type", "", n, doc)
				case *ast.ValueSpec:
					for _, v := range s.Names {
						sym(v.Name, "const", "", n, nil)
					}
				}
			}
		}
	}
	if err != nil {
		f.Syms = goLines(f.Syms, strings.Split(src, "\n"))
	}
	imports := map[string]string{}
	for _, s := range t.Imports {
		p, err := strconv.Unquote(s.Path.Value)
		if err != nil {
			continue
		}
		name := path.Base(p)
		if goVersion.MatchString(name) {
			name = path.Base(path.Dir(p))
		}
		if s.Name != nil {
			name = s.Name.Name
		}
		imports[name] = p
		f.Refs = append(f.Refs, Ref{Kind: GoName, Name: p + "#"})
	}
	test := f.Test
	ast.Inspect(t, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			if x, ok := n.X.(*ast.Ident); ok && x.Obj == nil {
				if p, ok := imports[x.Name]; ok {
					f.Refs = append(f.Refs, Ref{Kind: GoName, Name: p + "#" + n.Sel.Name})
					return false
				}
			}
		case *ast.CallExpr:
			if s, ok := n.Fun.(*ast.SelectorExpr); ok && !everyday[s.Sel.Name] && !library(s.X, imports) {
				f.Refs = append(f.Refs, Ref{Kind: GoMember, Name: s.Sel.Name}) // not for a field: another type often has a method of that name
			}
			goRoute(f, n)
		case *ast.BasicLit:
			if test && n.Kind == token.STRING && len(n.Value) > 3 && n.Value[1] == '/' && letter(n.Value[2]) {
				f.Refs = append(f.Refs, Ref{Kind: URL, Name: strings.Trim(n.Value, "\"`")})
			}
		}
		return true
	})
	for _, u := range t.Unresolved {
		if imports[u.Name] == "" {
			f.Refs = append(f.Refs, Ref{Kind: GoName, Name: "#" + u.Name})
		}
	}
}

// library reports whether x is a package or a parameter with a type of the standard library, as in w.Header().
func library(x ast.Expr, imports map[string]string) bool {
	id, ok := x.(*ast.Ident)
	if !ok {
		return false
	}
	if id.Obj == nil {
		return imports[id.Name] != ""
	}
	p, ok := id.Obj.Decl.(*ast.Field)
	if !ok {
		return false
	}
	t := p.Type
	if s, ok := t.(*ast.StarExpr); ok {
		t = s.X
	}
	s, ok := t.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, ok = s.X.(*ast.Ident)
	return ok && imports[id.Name] != "" && !strings.Contains(imports[id.Name], ".")
}

// goLines repairs the symbols of a file in the middle of an edit. The parser takes
// what follows a missing "}" for a part of the function, but formatted code
// starts every declaration at the left edge.
func goLines(syms []Symbol, lines []string) []Symbol {
	out := syms[:0]
	seen := map[int]bool{}
	for _, y := range syms {
		if y.Kind != "func" {
			out = append(out, y)
			seen[y.Start] = true
		}
	}
	for i, l := range lines {
		m := goDecl.FindStringSubmatch(l)
		if m == nil || seen[i+1] || m[3] == "_" {
			continue
		}
		kind := m[1]
		if kind == "var" {
			kind = "const"
		}
		out = append(out, Symbol{Name: m[3], Kind: kind, In: m[2], Start: i + 1, End: blockEnd(lines, i+1, "")})
	}
	return out
}

// receiver returns the type name of a method receiver such as *Index[T].
func receiver(e ast.Expr) string {
	for {
		switch t := e.(type) {
		case *ast.StarExpr:
			e = t.X
		case *ast.ParenExpr:
			e = t.X
		case *ast.IndexExpr:
			e = t.X
		case *ast.IndexListExpr:
			e = t.X
		case *ast.Ident:
			return t.Name
		default:
			return ""
		}
	}
}

// goRoute recognises mux.HandleFunc("GET /x", h), r.Get("/x", h) and the like.
func goRoute(f *File, c *ast.CallExpr) {
	s, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || len(c.Args) < 2 {
		return
	}
	verb := strings.ToLower(s.Sel.Name)
	switch verb {
	case "handle", "handlefunc":
		verb = ""
	case "get", "post", "put", "patch", "delete":
	default:
		return
	}
	lit, ok := c.Args[0].(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return
	}
	uri, err := strconv.Unquote(lit.Value)
	if err != nil {
		return
	}
	if m, p, ok := strings.Cut(uri, " "); ok {
		verb, uri = strings.ToLower(m), p
	}
	f.selfRoute(verb, uri)
}

// selfRoute records a URL that this file answers itself.
func (f *File) selfRoute(verb, uri string) {
	if strings.HasPrefix(uri, "/") && !strings.ContainsAny(uri, " \n") {
		f.Routes = append(f.Routes, Route{Verb: verb, URI: params(uri), Self: true})
	}
}

// params writes the URL parameters of all frameworks as {name}.
func params(uri string) string {
	if !strings.ContainsAny(uri, ":<*") {
		return uri
	}
	seg := strings.Split(uri, "/")
	for i, s := range seg {
		if s != "" && (s[0] == ':' || s[0] == '*' || s[0] == '<' && strings.HasSuffix(s, ">")) {
			n := strings.Trim(s, ":*<>?")
			seg[i] = "{" + n[strings.LastIndexByte(n, ':')+1:] + "}"
		}
	}
	return strings.Join(seg, "/")
}
