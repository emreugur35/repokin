// Package index keeps an in-memory index of one repository and answers questions about it.
package index

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"path"
	"path/filepath"
	"regexp"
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
	weights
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
	chosen  chosen

	G         *graph.Graph
	name      *bm25 // path and symbol names
	full      *bm25 // the same plus file content
	docs      *bm25
	docFiles  []*x.File
	conf      *bm25 // settings, build files and translations
	confFiles []*x.File
	// Files left out because the repository is too large.
	Truncated, TruncatedDocs, TruncatedConf int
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

// Settings is the number of indexed config files.
func (ix *Index) Settings() int { return len(ix.confFiles) }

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
		if old, ok := ix.files[c.Path]; !ok || old.File != c.File || old.doc != c.doc {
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
	ix.built = false // if this fails, the next call starts again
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
		return cached{File: f}
	}
	if x.Lang(f.Path) == "conf" && x.Data(f.Path, src) {
		return cached{File: f}
	}
	doc := x.Parse(f.Path, src)
	if doc.Lang == "" { // a program without an extension that does not tell its language
		return cached{File: f}
	}
	return cached{f, doc, weigh(doc)}
}

// limit keeps code before tests, and then the files closest to the top, when a
// repository is too large.
func (ix *Index) limit(all []scan.File) []scan.File {
	var code, docs, conf []scan.File
	for _, f := range all {
		switch x.Lang(f.Path) {
		case "doc":
			docs = append(docs, f)
		case "conf":
			conf = append(conf, f)
		default:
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
	conf, ix.TruncatedConf = cut(ix.settings(conf), MaxConf)
	return slices.Concat(code, docs, conf)
}

var dullDir = map[string]bool{"app": true, "resource": true, "js": true, "http": true, "src": true, "internal": true, "lib": true}

func (ix *Index) build() {
	paths := make([]string, 0, len(ix.files))
	for p := range ix.files {
		paths = append(paths, p)
	}
	sort.Strings(paths) // same input, same answer
	var code []*x.File
	var names, titles, settings []weights
	ix.docFiles, ix.confFiles = nil, nil
	for _, p := range paths {
		if c := ix.files[p]; c.doc == nil {
			continue
		} else if c.doc.Lang == "doc" {
			ix.docFiles, titles = append(ix.docFiles, c.doc), append(titles, c.weights)
		} else if c.doc.Lang == "conf" {
			ix.confFiles, settings = append(ix.confFiles, c.doc), append(settings, c.weights)
		} else {
			code, names = append(code, c.doc), append(names, c.weights)
		}
	}
	changes := make([][]string, len(ix.commits))
	for i, c := range ix.commits {
		changes[i] = c.Files
	}
	ix.G = graph.Build(code, ix.env, changes)
	ix.name, ix.full = newBM25(names, false), newBM25(names, true)
	ix.docs, ix.conf = newBM25(titles, true), newBM25(settings, true)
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
	onward   = .2 // what a file passes on to the files it is linked with
	inPath   = .5 // bonus for search words in the file name and its folder
	aside    = .7 // what is left for examples, fixtures and the like
)

type posting struct {
	doc int
	tf  float64
}

// bm25 ranks files by the words in them. There is no table of all words, which
// would have to follow every edit: the files know their words, and it takes about
// 1 ms to ask 1,000 of them for the words of a question.
type bm25 struct {
	files   []weights
	content bool // the content counts too, not only the names
	avg     float64
	post    map[string][]posting // of the words of the current question
}

// weights is what one file adds to the ranking.
type weights struct {
	names      map[string]float64 // words of the path and of the symbols or headings
	words      map[string]int     // words of the content
	name, full float64            // sum of the weights, without and with the content
	path       []string           // words of the file name and its folder
	aside      bool               // an example, a fixture and the like
}

func newBM25(files []weights, content bool) *bm25 {
	b := &bm25{files: files, content: content, post: map[string][]posting{}}
	for i := range files {
		b.avg += b.size(i)
	}
	b.avg /= float64(max(1, len(files)))
	return b
}

// weigh prepares a file for the ranking.
func weigh(f *x.File) weights {
	v := map[string]float64{}
	if f.Lang == "conf" {
		words(v, f.Path, 3)
	} else {
		words(v, baseName(f.Path), 4)
	}
	if f.Lang == "doc" {
		words(v, f.Role, 4)
		for _, h := range f.Headings {
			words(v, h.Text, 1)
		}
	} else if f.Lang != "conf" {
		text.EachWord(path.Dir(f.Path), func(w string) {
			if !dullDir[w] {
				v[w] += 2
			}
		})
		for _, s := range f.Syms {
			words(v, s.Name, 2)
		}
	}
	all := weights{names: v, words: f.Words, path: text.Split(baseName(f.Path) + " " + path.Base(path.Dir(f.Path))), aside: side.MatchString(f.Path)}
	sum := func(s *float64, tf float64) { *s += math.Round(tf*1024) / 1024 } // exact, so the order of the map does not matter
	for w, tf := range v {
		sum(&all.name, tf)
		sum(&all.full, all.of(w, true))
	}
	for w := range f.Words {
		if v[w] == 0 {
			sum(&all.full, all.of(w, true))
		}
	}
	return all
}

// of returns the weight of a word in the file, 0 when it is not there.
func (f *weights) of(w string, content bool) float64 {
	tf := f.names[w]
	if content {
		if n := f.words[w]; n > 0 {
			tf += 1 + math.Log(float64(n))
		}
	}
	return tf
}

func (b *bm25) size(i int) float64 {
	if b.content {
		return b.files[i].full
	}
	return b.files[i].name
}

// with returns the files that hold a word.
func (b *bm25) with(w string) []posting {
	l, ok := b.post[w]
	if !ok {
		for i := range b.files {
			if tf := b.files[i].of(w, b.content); tf > 0 {
				l = append(l, posting{i, tf})
			}
		}
		b.post[w] = l
	}
	return l
}

func (b *bm25) idf(w string) float64 {
	n, df := float64(len(b.files)), float64(len(b.with(w)))
	return math.Log(1 + (n-df+.5)/(df+.5))
}

func (b *bm25) has(w string, doc int) bool {
	l := b.with(w)
	k := sort.Search(len(l), func(i int) bool { return l[i].doc >= doc })
	return k < len(l) && l[k].doc == doc
}

// score returns the BM25 score of every file for the words, scaled so that the
// best is 1. It is 0 for a file without any of them. With up to MaxFiles files an
// array beats a map ten times, and also WAND and MaxScore, which skip files.
func (b *bm25) score(q []string) []float64 {
	s := make([]float64, len(b.files))
	top := 1e-9
	for _, w := range q {
		idf := b.idf(w)
		for _, p := range b.with(w) {
			s[p.doc] += idf * p.tf * (k1 + 1) / (p.tf + k1*(1-bLength+bLength*b.size(p.doc)/b.avg))
			top = max(top, s[p.doc])
		}
	}
	for i := range s {
		s[i] /= top
	}
	return s
}

// Hit is one ranked file.
type Hit struct {
	I     int
	Score float64
	Why   string // set when the file was reached through a link
}

// best returns the files with a score, the best first.
func best(s []float64) []Hit {
	out := make([]Hit, 0, len(s))
	for i, v := range s {
		if v > 0 {
			out = append(out, Hit{I: i, Score: v})
		}
	}
	return order(out)
}

func ranked(s map[int]float64) []Hit {
	out := make([]Hit, 0, len(s))
	for i, v := range s {
		out = append(out, Hit{I: i, Score: v})
	}
	return order(out)
}

func order(l []Hit) []Hit {
	for i, h := range l {
		l[i].Score = math.Round(h.Score*1e9) / 1e9 // sums in another order differ in the last digits
	}
	slices.SortFunc(l, func(a, b Hit) int { return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(a.I, b.I)) })
	return l
}

// Search ranks code files for the phrases: names and content by BM25, then one
// step along the links of the best ten.
func (ix *Index) Search(phrases []string) []Hit { return ix.search(phrases, nil) }

// search also takes files that are known to show a text of the question.
func (ix *Index) search(phrases []string, shows map[string]bool) []Hit {
	q := text.Query(phrases)
	for _, b := range [...]*bm25{ix.name, ix.full, ix.docs, ix.conf} {
		clear(b.post)
	}
	s := ix.name.score(q)
	all, has := 0., make([]float64, len(s)) // search words, weighted by how rare they are
	for _, w := range q {
		v := ix.full.idf(w)
		all += v
		for _, p := range ix.full.with(w) {
			has[p.doc] += v
		}
	}
	top := 0.
	for i, v := range ix.full.score(q) {
		if v > 0 {
			s[i] = (nameOnly*s[i] + (1-nameOnly)*v) * math.Pow(has[i]/all, coverage)
			top = max(top, s[i])
		}
	}
	for i := range s {
		if s[i] > 0 {
			f := &ix.full.files[i]
			s[i] += inPath * top * f.inPath(q)
			if f.aside {
				s[i] *= aside
			}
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
	for i, f := range ix.G.Files {
		if shows[f.Path] {
			s[i] += .5
		}
	}
	r := best(s)
	if len(r) == 0 {
		return nil
	}
	top = r[0].Score
	out := make([]float64, len(s))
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
	for i, v := range out {
		if p := ix.G.Files[i].Path; v > 0 && (strings.HasPrefix(p, "migrations/") || strings.Contains(p, "/migrations/") || strings.HasPrefix(p, "lang/")) {
			out[i] *= .4
		}
	}
	r = best(out)
	for i := range r {
		r[i].Why = why[r[i].I]
	}
	return r
}

// side matches folders with code that shows, measures or keeps alive other code.
var side = regexp.MustCompile(`(?i)(?:^|/)(?:_?examples?|samples?|demos?|bench(?:marks?)?|fixtures?|testdata|compat|legacy|deprecated|third[_-]party)/|\.d\.ts$`)

// inPath is the share of the search words that the file name or its folder holds.
// A common beginning counts: depend stands for dependencies.
func (f *weights) inPath(q []string) float64 {
	n := 0
	for _, w := range q {
		if slices.ContainsFunc(f.path, func(h string) bool {
			return h == w || len(h) > 2 && len(w) > 2 && (strings.HasPrefix(h, w) || strings.HasPrefix(w, h))
		}) {
			n++
		}
	}
	return float64(n) / float64(len(q))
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
