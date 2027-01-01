// Package index keeps an in-memory index of one repository and answers questions about it.
package index

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"path"
	"path/filepath"
	"runtime"
	"slices"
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
	// MaxFiles and MaxDocs are the size this version is built for. Documents have
	// their own limit, so that a large archive of notes cannot push out the code.
	MaxFiles = 6000
	MaxDocs  = 1500
)

type cached struct {
	scan.File
	doc *x.File
}

// texts holds files that were quoted lately.
type texts struct {
	mu   sync.Mutex
	file map[string]source
	size int
}

type source struct {
	scan.File
	lines []string
}

// keepText is how many bytes of file text stay in memory between calls.
const keepText = 32 << 20

// lines returns the text of a file. It is kept as long as the file has the size
// and time of the last refresh, because one answer reads the same files often.
func (ix *Index) lines(path string) []string {
	now, known := ix.files[path]
	t := &ix.texts
	t.mu.Lock()
	have, ok := t.file[path]
	t.mu.Unlock()
	if ok && known && have.File == now.File {
		return have.lines
	}
	src, err := ix.tree.Read(path)
	if err != nil || src == "" {
		return nil
	}
	l := strings.Split(src, "\n")
	if known {
		t.mu.Lock()
		if t.file == nil || t.size > keepText {
			t.file, t.size = map[string]source{}, 0
		}
		t.file[path] = source{now.File, l}
		t.size += len(src)
		t.mu.Unlock()
	}
	return l
}

// Index is safe for concurrent use; every call sees the current work tree.
type Index struct {
	Root string

	tree    *scan.Tree
	list    scan.Listing
	mu      sync.Mutex
	files   map[string]cached
	head    string
	commits []scan.Commit
	project []scan.File // files that define import names
	roots   []string    // folders that "@/" can stand for
	env     graph.Env
	place   map[string]int // order in which files are kept, only for a repository that is too large
	built   bool
	texts   texts

	G        *graph.Graph
	name     *bm25 // path and symbol names
	full     *bm25 // the same plus file content
	docs     *bm25
	docFiles []*x.File
	// Files left out because the repository is too large.
	Truncated, TruncatedDocs int
}

// Open prepares an index for the repository or folder that contains dir.
func Open(dir string) (*Index, error) {
	t, err := scan.Open(dir)
	if err != nil {
		return nil, err
	}
	return &Index{Root: t.Root, tree: t, files: map[string]cached{}}, nil
}

// Documents is the number of indexed documents.
func (ix *Index) Documents() int { return len(ix.docFiles) }

// Refresh brings the index in line with the work tree. Only files whose size or
// modification time changed are read again. It reports how many were.
func (ix *Index) Refresh() (int, error) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	return ix.refresh()
}

func (ix *Index) refresh() (int, error) {
	var head string
	var wg sync.WaitGroup
	// The history is read next to the file list. Its repositories are known
	// before the list, except on the first call for a folder that is none itself.
	guess := ix.list.Repos
	if !ix.built && ix.tree.IsRepo() {
		guess = []string{""}
	}
	commits := ix.commits
	history := func(repos []string) {
		defer wg.Done()
		if ix.built {
			if head = ix.tree.Head(repos); head != ix.head {
				commits = ix.tree.History(repos, maxCommits, maxCommitFiles)
			}
			return
		}
		// The first time both are needed. A commit made right now counts with the next one.
		var both sync.WaitGroup
		both.Add(1)
		go func() { defer both.Done(); commits = ix.tree.History(repos, maxCommits, maxCommitFiles) }()
		head = ix.tree.Head(repos)
		both.Wait()
	}
	wg.Add(1)
	go history(guess)
	l, err := ix.tree.List()
	if err != nil {
		wg.Wait()
		return 0, err
	}
	if !slices.Equal(l.Repos, guess) {
		wg.Wait()
		wg.Add(1)
		go history(l.Repos)
	}
	ix.list = l
	list := ix.limit(l.Files)
	project := l.Project
	next := make(map[string]cached, len(list))
	var todo []scan.File
	for _, f := range list {
		if c, ok := ix.files[f.Path]; ok && c.File == f {
			next[f.Path] = c
		} else {
			todo = append(todo, f)
		}
	}
	parsed := make([]cached, len(todo))
	jobs := make(chan batch)
	for range min(runtime.NumCPU(), max(1, len(todo))) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := ix.tree.Reader()
			defer r.Close()
			for b := range jobs {
				for i := b.from; i < b.to; i++ {
					parsed[i] = parse(r, todo[i])
				}
			}
		}()
	}
	for _, b := range batches(todo) {
		jobs <- b
	}
	close(jobs)
	wg.Wait()
	changed := 0
	for _, c := range parsed {
		next[c.Path] = c // also when it has no text, or it would be read again every time
		if old, ok := ix.files[c.Path]; !ok || old != c {
			changed++
		}
	}
	roots := defaultRoots(list)
	same := slices.Equal(project, ix.project) && slices.Equal(roots, ix.roots)
	if ix.built && changed == 0 && len(next) == len(ix.files) && head == ix.head && same {
		return 0, nil
	}
	if !same || !ix.built {
		ix.project, ix.roots, ix.env = project, roots, environment(ix.tree, project, roots)
	}
	ix.files, ix.head, ix.commits = next, head, commits
	ix.build()
	ix.built = true
	return changed, nil
}

// batch is a part of a list of files that one goroutine reads.
type batch struct {
	from, to int
	size     int64
}

// batches cuts a list of files into parts of similar size. Neighbours stay
// together, because they share a folder. The heavy parts come first, so that no
// processor is left alone with one at the end.
func batches(files []scan.File) []batch {
	var out []batch
	for i, f := range files {
		if n := len(out); n > 0 && i-out[n-1].from < 16 && out[n-1].size+f.Size <= 64<<10 {
			out[n-1].to, out[n-1].size = i+1, out[n-1].size+f.Size
		} else {
			out = append(out, batch{i, i + 1, f.Size})
		}
	}
	slices.SortStableFunc(out, func(a, b batch) int { return cmp.Compare(b.size, a.size) })
	return out
}

// parse reads one file. The result has no doc when there is no text in it. An
// empty Python file still counts, because it can mark a package.
func parse(r *scan.Reader, f scan.File) cached {
	src, err := r.Read(f.Path)
	if err != nil {
		f.Mtime = 0 // no date fits, so the next refresh tries again
	}
	if err != nil || src == "" && f.Size > 0 {
		return cached{f, nil}
	}
	return cached{f, x.Parse(f.Path, src)}
}

// limit keeps code before tests, and then the files closest to the top, when a
// repository is too large.
func (ix *Index) limit(all []scan.File) []scan.File {
	var code, docs []scan.File
	for _, f := range all {
		if x.Lang(f.Path) == "doc" {
			docs = append(docs, f)
		} else {
			code = append(code, f)
		}
	}
	cut := func(l []scan.File, n int) ([]scan.File, int) {
		if len(l) <= n {
			return l, 0
		}
		if ix.place == nil {
			ix.place = map[string]int{}
		}
		for _, f := range l {
			if _, ok := ix.place[f.Path]; !ok {
				ix.place[f.Path] = strings.Count(f.Path, "/")
				if x.IsTest(f.Path) {
					ix.place[f.Path] += 1 << 20
				}
			}
		}
		sort.SliceStable(l, func(i, j int) bool { return ix.place[l[i].Path] < ix.place[l[j].Path] })
		return l[:n], len(l) - n
	}
	code, ix.Truncated = cut(code, MaxFiles)
	docs, ix.TruncatedDocs = cut(docs, MaxDocs)
	return append(code, docs...)
}

var dullDir = map[string]bool{"app": true, "resource": true, "js": true, "http": true, "src": true, "internal": true, "lib": true}

func (ix *Index) build() {
	paths := make([]string, 0, len(ix.files))
	for p := range ix.files {
		paths = append(paths, p)
	}
	sort.Strings(paths) // same input, same answer
	var code []*x.File
	ix.docFiles = nil
	for _, p := range paths {
		if d := ix.files[p].doc; d == nil {
			continue
		} else if d.Lang == "doc" {
			ix.docFiles = append(ix.docFiles, d)
		} else {
			code = append(code, d)
		}
	}
	changes := make([][]string, len(ix.commits))
	for i, c := range ix.commits {
		changes[i] = c.Files
	}
	var wg sync.WaitGroup
	defer wg.Wait()
	ix.name, ix.full, ix.docs = newBM25(len(code)), newBM25(len(code)), newBM25(len(ix.docFiles))
	wg.Add(2)
	go func() { defer wg.Done(); ix.G = graph.Build(code, ix.env, changes) }()
	go func() { defer wg.Done(); ix.addDocs() }()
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
		for w, tf := range v {
			ix.name.add(i, w, tf)
		}
		ix.full.addText(i, v, f.Words)
	}
	ix.name.done()
	ix.full.done()
}

// addDocs fills the index of the documents.
func (ix *Index) addDocs() {
	for i, f := range ix.docFiles {
		v := map[string]float64{}
		words(v, baseName(f.Path), 4)
		words(v, f.Role, 4)
		for _, h := range f.Headings {
			words(v, h.Text, 1)
		}
		ix.docs.addText(i, v, f.Words)
	}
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

// Weights of the ranking. They were chosen on 16 repositories in nine languages:
// a commit title had to find the files of its commit.
const (
	k1       = 1.2
	bLength  = .6 // how much a long file counts less
	nameOnly = .4 // share of the index that holds only names; the rest has content too
	coverage = .2 // how much a file loses for the search terms it does not have
	onward   = .5 // what a file passes on to the files it is linked with
)

type posting struct {
	doc int
	tf  float64
}

type bm25 struct {
	post map[string]*[]posting
	size []float64
	avg  float64
}

func newBM25(n int) *bm25 { return &bm25{post: map[string]*[]posting{}, size: make([]float64, n)} }

func (b *bm25) add(i int, w string, tf float64) {
	l := b.post[w]
	if l == nil {
		l = new([]posting)
		b.post[w] = l
	}
	*l = append(*l, posting{i, tf})
	b.size[i] += math.Round(tf*1024) / 1024 // exact, so the order of the words does not matter
}

// addText adds the words of a text and those of its names, which weigh more.
func (b *bm25) addText(i int, names map[string]float64, words map[string]int) {
	for w, tf := range names {
		if n := words[w]; n > 0 {
			tf += 1 + math.Log(float64(n))
		}
		b.add(i, w, tf)
	}
	for w, n := range words {
		if names[w] == 0 {
			b.add(i, w, 1+math.Log(float64(n)))
		}
	}
}

// with returns the files that hold a word.
func (b *bm25) with(w string) []posting {
	if l := b.post[w]; l != nil {
		return *l
	}
	return nil
}

func (b *bm25) done() {
	for _, s := range b.size {
		b.avg += s
	}
	b.avg /= float64(max(1, len(b.size)))
}

func (b *bm25) idf(w string) float64 {
	n, df := float64(len(b.size)), float64(len(b.with(w)))
	return math.Log(1 + (n-df+.5)/(df+.5))
}

func (b *bm25) has(w string, doc int) bool {
	l := b.with(w)
	k := sort.Search(len(l), func(i int) bool { return l[i].doc >= doc })
	return k < len(l) && l[k].doc == doc
}

// score returns the BM25 scores for the words, scaled so that the best is 1.
func (b *bm25) score(q []string) map[int]float64 {
	s := map[int]float64{}
	top := 1e-9
	for _, w := range q {
		idf := b.idf(w)
		for _, p := range b.with(w) {
			s[p.doc] += idf * p.tf * (k1 + 1) / (p.tf + k1*(1-bLength+bLength*b.size[p.doc]/b.avg))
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
		out = append(out, Hit{I: i, Score: math.Round(v*1e9) / 1e9}) // sums in another order differ in the last digits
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
	for k, b := range [...]*bm25{ix.name, ix.full} {
		w := nameOnly
		if k == 1 {
			w = 1 - w
		}
		for i, v := range b.score(q) {
			s[i] += v * w
		}
	}
	all := 0.
	for _, w := range q {
		all += ix.full.idf(w)
	}
	for i := range s {
		has := 0.
		for _, w := range q {
			if ix.full.has(w, i) {
				has += ix.full.idf(w)
			}
		}
		s[i] *= math.Pow(has/all, coverage)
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
			if l.Rel == graph.Twin || l.Rel == graph.Mirror {
				out[l.To] += .4 * h.Score / top
				if why[l.To] == "" {
					why[l.To] = "same constant " + l.Note + " as in " + baseName(ix.G.Files[h.I].Path)
					if l.Rel == graph.Mirror {
						why[l.To] = "same values in " + l.Note
					}
				}
			}
		}
		for b, w := range near {
			out[b] += onward * h.Score / top * w / lg(ix.G.Degree(b)) / lg(ix.G.Degree(h.I))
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

// Lookup finds an indexed file by its path or by a unique ending of it. Models copy
// paths from many places, so quotes, a link or line numbers around it do not matter.
func (ix *Index) Lookup(p string) (*x.File, error) {
	p = strings.TrimPrefix(strings.ReplaceAll(strings.Trim(p, " \t\r\n`'\""), "\\", "/"), "file://")
	p = strings.TrimPrefix(strings.TrimPrefix(p, filepath.ToSlash(ix.Root)+"/"), "./")
	if i := strings.Index(p, "#L"); i > 0 {
		p = p[:i]
	}
	if i := strings.IndexByte(p[min(2, len(p)):], ':'); i >= 0 { // the colon of C:/ stays
		p = p[:i+2]
	}
	if p == "" {
		return nil, errors.New(`the argument "file" is missing; call this tool again with {"file": "the path"}`)
	}
	if c, ok := ix.files[p]; ok && c.doc != nil {
		return c.doc, nil
	}
	if filepath.IsAbs(filepath.FromSlash(p)) { // the project may have been opened through a link
		if r, err := filepath.EvalSymlinks(filepath.FromSlash(p)); err == nil {
			if c := ix.files[strings.TrimPrefix(filepath.ToSlash(r), filepath.ToSlash(ix.Root)+"/")]; c.doc != nil {
				return c.doc, nil
			}
		}
	}
	var m, like []string
	end, folder, name := "/"+p, strings.TrimSuffix(p, "/")+"/", baseName(p)
	for k, c := range ix.files {
		switch {
		case c.doc == nil:
		case strings.HasSuffix(k, end) || strings.HasSuffix("/"+strings.TrimSuffix(k, path.Ext(k)), end) || baseName(k) == p:
			m = append(m, k)
		case strings.EqualFold(baseName(k), name) || strings.HasPrefix(k, folder):
			like = append(like, k)
		}
	}
	sort.Strings(m)
	sort.Strings(like)
	known := strings.Split(p, "/")
	shared := func(k string) (n int) { // folders that both paths have
		for _, d := range strings.Split(path.Dir(k), "/") {
			if slices.Contains(known, d) {
				n++
			}
		}
		return n
	}
	sort.SliceStable(like, func(i, j int) bool { return shared(like[i]) > shared(like[j]) })
	p = cutLine(text.Mask(cutLine(p)))
	switch {
	case len(m) == 1:
		return ix.files[m[0]].doc, nil
	case len(m) > 1:
		return nil, fmt.Errorf("%q matches %d files, give the full path: %s", p, len(m), strings.Join(m[:min(6, len(m))], ", "))
	case len(like) > 0:
		return nil, fmt.Errorf("%q is not in the index; give the path of one file, similar are %d: %s", p, len(like), strings.Join(like[:min(6, len(like))], ", "))
	}
	return nil, fmt.Errorf("%q is not in the index (unknown, ignored or withheld file); use grep or find_context", p)
}
