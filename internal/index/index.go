// Package index keeps an in-memory index of one repository and answers questions about it.
package index

import (
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"

	x "repokin/internal/extract"
	"repokin/internal/graph"
	"repokin/internal/scan"
	"repokin/internal/text"
)

const (
	maxCommits     = 1000 // history that is read for co-change
	maxCommitFiles = 50   // larger commits are bulk edits
	// MaxFiles is the size this version is built for.
	MaxFiles = 5000
)

type cached struct {
	scan.File
	doc *x.File
}

// Index is safe for concurrent use; every call sees the current work tree.
type Index struct {
	Root string

	mu      sync.Mutex
	files   map[string]cached
	head    string
	commits [][]string
	aliases string
	built   bool

	G         *graph.Graph
	name      *bm25 // path and symbol names
	full      *bm25 // the same plus file content
	docs      *bm25
	docFiles  []*x.File
	Truncated int // files left out because the repository is too large
}

// Open prepares an index for the repository that contains dir.
func Open(dir string) (*Index, error) {
	root, err := scan.Root(dir)
	if err != nil {
		return nil, err
	}
	return &Index{Root: root, files: map[string]cached{}}, nil
}

// Refresh brings the index in line with the work tree. Only files whose size or
// modification time changed are read again. It reports how many were.
func (ix *Index) Refresh() (int, error) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	return ix.refresh()
}

func (ix *Index) refresh() (int, error) {
	var list []scan.File
	var err error
	var head string
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); head = scan.Head(ix.Root) }()
	list, err = scan.List(ix.Root)
	wg.Wait()
	if err != nil {
		return 0, err
	}
	ix.Truncated = 0
	if len(list) > MaxFiles {
		ix.Truncated = len(list) - MaxFiles
		sort.SliceStable(list, func(i, j int) bool {
			return strings.Count(list[i].Path, "/") < strings.Count(list[j].Path, "/")
		})
		list = list[:MaxFiles]
	}
	next := make(map[string]cached, len(list))
	var todo []scan.File
	for _, f := range list {
		if c, ok := ix.files[f.Path]; ok && c.File == f {
			next[f.Path] = c
		} else {
			todo = append(todo, f)
		}
	}
	parsed := make([]*x.File, len(todo))
	jobs := make(chan int)
	for range min(runtime.NumCPU(), max(1, len(todo))) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				parsed[i] = parse(ix.Root, todo[i].Path)
			}
		}()
	}
	if head != ix.head || !ix.built {
		wg.Add(1)
		go func() { defer wg.Done(); ix.commits = history(ix.Root) }()
	}
	for i := range todo {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	for i, f := range todo {
		if parsed[i] != nil {
			next[f.Path] = cached{f, parsed[i]}
		}
	}
	al := aliases(ix.Root)
	alKey := fmt.Sprint(al)
	if ix.built && len(todo) == 0 && len(next) == len(ix.files) && head == ix.head && alKey == ix.aliases {
		return 0, nil
	}
	ix.files, ix.head, ix.aliases = next, head, alKey
	ix.build(al)
	ix.built = true
	return len(todo), nil
}

// parse reads one file. A file that breaks an extractor is left out instead of
// stopping the server.
func parse(root, p string) (f *x.File) {
	defer func() {
		if recover() != nil {
			f = nil
		}
	}()
	src, err := scan.Read(root, p)
	if err != nil || src == "" {
		return nil
	}
	return x.Parse(p, src)
}

func history(root string) [][]string {
	out, err := scan.Git(root, "log", "--no-merges", "--no-renames", "--name-only", "--format=%x01", "-n", fmt.Sprint(maxCommits))
	if err != nil {
		return nil // a repository without commits
	}
	var cs [][]string
	for _, c := range strings.Split(string(out), "\x01") {
		if f := strings.Fields(c); len(f) >= 2 && len(f) <= maxCommitFiles {
			cs = append(cs, f)
		}
	}
	return cs
}

var tsPath = regexp.MustCompile(`"([^"*\n]*)\*"\s*:\s*\[\s*"([^"*\n]*)\*"`)
var tsBase = regexp.MustCompile(`"baseUrl"\s*:\s*"([^"]*)"`)

// aliases reads the import prefixes from tsconfig.json or jsconfig.json and
// falls back to the usual "@/" folders.
func aliases(root string) []graph.Alias {
	var out []graph.Alias
	for _, n := range [...]string{"tsconfig.json", "tsconfig.app.json", "jsconfig.json"} {
		b, err := os.ReadFile(filepath.Join(root, n))
		if err != nil {
			continue
		}
		base := ""
		if m := tsBase.FindStringSubmatch(string(b)); m != nil {
			base = m[1]
		}
		for _, m := range tsPath.FindAllStringSubmatch(string(b), -1) {
			if m[1] != "" {
				out = append(out, graph.Alias{Prefix: m[1], Dir: path.Join(base, m[2])})
			}
		}
	}
	if len(out) == 0 {
		for _, d := range [...]string{"resources/js", "src"} {
			if st, err := os.Stat(filepath.Join(root, d)); err == nil && st.IsDir() {
				out = append(out, graph.Alias{Prefix: "@/", Dir: d})
			}
		}
	}
	return out
}

var dullDir = map[string]bool{"app": true, "resource": true, "js": true, "http": true, "src": true, "internal": true, "lib": true}

func (ix *Index) build(al []graph.Alias) {
	paths := make([]string, 0, len(ix.files))
	for p := range ix.files {
		paths = append(paths, p)
	}
	sort.Strings(paths) // same input, same answer
	var code []*x.File
	ix.docFiles = nil
	for _, p := range paths {
		if d := ix.files[p].doc; d.Lang == "doc" {
			ix.docFiles = append(ix.docFiles, d)
		} else {
			code = append(code, d)
		}
	}
	ix.G = graph.Build(code, al, ix.commits)
	ix.name, ix.full, ix.docs = newBM25(len(code)), newBM25(len(code)), newBM25(len(ix.docFiles))
	for i, f := range code {
		v := map[string]float64{}
		words(v, baseName(f.Path), 4)
		text.EachWord(path.Dir(f.Path), func(w string) {
			if !dullDir[w] {
				v[w] += 2
			}
		})
		for _, s := range f.Syms {
			words(v, s.Name, 2)
		}
		ix.name.add(i, v)
		for w, n := range f.Words {
			v[w] += 1 + math.Log(float64(n))
		}
		ix.full.add(i, v)
	}
	for i, f := range ix.docFiles {
		v := map[string]float64{}
		words(v, baseName(f.Path), 4)
		words(v, f.Role, 4)
		for _, h := range f.Headings {
			words(v, h, 1)
		}
		for w, n := range f.Words {
			v[w] += 1 + math.Log(float64(n))
		}
		ix.docs.add(i, v)
	}
	ix.name.done()
	ix.full.done()
	ix.docs.done()
}

func baseName(p string) string {
	b := path.Base(p)
	if i := strings.IndexByte(b, '.'); i > 0 {
		b = b[:i]
	}
	return b
}

func words(v map[string]float64, s string, w float64) {
	text.EachWord(s, func(t string) { v[t] += w })
}

// ---------- ranking ----------

type posting struct {
	doc int
	tf  float64
}

type bm25 struct {
	post map[string][]posting
	size []float64
	avg  float64
}

func newBM25(n int) *bm25 { return &bm25{post: map[string][]posting{}, size: make([]float64, n)} }

func (b *bm25) add(i int, v map[string]float64) {
	for w, tf := range v {
		b.post[w] = append(b.post[w], posting{i, tf})
		b.size[i] += tf
	}
}

func (b *bm25) done() {
	for _, s := range b.size {
		b.avg += s
	}
	b.avg /= float64(max(1, len(b.size)))
}

func (b *bm25) idf(w string) float64 {
	n, df := float64(len(b.size)), float64(len(b.post[w]))
	return math.Log(1 + (n-df+.5)/(df+.5))
}

// score returns the BM25 scores for the words, scaled so that the best is 1.
func (b *bm25) score(q []string) map[int]float64 {
	s := map[int]float64{}
	top := 1e-9
	for _, w := range q {
		idf := b.idf(w)
		for _, p := range b.post[w] {
			s[p.doc] += idf * p.tf * 2.2 / (p.tf + 1.2*(.25+.75*b.size[p.doc]/b.avg))
			top = max(top, s[p.doc])
		}
	}
	for k := range s {
		s[k] /= top
	}
	return s
}

// Hit is one ranked file.
type Hit struct {
	I     int
	Score float64
	Why   string // set when the file was reached through a link
}

func ranked(s map[int]float64) []Hit {
	out := make([]Hit, 0, len(s))
	for i, v := range s {
		out = append(out, Hit{I: i, Score: v})
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].Score != out[b].Score {
			return out[a].Score > out[b].Score
		}
		return out[a].I < out[b].I
	})
	return out
}

// Search ranks code files for the phrases: names and content by BM25, then one
// step along the links of the best ten.
func (ix *Index) Search(phrases []string) []Hit {
	q := text.Query(phrases)
	s := map[int]float64{}
	for _, b := range [...]*bm25{ix.name, ix.full} {
		for i, v := range b.score(q) {
			s[i] += v / 2
		}
	}
	for _, p := range phrases { // an exact symbol name is the strongest hint there is
		p = strings.Trim(strings.TrimSpace(p), "()$`")
		if len(p) < 4 || strings.ContainsAny(p, " \t") {
			continue
		}
		for i, f := range ix.G.Files {
			for _, y := range f.Syms {
				if y.Name == p {
					s[i] += .5
					break
				}
			}
		}
	}
	r := ranked(s)
	if len(r) == 0 {
		return nil
	}
	top := r[0].Score
	out := map[int]float64{}
	for _, h := range r {
		out[h.I] = h.Score / top
	}
	why := map[int]string{}
	lg := func(n float64) float64 { return math.Sqrt(math.Max(1, math.Log2(n))) }
	for _, h := range r[:min(10, len(r))] {
		near := map[int]float64{}
		for b := range ix.G.W[h.I] {
			near[b] = .8
		}
		for b, v := range ix.G.Co[h.I] {
			if v >= .4 {
				near[b] = 1
			}
		}
		for _, l := range ix.G.Links[h.I] {
			if l.Rel == graph.Twin {
				out[l.To] += .4 * h.Score / top
				if why[l.To] == "" {
					why[l.To] = "same constant " + l.Note + " as in " + baseName(ix.G.Files[h.I].Path)
				}
			}
		}
		for b, w := range near {
			out[b] += .5 * h.Score / top * w / lg(ix.G.Degree(b)) / lg(ix.G.Degree(h.I))
			if s[b] == 0 && why[b] == "" {
				why[b] = "linked to " + baseName(ix.G.Files[h.I].Path)
			}
		}
	}
	for i := range out {
		if p := ix.G.Files[i].Path; strings.Contains("/"+p, "/migrations/") || strings.HasPrefix(p, "lang/") {
			out[i] *= .4
		}
	}
	r = ranked(out)
	for i := range r {
		r[i].Why = why[r[i].I]
	}
	return r
}

// Lookup finds an indexed file by its path or by a unique ending of it.
func (ix *Index) Lookup(p string) (*x.File, error) {
	p = strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(p), "\\", "/"), "./")
	if r := filepath.ToSlash(ix.Root) + "/"; strings.HasPrefix(p, r) {
		p = p[len(r):]
	}
	if i := strings.LastIndexByte(p, ':'); i > 0 {
		p = p[:i]
	}
	if c, ok := ix.files[p]; ok {
		return c.doc, nil
	}
	var m []string
	for k := range ix.files {
		if p != "" && (strings.HasSuffix(k, "/"+p) || baseName(k) == p) {
			m = append(m, k)
		}
	}
	sort.Strings(m)
	switch {
	case len(m) == 1:
		return ix.files[m[0]].doc, nil
	case len(m) > 1:
		return nil, fmt.Errorf("%q matches %d files, give the full path: %s", p, len(m), strings.Join(m[:min(6, len(m))], ", "))
	}
	return nil, fmt.Errorf("%q is not in the index (unknown, ignored or withheld file); use grep or find_context", text.Mask(p))
}
