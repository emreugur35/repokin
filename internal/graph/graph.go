// Package graph resolves references between files and keeps the weighted links.
package graph

import (
	"cmp"
	"maps"
	"math"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"

	x "repokin/internal/extract"
	"repokin/internal/text"
)

// Rel is the kind of a link.
type Rel uint8

// Link kinds.
const (
	Import Rel = iota
	SameNS
	Render // controller to page or view
	Part   // template inside a template
	Route
	Named
	Calls // URL written in client code to the controller behind it
	Tests
	Migrates
	Conf
	Include
	Twin    // the same constant defined on both sides, with no import between them
	Mirror  // a list with the same values in another language
	Changes // changed in the same commits
	nRel
)

// Names of the link kinds, as shown to the model.
var Names = [nRel]string{"imports", "uses", "renders", "includes", "routes to", "route name", "calls URL of", "tests", "migrates", "reads config", "includes", "defines the same constant", "holds the same values:", "changed together with"}

var weight = [nRel]float64{1, 1, 2, 1, .3, .7, 1.5, 1, 1, .3, 1, 1.5, 1.5, 0}

// Link is one directed edge seen from a file.
type Link struct {
	To   int
	Rel  Rel
	Out  bool // true when the file refers to To
	Note string
}

// Graph holds the links of every file by index.
type Graph struct {
	Files  []*x.File
	ByPath map[string]int
	Links  [][]Link
	W      []map[int]float64 // strongest weight per neighbour, code links only
	Co     []map[int]float64 // co-change similarity
	Shared map[string]bool   // values of lists that two languages both hold
	// Resolution statistics for internal references.
	Internal, Resolved int
	Missing            []string
}

type routeEntry struct {
	segs   []string
	params int
	verb   string
	target int
	page   bool
}

// Build links files. Commits are lists of paths that changed together, newest first.
func Build(files []*x.File, env Env, commits [][]string) *Graph {
	g := &Graph{Files: files, ByPath: make(map[string]int, len(files)), Links: make([][]Link, len(files)), W: make([]map[int]float64, len(files)), Co: make([]map[int]float64, len(files))}
	for i, f := range files {
		g.ByPath[f.Path] = i
		g.W[i] = map[int]float64{}
	}
	type key struct {
		a, b int
		r    Rel
	}
	seen := map[key]bool{}
	test := make([]bool, len(files))
	for i, f := range files {
		test[i] = f.Test
	}
	add := func(r Rel, a, b int, note string) {
		if b < 0 || a == b {
			return
		}
		if r == SameNS && test[b] && !test[a] {
			return // found by its name alone, and no program uses its tests
		}
		if !seen[key{a, b, r}] {
			seen[key{a, b, r}] = true
			g.Links[a] = append(g.Links[a], Link{b, r, true, note})
			g.Links[b] = append(g.Links[b], Link{a, r, false, note})
		}
		w := weight[r] // the name that is used most decides, not the first one
		if r == SameNS || r == Import || r == Tests {
			w *= uses(files[a], files[b], note)
		}
		if w > g.W[a][b] {
			g.W[a][b], g.W[b][a] = w, w
		}
	}

	class := map[string]int{}         // FQCN to file, lower-case in PHP
	ns := map[string]map[string]int{} // namespace to class name to file
	short := map[string]int{}         // class name to file, -1 when ambiguous
	view := map[string]int{}          // dotted view name to file
	comp := map[string]int{}          // blade component name to file
	page := map[string]int{}          // Inertia page name to file
	bySuffix := map[string][]int{}
	for i, f := range files {
		for _, c := range f.Classes {
			if k := fold(f.Lang, strings.TrimPrefix(f.Namespace+"\\"+c, "\\")); g.owns(class, k, c, i) {
				class[k] = i
			}
			if ns[f.Namespace] == nil {
				ns[f.Namespace] = map[string]int{}
			}
			if g.owns(ns[f.Namespace], c, c, i) {
				ns[f.Namespace][c] = i
			}
			if o, ok := short[c]; ok && o != i {
				short[c] = -1
			} else {
				short[c] = i
			}
		}
		if f.Lang == "csharp" && len(f.Classes) > 0 {
			for _, y := range f.Syms { // the other files of a partial class see its inner types
				if y.Kind == "class" && y.In != "" {
					ns[f.Namespace][y.In+"."+y.Name] = i
				}
			}
		}
		if f.Lang == "blade" {
			if k := strings.Index(f.Path, "resources/views/"); k >= 0 {
				n := strings.ReplaceAll(strings.TrimSuffix(f.Path[k+16:], ".blade.php"), "/", ".")
				view[n] = i
				if c, ok := strings.CutPrefix(n, "components."); ok {
					comp[strings.TrimSuffix(c, ".index")] = i
				}
			}
		}
		if f.Lang == "js" {
			for _, d := range [...]string{"/Pages/", "/pages/"} {
				if k := strings.Index("/"+f.Path, d); k >= 0 {
					n := strings.TrimSuffix(("/" + f.Path)[k+7:], path.Ext(f.Path))
					if _, ok := page[n]; !ok {
						page[n] = i
					}
				}
			}
		}
		for s, more := f.Path, true; more; _, s, more = strings.Cut(s, "/") {
			bySuffix[s] = append(bySuffix[s], i)
		}
	}
	for _, n := range sorted(class) { // class-based Blade components: App\View\Components\Foo\Bar is <x-foo.bar>
		if _, c, ok := strings.Cut(files[class[n]].Path, "View/Components/"); ok && strings.Contains(n, "view\\components\\") {
			comp[kebab(strings.TrimSuffix(c, ".php"))] = class[n]
		}
	}
	get := func(m map[string]int, k string) int {
		if i, ok := m[k]; ok {
			return i
		}
		return -1
	}

	var routes []routeEntry
	named := map[string]int{}
	table := map[string]int{}
	for i, f := range files {
		for _, r := range f.Routes {
			t, isPage := -1, false
			switch {
			case r.Self:
				t = i
			case r.Class != "":
				t = get(class, strings.ToLower(r.Class))
			case r.Page != "":
				t, isPage = get(page, r.Page), true
			case r.View != "":
				t, isPage = get(view, viewName(r.View)), true
			}
			if t < 0 || r.Self && f.Test { // the routes of a test are its own
				continue
			}
			rel := Route
			if isPage {
				rel = Render
			}
			add(rel, i, t, r.URI)
			if r.Name != "" {
				named[r.Name] = t
			}
			if r.URI != "" {
				e := routeEntry{segs: segs(r.URI), verb: r.Verb, target: t, page: isPage}
				for _, s := range e.segs {
					if s[0] == '{' {
						e.params++
					}
				}
				routes = append(routes, e)
				if strings.Contains(strings.ToLower(r.Verb), "resource") { // index and member URLs
					m := e
					m.segs = append(append([]string{}, e.segs...), "{id}")
					m.params++
					routes = append(routes, m)
				}
			}
		}
		if strings.Contains("/"+f.Path, "/Models/") && len(f.Classes) > 0 {
			n := f.Table
			if n == "" {
				n = plural(snake(f.Classes[0]))
			}
			table[n] = i
		}
	}
	sort.SliceStable(routes, func(a, b int) bool { return routes[a].params < routes[b].params })
	byLen := map[int][]routeEntry{}
	for _, r := range routes {
		opt := 0
		for _, s := range r.segs {
			if strings.HasSuffix(s, "?}") {
				opt++
			}
		}
		for k := 0; k <= opt; k++ {
			q := r
			q.segs = r.segs[:len(r.segs)-k]
			byLen[len(q.segs)] = append(byLen[len(q.segs)], q)
		}
	}
	findURL := func(u, verb string) (routeEntry, bool) {
		if k := strings.IndexAny(u, "?#"); k >= 0 {
			u = u[:k]
		}
		us := segs(u)
		var first *routeEntry
		for k, r := range byLen[len(us)] {
			ok := true
			for j, s := range r.segs {
				if s[0] != '{' && s != us[j] {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
			if verb == "" || r.verb == verb {
				return r, true
			}
			if first == nil {
				first = &byLen[len(us)][k]
			}
		}
		if first != nil {
			return *first, true
		}
		return routeEntry{}, false
	}

	// visible finds a class that file f can name without an import of its own.
	visible := func(f *x.File, open []map[string]int, name string) int {
		t := -1
		for k := 0; t < 0 && f.Lang == "csharp" && k < len(f.Classes); k++ {
			t = get(ns[f.Namespace], f.Classes[k]+"."+name)
		}
		if t < 0 {
			t = get(ns[f.Namespace], name)
		}
		for k := 0; t < 0 && k < len(open); k++ {
			t = get(open[k], name)
		}
		for n := f.Namespace; t < 0 && f.Lang == "csharp" && strings.Contains(n, "\\"); { // outer namespaces are visible
			n = n[:strings.LastIndexByte(n, '\\')]
			t = get(ns[n], name)
		}
		return t
	}

	res := newResolver(g, env, bySuffix)
	for i, f := range files {
		dir := path.Dir(f.Path)
		test := test[i]
		if f.Lang == "go" {
			res.goFile(i, add)
		}
		var open []map[string]int // namespaces imported as a whole
		imported := map[string]bool{}
		for _, r := range f.Refs {
			if r.Kind == x.Namespace && ns[r.Name] != nil {
				open = append(open, ns[r.Name])
			}
			if r.Kind == x.Class && f.Lang != "php" && f.Lang != "blade" {
				imported[r.Name[strings.LastIndexByte(r.Name, '\\')+1:]] = true
			}
		}
		usedView := map[int]bool{}
		for _, r := range f.Refs {
			switch r.Kind {
			case x.Class:
				t := get(class, fold(f.Lang, r.Name))
				k := strings.LastIndexByte(r.Name, '\\')
				own := r.Verb == "" && (t >= 0 || k > 0 && ns[r.Name[:k]] != nil) // a library can share the first part
				if f.Lang != "php" && f.Lang != "blade" {
					own = false
					for n := r.Name; ; { // a member is a.b.Class.member
						k := strings.LastIndexByte(n, '\\')
						if k < 0 {
							break
						}
						own = own || ns[n[:k]] != nil && n[k+1:] != "R" && n[k+1:] != "BuildConfig" // generated by Android
						if n = n[:k]; t < 0 {
							t = get(class, n)
						}
					}
				}
				if own && strings.Contains(r.Name, "\\") && ns[r.Name] == nil {
					g.Internal++
					if t >= 0 {
						g.Resolved++
					} else if !hasNS(ns, r.Name) {
						g.Missing = append(g.Missing, f.Path+": "+r.Name)
					} else {
						g.Internal-- // a namespace prefix, not a class
					}
				}
				rel := Import
				if test {
					rel = Tests
				}
				add(rel, i, t, r.Name)
			case x.SameNS:
				if imported[r.Name] { // an imported class hides the one of the own package
					continue
				}
				t := -1
				if f.Namespace != "" || len(open) > 0 {
					t = visible(f, open, r.Name)
					if t < 0 && f.Lang == "csharp" { // [Retry] is the class RetryAttribute
						t = visible(f, open, r.Name+"Attribute")
					}
				} else if t = get(short, r.Name); t >= 0 && files[t].Namespace != "" {
					t = -1
				}
				rel := SameNS
				if test && f.Lang != "php" {
					rel = Tests
				}
				add(rel, i, t, r.Name)
			case x.Module:
				t, internal := module(g.ByPath, dir, r.Name, env)
				if internal {
					g.Internal++
					if t >= 0 {
						g.Resolved++
					} else {
						g.Missing = append(g.Missing, f.Path+": "+r.Name)
					}
				}
				rel := Import
				if test {
					rel = Tests
				}
				add(rel, i, t, r.Name)
			case x.View, x.MaybeView:
				if f.Lang == "py" { // a name in a string is a template only below a folder of templates
					add(Include, i, res.rooted(f.Path, r.Name), r.Name)
					continue
				} else if f.Lang == "template" {
					n := r.Name
					if k := strings.LastIndex("/"+dir, "/views/"); k >= 0 && !strings.Contains(n, "/") {
						n = path.Join(dir[k+len("views/"):], n)
					}
					add(Include, i, res.template(n), r.Name)
					continue
				} else if f.Lang != "php" && f.Lang != "blade" {
					add(Render, i, res.template(r.Name), r.Name)
					continue
				}
				t := get(view, viewName(r.Name))
				if r.Kind == x.MaybeView {
					if _, ok := named[r.Name]; ok || usedView[t] {
						continue
					}
				}
				usedView[t] = true
				rel := Render
				if f.Lang == "blade" {
					rel = Part
				}
				add(rel, i, t, r.Name)
			case x.Component:
				add(Part, i, get(comp, r.Name), "x-"+r.Name)
			case x.Page:
				rel := Render
				if test {
					rel = Tests
				}
				add(rel, i, get(page, r.Name), r.Name)
			case x.RouteName:
				add(Named, i, get(named, r.Name), r.Name)
			case x.URL:
				if len(r.Name) < 2 {
					continue
				}
				if e, ok := findURL(r.Name, r.Verb); ok {
					rel := Calls
					if test {
						rel = Tests
					} else if e.page {
						continue // a plain link to a page says little
					}
					add(rel, i, e.target, r.Name)
				}
			case x.Config:
				add(Conf, i, get(g.ByPath, "config/"+r.Name+".php"), r.Name)
			case x.Table:
				add(Migrates, i, get(table, r.Name), r.Name)
			case x.Include:
				add(Include, i, res.include(f.Path, r.Name), r.Name)
			case x.PyModule:
				t, internal := res.python(f.Path, r.Name)
				if internal {
					g.Internal++
					if t >= 0 {
						g.Resolved++
					} else {
						g.Missing = append(g.Missing, f.Path+": "+r.Name)
					}
				}
				rel := Import
				if test {
					rel = Tests
				}
				add(rel, i, t, r.Name)
			case x.RustPath:
				add(Import, i, res.rust(f.Path, r.Name, 0), r.Name)
			case x.Type:
				t := res.typed(f.Lang, r.Name)
				if t >= 0 && slices.Contains(f.Types, r.Name) {
					continue // its own
				}
				rel := SameNS
				if test {
					rel = Tests
				}
				add(rel, i, t, r.Name)
			}
		}
	}
	res.rails(add)
	twins := constants(files)
	for _, n := range sorted(twins) {
		ids := twins[n]
		for k, a := range ids {
			for _, b := range ids[k+1:] {
				if _, linked := g.W[a][b]; !linked {
					add(Twin, a, b, n)
				}
			}
		}
	}
	g.mirrors(add)
	g.cochange(commits)
	return g
}

// fold writes a class name as it is compared: PHP does not look at the case.
func fold(lang, n string) string {
	if lang == "php" || lang == "blade" {
		return strings.ToLower(n)
	}
	return n
}

// owns reports whether file i is a better place for a name than the file in m.
// Parts of a C# class, the platforms of a Kotlin project and the systems of a Go
// package declare one name in several files: the file with that name counts, then the first.
func (g *Graph) owns(m map[string]int, key, name string, i int) bool {
	o, ok := m[key]
	if !ok || g.Files[o].Test != g.Files[i].Test {
		return !ok || g.Files[o].Test
	}
	rank := func(i int) (n int) {
		p := g.Files[i].Path
		if strings.TrimSuffix(path.Base(p), path.Ext(p)) == name {
			n += 2
		}
		if strings.Contains(p, "/commonMain/") {
			n++
		}
		return n
	}
	return rank(i) > rank(o)
}

// sorted returns the keys of a map in a fixed order, so that the same question
// always gets the same answer.
func sorted[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }

// constants finds names like FREE_ROUTE_LIMIT that two or three files define.
// Such copies must change together although nothing connects them in code.
func constants(files []*x.File) map[string][]int {
	m := map[string][]int{}
	for i, f := range files {
		if f.Test {
			continue
		}
		for _, y := range f.Syms {
			if y.Kind == "const" && strings.Count(y.Name, "_") >= 2 && y.Name == strings.ToUpper(y.Name) {
				if l := m[y.Name]; len(l) == 0 || l[len(l)-1] != i {
					m[y.Name] = append(l, i)
				}
			}
		}
	}
	for n, l := range m {
		if len(l) < 2 || len(l) > 3 {
			delete(m, n)
		}
	}
	return m
}

// mirrors links lists of different languages that hold the same values, such as
// the options of a PHP constant and their copy in TypeScript. Values that occur
// in many lists, such as "name", say nothing.
func (g *Graph) mirrors(add func(Rel, int, int, string)) {
	type ref struct{ file, list int }
	at := map[string][]ref{}
	for i, f := range g.Files {
		if f.Test {
			continue
		}
		for k, l := range f.Lists {
			for _, v := range l.Items {
				at[v] = append(at[v], ref{i, k})
			}
		}
	}
	const often = 8
	g.Shared = map[string]bool{}
	type pair struct{ a, b ref }
	common := map[pair]int{}
	var order []pair
	for i, f := range g.Files {
		if f.Test {
			continue
		}
		for k, l := range f.Lists {
			for _, v := range l.Items {
				if len(at[v]) > often {
					continue
				}
				for _, r := range at[v] {
					if r.file <= i || g.Files[r.file].Lang == f.Lang {
						continue
					}
					p := pair{ref{i, k}, r}
					if common[p] == 0 {
						order = append(order, p)
					}
					common[p]++
				}
			}
		}
	}
	for _, p := range order {
		a, b := g.Files[p.a.file].Lists[p.a.list], g.Files[p.b.file].Lists[p.b.list]
		small := min(len(a.Items), len(b.Items))
		if common[p] < 3 || common[p]*10 < small*6 {
			continue
		}
		add(Mirror, p.a.file, p.b.file, a.Name+" and "+b.Name)
		in := map[string]bool{}
		for _, v := range a.Items {
			in[v] = true
		}
		for _, v := range b.Items {
			if in[v] {
				g.Shared[v] = true
			}
		}
	}
}

func hasNS(ns map[string]map[string]int, n string) bool {
	for k := range ns {
		if strings.HasPrefix(k, n+"\\") {
			return true
		}
	}
	return false
}

func segs(u string) []string {
	var out []string
	for _, s := range strings.Split(u, "/") {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func viewName(n string) string { return strings.ReplaceAll(strings.Trim(n, "/"), "/", ".") }

var up1 = regexp.MustCompile(`([a-z0-9])([A-Z])`)
var up2 = regexp.MustCompile(`([A-Z]+)([A-Z][a-z])`)

func snake(s string) string {
	return strings.ToLower(up2.ReplaceAllString(up1.ReplaceAllString(s, "${1}_$2"), "${1}_$2"))
}
func kebab(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(snake(s), "_", "-"), "/", ".")
}
func plural(w string) string {
	n := len(w)
	switch {
	case n > 1 && w[n-1] == 'y' && !strings.ContainsRune("aeiou", rune(w[n-2])):
		return w[:n-1] + "ies"
	case strings.HasSuffix(w, "s"), strings.HasSuffix(w, "x"), strings.HasSuffix(w, "ch"), strings.HasSuffix(w, "sh"):
		return w + "es"
	}
	return w + "s"
}

var jsTry = [...]string{"", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".mts", ".vue", ".svelte", ".astro", ".css", ".scss", ".d.ts", "/index.ts", "/index.tsx", "/index.js", "/index.jsx", "/index.mjs", "/index.vue"}

// module resolves a JS import. internal is false for packages and for assets
// that are not indexed.
func module(by map[string]int, dir, n string, env Env) (t int, internal bool) {
	if k := strings.IndexByte(n, '?'); k >= 0 {
		n = n[:k]
	}
	var bases []string
	if strings.HasPrefix(n, ".") {
		bases = []string{path.Join(dir, n)}
	}
	for _, a := range env.Aliases {
		if r, ok := strings.CutPrefix(n, a.Prefix); ok && within(dir+"/", a.Scope) {
			bases = append(bases, path.Join(a.Dir, r))
		}
	}
	for _, p := range env.Packages {
		r, ok := strings.CutPrefix(n, p.Name)
		if !ok {
			continue
		}
		if r == "" {
			bases = append(bases, path.Join(p.Dir, "src"), p.Dir)
		} else if r, ok = strings.CutPrefix(r, "/"); ok {
			bases = append(bases, path.Join(p.Dir, r), path.Join(p.Dir, "src", r))
		}
	}
	for _, b := range bases {
		for _, e := range jsTry {
			if i, ok := by[strings.TrimPrefix(b+e, "./")]; ok { // "../" can be the root
				return i, true
			}
		}
		if s, ok := strings.CutSuffix(b, ".js"); ok { // TypeScript sources are imported as .js
			for _, e := range [...]string{".ts", ".tsx", ".d.ts"} {
				if i, ok := by[s+e]; ok {
					return i, true
				}
			}
		}
	}
	switch path.Ext(n) {
	case "", ".js", ".ts", ".jsx", ".tsx", ".vue":
		return -1, len(bases) > 0
	}
	return -1, false
}

// cochange links files that were changed in the same commits. Commits that
// touch many files say nothing and are skipped by the caller.
func (g *Graph) cochange(commits [][]string) {
	cnt := map[int]int{}
	pair := map[[2]int]int{}
	for _, c := range commits {
		var ids []int
		for _, p := range c {
			if i, ok := g.ByPath[p]; ok && g.Files[i].Lang != "doc" {
				ids = append(ids, i)
				cnt[i]++
			}
		}
		for a := range ids {
			for _, b := range ids[a+1:] {
				k := [2]int{ids[a], b}
				if k[0] > k[1] {
					k[0], k[1] = k[1], k[0]
				}
				pair[k]++
			}
		}
	}
	keys := slices.SortedFunc(maps.Keys(pair), func(a, b [2]int) int { return cmp.Or(a[0]-b[0], a[1]-b[1]) })
	for _, k := range keys { // in this order, or the links would change from one start to the next
		n := pair[k]
		if n < 2 {
			continue
		}
		s := float64(n) / math.Sqrt(float64(cnt[k[0]]*cnt[k[1]]))
		for _, e := range [][2]int{k, {k[1], k[0]}} {
			if g.Co[e[0]] == nil {
				g.Co[e[0]] = map[int]float64{}
			}
			g.Co[e[0]][e[1]] = s
		}
		if n >= 3 && s >= .4 {
			g.Links[k[0]] = append(g.Links[k[0]], Link{k[1], Changes, true, ""})
			g.Links[k[1]] = append(g.Links[k[1]], Link{k[0], Changes, true, ""})
		}
	}
}

// Degree is the number of code neighbours. Files with many neighbours connect
// everything to everything, so scores are divided by it.
func (g *Graph) Degree(i int) float64 { return float64(max(1, len(g.W[i]))) }

// uses makes a link stronger the more often file a holds the name that leads to b.
// In languages where most names need no import, a single mention says little. In
// PHP and JavaScript, where imports are written out, it made the ranking worse.
func uses(a, b *x.File, name string) float64 {
	if a.Lang == "php" || a.Lang == "js" {
		return 1
	}
	name = name[strings.LastIndexAny(name, `\/.#:`)+1:]
	if name == "" { // a module as a whole
		name = strings.TrimSuffix(path.Base(b.Path), path.Ext(b.Path))
	}
	n := math.MaxInt
	for _, w := range text.Split(name) {
		n = min(n, a.Words[w])
	}
	if n < 2 || n == math.MaxInt {
		return 1
	}
	return 1 + .3*math.Log(float64(n))
}

// Related scores the files connected to a, directly or over one step.
func (g *Graph) Related(a int) map[int]float64 {
	s := map[int]float64{}
	for b, w := range g.W[a] {
		s[b] += w / math.Pow(g.Degree(b), .25)
		w /= math.Sqrt(g.Degree(b))
		for c, v := range g.W[b] {
			if c != a {
				s[c] += w * v / math.Pow(g.Degree(c), .25)
			}
		}
	}
	top := 1e-9
	for _, v := range s {
		top = max(top, v)
	}
	for k := range s {
		s[k] /= top
	}
	for b, v := range g.Co[a] {
		s[b] += v
	}
	return s
}
