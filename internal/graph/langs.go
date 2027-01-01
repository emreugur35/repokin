package graph

import (
	"path"
	"regexp"
	"strings"

	x "repokin/internal/extract"
)

// Env is what the project files of a repository say about its import names.
type Env struct {
	Aliases  []Alias
	Modules  []Module // Go modules
	Packages []Module // JavaScript packages of a workspace
	Crates   []Module // Rust crates
}

// Alias maps a JS import prefix such as "@/" to a folder, for files below Scope.
type Alias struct{ Scope, Prefix, Dir string }

// Module is a named folder: the module path of a go.mod or the name in a package.json.
type Module struct{ Name, Dir string }

// within reports whether path p lies in folder dir; "" is the whole repository.
func within(p, dir string) bool {
	return dir == "" || dir == "." || strings.HasPrefix(p, dir+"/")
}

// resolver finds files for the references of languages other than PHP and JavaScript.
type resolver struct {
	g        *Graph
	env      Env
	bySuffix map[string][]int
	goPkg    map[string]map[string]int // folder and package, then top-level name
	goDirs   map[string][]string       // folder, then its keys of goPkg
	goMeth   map[string][]int          // files that declare a method, by name
	types    map[string]map[string]int // language, then type name; -1 when ambiguous
	crates   map[string]string         // crate name to source folder
	uses     map[int]map[string]string // Rust file, then the names it has from elsewhere, with their paths
	targets  map[string]bool           // folders in which every file is a crate, such as tests
	tpl      map[string]int            // template path without folder and extension
}

func newResolver(g *Graph, env Env, bySuffix map[string][]int) *resolver {
	r := &resolver{g: g, env: env, bySuffix: bySuffix, goPkg: map[string]map[string]int{}, goDirs: map[string][]string{}, goMeth: map[string][]int{}, types: map[string]map[string]int{}, crates: map[string]string{}, uses: map[int]map[string]string{}, targets: map[string]bool{}, tpl: map[string]int{}}
	for i, f := range g.Files {
		switch f.Lang {
		case "template":
			for _, d := range [...]string{"templates/", "views/"} {
				if k := strings.LastIndex("/"+f.Path, "/"+d); k >= 0 {
					n := f.Path[k+len(d):]
					b := path.Base(n)
					b, _, _ = strings.Cut(b, ".")
					r.tpl[path.Join(path.Dir(n), b)] = i
				}
			}
		case "go":
			k := path.Dir(f.Path) + " " + f.Namespace
			m := r.goPkg[k]
			if m == nil {
				m = map[string]int{}
				r.goPkg[k] = m
			}
			for _, s := range f.Syms {
				if s.In != "" {
					if l := r.goMeth[s.Name]; len(l) == 0 || l[len(l)-1] != i {
						r.goMeth[s.Name] = append(l, i)
					}
				} else if g.owns(m, s.Name, s.Name, i) {
					m[s.Name] = i
				}
			}
		case "ruby", "swift", "elixir":
			for _, n := range f.Types {
				k := f.Lang
				if named(f, n) {
					k += " named"
				}
				m := r.types[k]
				if m == nil {
					m = map[string]int{}
					r.types[k] = m
				}
				if o, ok := m[n]; ok && o != i {
					m[n] = -1
				} else {
					m[n] = i
				}
			}
		}
	}
	for _, k := range sorted(r.goPkg) {
		d := k[:strings.LastIndexByte(k, ' ')]
		r.goDirs[d] = append(r.goDirs[d], k)
	}
	for _, c := range env.Crates {
		for _, d := range [...]string{"tests", "examples", "benches", "src/bin"} {
			r.targets[path.Join(c.Dir, d)] = true
		}
		for _, d := range [...]string{path.Join(c.Dir, "src"), c.Dir} {
			_, lib := g.ByPath[path.Join(d, "lib.rs")]
			if _, bin := g.ByPath[path.Join(d, "main.rs")]; lib || bin {
				r.crates[strings.ReplaceAll(c.Name, "-", "_")] = d
				break
			}
		}
	}
	return r
}

// named reports whether a file has the name of a type: in Ruby order_line.rb holds
// OrderLine, also when a migration or a benchmark has a class with the same name.
func named(f *x.File, n string) bool {
	b := path.Base(f.Path)
	return f.Lang == "ruby" && strings.EqualFold(strings.ReplaceAll(strings.TrimSuffix(b, path.Ext(b)), "_", ""), n)
}

// goDir returns the folder of an import path inside this repository.
func (r *resolver) goDir(p string) (string, bool) {
	best, dir := -1, ""
	for _, m := range r.env.Modules {
		if (p == m.Name || strings.HasPrefix(p, m.Name+"/")) && len(m.Name) > best {
			best, dir = len(m.Name), path.Join(m.Dir, strings.TrimPrefix(p[len(m.Name):], "/"))
		}
	}
	if dir == "" {
		dir = "."
	}
	return dir, best >= 0
}

// goFile adds the links of one Go file. A name leads to the file that declares
// it, so a package of twenty files does not link everything to everything.
func (r *resolver) goFile(i int, add func(Rel, int, int, string)) {
	f := r.g.Files[i]
	dir := path.Dir(f.Path)
	rel := func(r Rel) Rel {
		if f.Test {
			return Tests
		}
		return r
	}
	seen := map[string]bool{dir: true} // packages whose methods can be called here
	hidden := func(t int) bool {       // other packages and the program itself never see the names of a _test.go file
		return strings.HasSuffix(r.g.Files[t].Path, "_test.go") && !strings.HasSuffix(f.Path, "_test.go")
	}
	var imported []string
	for _, ref := range f.Refs {
		if ref.Kind != x.GoName {
			continue
		}
		p, name, _ := strings.Cut(ref.Name, "#")
		if p == "" {
			if t, ok := r.goPkg[dir+" "+f.Namespace][name]; ok && !hidden(t) {
				add(rel(SameNS), i, t, name)
			}
			continue
		}
		d, ok := r.goDir(p)
		if !ok {
			continue
		}
		if !seen[d] {
			seen[d] = true
			imported = append(imported, d)
		}
		if name == "" {
			continue
		}
		for _, k := range append([]string{d + " " + path.Base(p)}, r.goDirs[d]...) { // most packages are named like their folder
			if t, ok := r.goPkg[k][name]; ok && !hidden(t) {
				add(rel(Import), i, t, name)
				break
			}
		}
	}
	for _, d := range imported {
		r.g.Internal++
		if len(r.goDirs[d]) > 0 {
			r.g.Resolved++
		} else {
			r.g.Missing = append(r.g.Missing, f.Path+": "+d)
		}
	}
	for _, ref := range f.Refs { // a method is found by its name when only one visible file has it
		if ref.Kind != x.GoMember {
			continue
		}
		t := -1
		for _, m := range r.goMeth[ref.Name] {
			if m == i {
				t = -1
				break
			}
			if seen[path.Dir(r.g.Files[m].Path)] && !hidden(m) {
				if t >= 0 {
					t = -1
					break
				}
				t = m
			}
		}
		if t >= 0 {
			add(rel(SameNS), i, t, ref.Name)
		}
	}
}

// python resolves "pkg.mod#name". The folder that a module path starts from is
// unknown, so the file itself, its parents and then every folder are tried.
func (r *resolver) python(from, ref string) (t int, internal bool) {
	mod, name, ok := strings.Cut(ref, "#")
	if !ok {
		return r.pyName(from, ref), false
	}
	dir := path.Dir(from)
	dots := len(mod) - len(strings.TrimLeft(mod, "."))
	rest := strings.ReplaceAll(mod[dots:], ".", "/")
	try := func(base string) int {
		p := path.Join(base, rest)
		if name != "" {
			for _, e := range [...]string{".py", "/__init__.py", ".pyi"} {
				if i, ok := r.g.ByPath[path.Join(p, name)+e]; ok {
					return i
				}
			}
		}
		if i, ok := r.g.ByPath[p+".py"]; ok && rest != "" {
			return i
		}
		if i, ok := r.g.ByPath[path.Join(p, "__init__.py")]; ok {
			return r.reexport(i, name, 0)
		}
		return -1
	}
	if dots > 0 {
		for ; dots > 1; dots-- {
			dir = path.Dir(dir)
		}
		return try(dir), true
	}
	for d := dir; ; d = path.Dir(d) {
		// Inside a package a plain name is never the file next to it: "import typing"
		// means the library, also when the package has a typing.py.
		if _, pkg := r.g.ByPath[path.Join(d, "__init__.py")]; !pkg || d == "." {
			if t := try(d); t >= 0 {
				return t, true
			}
		}
		if s := path.Join(d, "src"); d != dir || s != dir {
			if t := try(s); t >= 0 {
				return t, true
			}
		}
		if d == "." || d == "/" {
			break
		}
	}
	if !strings.Contains(rest, "/") {
		return -1, false // a library
	}
	for _, e := range [...]string{".py", "/__init__.py"} { // a source root somewhere else
		if c := r.bySuffix[rest+e]; len(c) == 1 {
			return c[0], true
		}
	}
	return -1, false
}

// pyName resolves a module or a member of it that is named in a string, as settings
// and mocks do: "shop.orders.Order.total". The last parts can be anything.
func (r *resolver) pyName(from, n string) int {
	for k := strings.LastIndexByte(n, '.'); k > 0; k = strings.LastIndexByte(n, '.') {
		t, _ := r.python(from, n[:k]+"#"+n[k+1:])
		if t >= 0 {
			p := r.g.Files[t]
			if len(p.Syms) == 0 || !strings.Contains(n[:k], ".") && !strings.Contains(p.Path, n[:k]+"/"+n[k+1:]) {
				return -1 // "user.email" is not about user.py
			}
			return t
		}
		n = n[:k]
	}
	return -1
}

// reexport follows "from .mod import Name" in the __init__.py of a package.
func (r *resolver) reexport(i int, name string, depth int) int {
	f := r.g.Files[i]
	if name == "" || depth > 3 {
		return i
	}
	for _, s := range f.Syms {
		if s.Name == name {
			return i
		}
	}
	for _, ref := range f.Refs {
		if ref.Kind != x.PyModule || !strings.HasPrefix(ref.Name, ".") {
			continue
		}
		mod, n, _ := strings.Cut(ref.Name, "#")
		if n != name || strings.HasPrefix(mod, "..") || mod == "." {
			continue
		}
		p := path.Join(path.Dir(f.Path), strings.ReplaceAll(mod[1:], ".", "/"))
		if t, ok := r.g.ByPath[p+".py"]; ok {
			return t
		}
		if t, ok := r.g.ByPath[p+"/__init__.py"]; ok {
			return r.reexport(t, name, depth+1)
		}
	}
	return i
}

// rust resolves "crate::a::B", "super::a", "other_crate::a" and "mod::a".
func (r *resolver) rust(from, ref string, depth int) int {
	seg := strings.Split(ref, "::")
	base := path.Base(from)
	home := path.Dir(from) // folder that holds the child modules of this file
	if base != "mod.rs" && base != "lib.rs" && base != "main.rs" && !r.targets[home] {
		home = path.Join(home, strings.TrimSuffix(base, ".rs"))
	}
	root := ""
	switch seg[0] {
	case "crate":
		for d := path.Dir(from); ; d = path.Dir(d) {
			if _, ok := r.g.ByPath[path.Join(d, "lib.rs")]; ok {
				root = d
			} else if _, ok := r.g.ByPath[path.Join(d, "main.rs")]; ok {
				root = d
			} else if r.targets[d] {
				root = d
			}
			if root != "" || d == "." || d == "/" {
				break
			}
		}
	case "self", "mod":
		root = home
	case "super":
		root = path.Dir(home)
		for len(seg) > 1 && seg[1] == "super" {
			root, seg = path.Dir(root), seg[1:]
		}
	default:
		if root = r.crates[seg[0]]; root == "" && r.module(path.Join(home, seg[0])) >= 0 {
			root, seg = home, append([]string{"self"}, seg...)
		}
	}
	if root == "" {
		return -1
	}
	for n := len(seg); n > 1; n-- {
		if i := r.module(path.Join(root, path.Join(seg[1:n]...))); i >= 0 {
			return r.used(i, seg[n:], depth)
		}
	}
	for _, e := range [...]string{"/lib.rs", "/mod.rs", ".rs", "/main.rs"} { // an item of the module itself
		if i, ok := r.g.ByPath[root+e]; ok {
			return r.used(i, seg[1:], depth)
		}
	}
	return -1
}

// module returns the file of a Rust module, or -1.
func (r *resolver) module(p string) int {
	for _, e := range [...]string{".rs", "/mod.rs"} {
		if i, ok := r.g.ByPath[p+e]; ok {
			return i
		}
	}
	return -1
}

// used follows "pub use self::size::SizeFilter" in module i to the file that declares the name.
func (r *resolver) used(i int, rest []string, depth int) int {
	if len(rest) == 0 || depth > 3 {
		return i
	}
	f := r.g.Files[i]
	m := r.uses[i]
	if m == nil {
		m = map[string]string{}
		for _, ref := range f.Refs {
			if k := strings.LastIndex(ref.Name, "::"); ref.Kind == x.RustPath && k >= 0 && ref.Name[:k] != "self" && m[ref.Name[k+2:]] == "" {
				m[ref.Name[k+2:]] = ref.Name
			}
		}
		for _, s := range f.Syms {
			delete(m, s.Name) // declared here
		}
		r.uses[i] = m
	}
	if p := m[rest[0]]; p != "" {
		if t := r.rust(f.Path, p, depth+1); t >= 0 {
			return t
		}
	}
	return i
}

var includeTry = [...]string{".scss", ".css", ".sass", ".less", ".html", ".jinja", ".twig"}

// include resolves a file path as written: next to the file, from the root, or
// by a unique ending. Of several endings the one closest to the file wins.
func (r *resolver) include(from, n string) int {
	n = strings.TrimPrefix(n, "~")
	if strings.HasPrefix(n, "@") { // @file.html.twig of a namespace
		if _, rest, ok := strings.Cut(n, "/"); ok {
			n = rest
		}
	}
	dir := path.Dir(from)
	n = strings.TrimPrefix(n, "/")
	if i, ok := r.g.ByPath[path.Join(dir, n)]; ok {
		return i
	}
	file := strings.TrimSuffix(path.Join(dir, n+"*"), "*") // with the star no name is taken for a folder, such as ".."
	partial := strings.TrimSuffix(path.Join(dir, path.Dir(n), "_"+path.Base(n)+"*"), "*")
	for _, e := range includeTry {
		if i, ok := r.g.ByPath[file+e]; ok {
			return i
		}
		if i, ok := r.g.ByPath[partial+e]; ok { // "buttons" is _buttons.scss
			return i
		}
	}
	if i := r.rooted(from, n); i >= 0 {
		return i
	}
	return r.closest(from, r.bySuffix[path.Clean(strings.TrimLeft(n, "./"))])
}

// rooted finds a template by its path below a folder of templates. A name without a
// folder, such as index.html, says nothing about another part of the repository.
func (r *resolver) rooted(from, n string) int {
	var c []int
	for _, i := range r.bySuffix[n] {
		f := r.g.Files[i]
		root := strings.TrimSuffix(f.Path, n)
		if d := path.Base(root); f.Lang != "template" || d != "templates" && d != "views" && d != "_includes" {
			continue
		}
		if strings.Contains(n, "/") || root == "templates/" || common(from, f.Path) > 0 {
			c = append(c, i)
		}
	}
	return r.closest(from, c)
}

// closest returns the file that shares most folders with from.
func (r *resolver) closest(from string, c []int) int {
	if len(c) == 1 {
		return c[0]
	}
	best, long := -1, -1
	for _, i := range c {
		l := common(from, r.g.Files[i].Path)
		if l == long {
			best = -1 // two are equally close: say nothing
		} else if l > long {
			best, long = i, l
		}
	}
	return best
}

// common counts the leading folders that two paths share.
func common(a, b string) int {
	x, y := strings.Split(a, "/"), strings.Split(b, "/")
	n := 0
	for n < len(x)-1 && n < len(y)-1 && x[n] == y[n] {
		n++
	}
	return n
}

// template resolves a view name as controllers write it, such as "owners/show".
func (r *resolver) template(n string) int {
	if i, ok := r.tpl[n]; ok {
		return i
	}
	if i, ok := r.tpl[path.Join(path.Dir(n), "_"+path.Base(n))]; ok { // a partial of Rails
		return i
	}
	return -1
}

// rails links app/views/orders/* to app/controllers/orders_controller.rb, which
// finds its views by name only.
func (r *resolver) rails(add func(Rel, int, int, string)) {
	for _, n := range sorted(r.tpl) {
		i := r.tpl[n]
		p := r.g.Files[i].Path
		k := strings.LastIndex("/"+p, "/views/")
		if k < 0 {
			continue
		}
		if c, ok := r.g.ByPath[p[:k]+"controllers/"+path.Dir(n)+"_controller.rb"]; ok {
			add(Render, c, i, n)
		} else if c, ok := r.g.ByPath[p[:k]+"mailers/"+path.Dir(n)+".rb"]; ok {
			add(Render, c, i, n)
		}
	}
}

// typed resolves a type name in languages where files need no import. The longest
// name in front of a dot counts, as in Shop.Orders.create.
func (r *resolver) typed(lang, name string) int {
	for {
		if i, ok := r.types[lang+" named"][name]; ok {
			return i
		}
		if i, ok := r.types[lang][name]; ok {
			return i
		}
		k := strings.LastIndexByte(name, '.')
		if k < 0 || strings.IndexByte(name[:k], '.') < 0 { // Shop.Unknown says nothing about Shop
			return -1
		}
		name = name[:k]
	}
}

var goModule = regexp.MustCompile(`(?m)^\s*module\s+"?([^\s"]+)`)

var crateName = regexp.MustCompile(`(?m)^name\s*=\s*"([^"\n]+)"`)

// CrateName reads the name that other crates import from the text of a Cargo.toml.
func CrateName(s string) string {
	name := ""
	for _, part := range strings.Split("\n"+s, "\n[") {
		if head, body, _ := strings.Cut(part, "]"); head == "package" && name == "" || head == "lib" {
			if m := crateName.FindStringSubmatch(body); m != nil {
				name = m[1]
			}
		}
	}
	return name
}

// GoModule reads the module path from the text of a go.mod.
func GoModule(s string) string {
	if m := goModule.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return ""
}
