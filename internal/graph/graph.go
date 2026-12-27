// Package graph resolves references between files and keeps the weighted links.
package graph

import (
	"math"
	"path"
	"regexp"
	"sort"
	"strings"

	x "repokin/internal/extract"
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
	Changes // changed in the same commits
	nRel
)

// Names of the link kinds, as shown to the model.
var Names = [nRel]string{"imports", "uses", "renders", "includes", "routes to", "route name", "calls URL of", "tests", "migrates", "reads config", "includes", "defines the same constant", "changed together with"}

var weight = [nRel]float64{1, 1, 2, 1, .3, .7, 1.5, 1, 1, .3, 1, 1.5, 0}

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
	// Resolution statistics for internal references.
	Internal, Resolved int
	Missing            []string
}

// Alias maps a JS import prefix such as "@/" to a folder.
type Alias struct{ Prefix, Dir string }

type routeEntry struct {
	segs   []string
	params int
	verb   string
	target int
	page   bool
}

// Build links files. Commits are lists of paths that changed together, newest first.
func Build(files []*x.File, aliases []Alias, commits [][]string) *Graph {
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
	add := func(r Rel, a, b int, note string) {
		if b < 0 || a == b || seen[key{a, b, r}] {
			return
		}
		seen[key{a, b, r}] = true
		g.Links[a] = append(g.Links[a], Link{b, r, true, note})
		g.Links[b] = append(g.Links[b], Link{a, r, false, note})
		if w := weight[r]; w > g.W[a][b] {
			g.W[a][b], g.W[b][a] = w, w
		}
	}

	class := map[string]int{}         // lower-case FQCN to file
	ns := map[string]map[string]int{} // namespace to class name to file
	short := map[string]int{}         // class name to file, -1 when ambiguous
	roots := map[string]bool{}        // first namespace segment declared here
	view := map[string]int{}          // dotted view name to file
	comp := map[string]int{}          // blade component name to file
	page := map[string]int{}          // Inertia page name to file
	bySuffix := map[string][]int{}
	for i, f := range files {
		for _, c := range f.Classes {
			class[strings.ToLower(strings.TrimPrefix(f.Namespace+"\\"+c, "\\"))] = i
			if ns[f.Namespace] == nil {
				ns[f.Namespace] = map[string]int{}
			}
			ns[f.Namespace][c] = i
			if o, ok := short[c]; ok && o != i {
				short[c] = -1
			} else {
				short[c] = i
			}
		}
		if f.Namespace != "" {
			roots[strings.SplitN(f.Namespace, "\\", 2)[0]] = true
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
		parts := strings.Split(f.Path, "/")
		for k := range parts {
			s := strings.Join(parts[k:], "/")
			bySuffix[s] = append(bySuffix[s], i)
		}
	}
	for n, i := range class { // class-based Blade components: App\View\Components\Foo\Bar is <x-foo.bar>
		if k := strings.Index(n, "view\\components\\"); k >= 0 {
			f := files[i]
			c := f.Path[strings.LastIndex(f.Path, "Components/")+11:]
			comp[kebab(strings.TrimSuffix(c, ".php"))] = i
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
			case r.Class != "":
				t = get(class, strings.ToLower(r.Class))
			case r.Page != "":
				t, isPage = get(page, r.Page), true
			case r.View != "":
				t, isPage = get(view, viewName(r.View)), true
			}
			if t < 0 {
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

	for i, f := range files {
		dir := path.Dir(f.Path)
		test := x.IsTest(f.Path)
		usedView := map[int]bool{}
		for _, r := range f.Refs {
			switch r.Kind {
			case x.Class:
				t := get(class, strings.ToLower(r.Name))
				if roots[strings.SplitN(r.Name, "\\", 2)[0]] && strings.Contains(r.Name, "\\") && ns[r.Name] == nil {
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
				t := -1
				if f.Namespace != "" {
					t = get(ns[f.Namespace], r.Name)
				} else if t = get(short, r.Name); t >= 0 && files[t].Namespace != "" {
					t = -1
				}
				add(SameNS, i, t, r.Name)
			case x.Module:
				t, internal := module(g.ByPath, dir, r.Name, aliases)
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
				n := strings.TrimPrefix(r.Name, "/")
				t := get(g.ByPath, path.Join(dir, n))
				if t < 0 {
					if c := bySuffix[path.Clean(n)]; len(c) == 1 {
						t = c[0]
					}
				}
				add(Include, i, t, r.Name)
			}
		}
	}
	for n, ids := range constants(files) {
		for k, a := range ids {
			for _, b := range ids[k+1:] {
				if _, linked := g.W[a][b]; !linked {
					add(Twin, a, b, n)
				}
			}
		}
	}
	g.cochange(commits)
	return g
}

// constants finds names like FREE_ROUTE_LIMIT that two or three files define.
// Such copies must change together although nothing connects them in code.
func constants(files []*x.File) map[string][]int {
	m := map[string][]int{}
	for i, f := range files {
		if x.IsTest(f.Path) {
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

var jsTry = [...]string{"", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".vue", ".svelte", ".css", ".scss", ".d.ts", "/index.ts", "/index.tsx", "/index.js", "/index.jsx"}

// module resolves a JS import. internal is false for packages and for assets
// that are not indexed.
func module(by map[string]int, dir, n string, aliases []Alias) (t int, internal bool) {
	if k := strings.IndexByte(n, '?'); k >= 0 {
		n = n[:k]
	}
	var bases []string
	if strings.HasPrefix(n, ".") {
		bases = []string{path.Join(dir, n)}
	}
	for _, a := range aliases {
		if r, ok := strings.CutPrefix(n, a.Prefix); ok {
			bases = append(bases, path.Join(a.Dir, r))
		}
	}
	for _, b := range bases {
		for _, e := range jsTry {
			if i, ok := by[b+e]; ok {
				return i, true
			}
		}
		if s, ok := strings.CutSuffix(b, ".js"); ok { // TypeScript sources are imported as .js
			for _, e := range [...]string{".ts", ".tsx"} {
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
	for k, n := range pair {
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
