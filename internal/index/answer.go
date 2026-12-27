package index

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	x "repokin/internal/extract"
	"repokin/internal/graph"
	"repokin/internal/scan"
	"repokin/internal/text"
)

// Default answer sizes in tokens.
const (
	FindBudget    = 4500
	RelatedBudget = 600
	OutlineBudget = 400
	maxBudget     = 6000
	listBudget    = 1000 // the part of a find_context answer that lists files; the rest is code
)

func budget(n, def int) int {
	if n <= 0 {
		return def
	}
	return min(max(n, 150), maxBudget)
}

// page collects lines until the token budget is spent.
type page struct {
	b    strings.Builder
	left int
}

func (p *page) line(s string) bool { return p.put(text.Mask(s)) }

// put adds text that is already masked.
func (p *page) put(s string) bool {
	n := text.Tokens(s) + 1
	if n > p.left {
		return false
	}
	p.left -= n
	p.b.WriteString(s)
	p.b.WriteByte('\n')
	return true
}

// FindContext answers "where is the code about this" with files, line ranges and,
// when the budget is larger than the list, the text of the best matches.
func (ix *Index) FindContext(keywords []string, tokens int) (string, error) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if _, err := ix.refresh(); err != nil {
		return "", err
	}
	q := text.Query(keywords)
	if len(q) == 0 {
		return "Give 3 to 8 English keywords, for example [\"checkout\", \"discount\", \"trial\"].", nil
	}
	hits := ix.Search(keywords)
	docs := ranked(ix.docs.score(q))
	if len(hits) == 0 && len(docs) == 0 {
		return "Nothing found for these keywords. Try synonyms in the language of the code, or use grep.", nil
	}
	foot := "This is a starting list and may be incomplete. Open the listed ranges first; grep only for what is missing."
	const footCode = "The numbered lines above are the exact current text of the files, so do not open them again. If they answer the question, answer now. Otherwise open only the missing ranges from the list."
	total := budget(tokens, FindBudget) - text.Tokens(footCode) - 1
	p := &page{left: min(total, listBudget)}
	total -= p.left
	n := 0
	var bestDoc *x.File
	for _, d := range ix.preferLinked(docs, hits) {
		f := ix.docFiles[d.I]
		if n == 2 || d.Score < .6 {
			break
		}
		if !strings.Contains(f.Path, "/") { // README, AGENTS and the like are known to the agent
			continue
		}
		p.line("doc: " + f.Path + note(f.Role, 60))
		if n++; n == 1 {
			bestDoc = f
		}
	}
	var tests []string
	var list []Hit
	parts := map[int][]part{}
	key := map[int][]string{} // the matching symbols of the best files
	for _, h := range hits {
		f := ix.G.Files[h.I]
		if x.IsTest(f.Path) {
			if len(tests) < 3 && h.Score >= .15 {
				tests = append(tests, f.Path)
			}
			continue
		}
		if len(list) >= 6 && h.Score < .25 || len(list) >= 20 {
			continue
		}
		parts[h.I] = ix.ranges(f, q, 3)
		if len(list) < 6 {
			for _, r := range parts[h.I] {
				if len(text.Split(r.name)) >= 2 {
					key[h.I] = append(key[h.I], r.name)
				}
			}
		}
		list = append(list, h)
	}
	for main, h := range list {
		f := ix.G.Files[h.I]
		s := f.Path
		if len(parts[h.I]) > 0 {
			labels := make([]string, len(parts[h.I]))
			for i, r := range parts[h.I] {
				labels[i] = r.label
			}
			s += "  " + strings.Join(labels, ", ")
		}
		if main < 10 {
			s += ix.calls(h.I, list, key)
		}
		if main < 8 {
			s += note(f.Role, 90)
		}
		if h.Why != "" {
			s += "  (" + h.Why + ")"
		}
		if !p.line(s) {
			break
		}
	}
	if len(tests) > 0 {
		p.line("tests: " + strings.Join(tests, ", "))
	}
	if ix.Truncated > 0 {
		p.line(fmt.Sprintf("note: %d deeper files are not indexed because the repository is very large", ix.Truncated))
	}
	if p.left += total; total > 0 && ix.excerpts(p, bestDoc, list, parts, q) {
		foot = footCode
	}
	return p.b.String() + foot, nil
}

// part is a range of lines that fits the search words.
type part struct {
	label    string // as shown in the list
	name     string // symbol name, empty for a plain range
	from, to int    // first and last line, counted from 1
	v        float64
}

// preferLinked moves documents up that name the best code files, since several
// documents often share the words of a topic.
func (ix *Index) preferLinked(docs, hits []Hit) []Hit {
	docs = append([]Hit(nil), docs[:min(8, len(docs))]...)
	hits = hits[:min(8, len(hits))]
	for k, d := range docs {
		named := map[string]bool{}
		for _, r := range ix.docFiles[d.I].Refs {
			named[baseName(r.Name)] = true
		}
		n := 0
		for _, h := range hits {
			if named[baseName(ix.G.Files[h.I].Path)] {
				n++
			}
		}
		docs[k].Score += .6 * float64(n) / float64(max(1, len(hits)))
	}
	sort.SliceStable(docs, func(i, j int) bool { return docs[i].Score > docs[j].Score })
	return docs
}

// calls names the lines where a file uses the matching symbols of the best files.
func (ix *Index) calls(i int, list []Hit, key map[int][]string) string {
	var out []string
	for _, h := range list {
		if _, linked := ix.G.W[i][h.I]; !linked || h.I == i || len(out) == 2 {
			continue
		}
		for _, n := range key[h.I] {
			if l := lineList(ix.Root, ix.G.Files[i].Path, 2, n); l != "" {
				out = append(out, n+" "+l)
				break
			}
		}
	}
	if len(out) == 0 {
		return ""
	}
	return "  uses " + strings.Join(out, "; ")
}

func note(s string, n int) string {
	if s == "" {
		return ""
	}
	r := []rune(s)
	if len(r) > n {
		k := n
		for k > n/2 && r[k] != ' ' {
			k--
		}
		return "  - " + string(r[:k]) + "..."
	}
	return "  - " + s
}

// ranges picks the parts of a file that fit the search words best.
func (ix *Index) ranges(f *x.File, q []string, limit int) []part {
	src, err := scan.Read(ix.Root, f.Path)
	if err != nil || src == "" {
		return nil
	}
	lines := strings.Split(src, "\n")
	idf := make([]float64, len(q))
	pos := map[string]int{}
	for i, w := range q {
		idf[i] = ix.full.idf(w)
		pos[w] = i
	}
	hit := make([][]int, len(lines)) // search words per line
	for i, l := range lines {
		text.EachWord(l, func(w string) {
			if k, ok := pos[w]; ok {
				hit[i] = append(hit[i], k)
			}
		})
	}
	var parts []part
	for _, y := range f.Syms {
		seen := map[int]float64{}
		text.EachWord(y.Name, func(w string) {
			if k, ok := pos[w]; ok {
				seen[k] = 2.5
			}
		})
		size := y.End - y.Start + 1
		if y.Kind == "class" && size > 60 && len(f.Syms) > 1 || y.Kind == "type" && strings.HasSuffix(y.Name, "Props") {
			continue // too wide or too thin to be worth opening
		}
		for i := y.Start - 1; i < y.End && i < len(lines); i++ {
			for _, k := range hit[i] {
				if seen[k] < 1 {
					seen[k] += .34
				}
			}
		}
		v := 0.
		for k, n := range seen {
			v += n * idf[k]
		}
		if size > 150 {
			v *= .6
		}
		if v > 0 {
			at, from, to := span(y.Start, y.End), y.Start, y.End
			if size > wide {
				if a, b := densest(hit, idf, y.Start-1, min(y.End, len(lines))); b-a < size/2 {
					at, from, to = span(a+1, b+1)+" (inside "+at+")", a+1, b+1
				}
			}
			parts = append(parts, part{y.Name + " " + at, y.Name, from, to, v})
		}
	}
	if len(parts) == 0 { // views, routes and config: the densest groups of matching lines
		const gap = 10
		for i := 0; i < len(lines); i++ {
			if len(hit[i]) == 0 {
				continue
			}
			j, last := i, i
			seen := map[int]bool{}
			n := 0
			for ; j < len(lines) && j-last <= gap && j-i < 120; j++ {
				for _, k := range hit[j] {
					seen[k] = true
					n++
				}
				if len(hit[j]) > 0 {
					last = j
				}
			}
			v := .02 * float64(n)
			for k := range seen {
				v += idf[k]
			}
			parts = append(parts, part{"lines " + span(i+1, last+1), "", i + 1, last + 1, v})
			i = last
		}
		limit = min(limit, 2)
	}
	sort.SliceStable(parts, func(a, b int) bool { return parts[a].v > parts[b].v })
	keep := parts[:min(limit, len(parts))]
	var out []part
	for _, r := range keep {
		if r.v >= keep[0].v*.4 {
			out = append(out, r)
		}
	}
	return out
}

// wide is the length from which a function is too long to be a useful answer.
const wide = 100

// densest finds the up to 40 lines between from and to that cover the search
// words best, and returns the first and last line with a match.
func densest(hit [][]int, idf []float64, from, to int) (int, int) {
	best, a, b := 0., from, to-1
	for i := from; i < to; i++ {
		if len(hit[i]) == 0 {
			continue
		}
		seen := map[int]bool{}
		v, last := 0., i
		for j := i; j < to && j < i+40; j++ {
			for _, k := range hit[j] {
				if v += .1 * idf[k]; !seen[k] {
					seen[k] = true
					v += idf[k]
				}
				last = j
			}
		}
		if v > best {
			best, a, b = v, i, last
		}
	}
	return max(from, a-2), min(to-1, b+2)
}

func span(a, b int) string {
	if a == b {
		return fmt.Sprint(a)
	}
	return fmt.Sprintf("%d-%d", a, b)
}

// Outline lists the parts of one file.
func (ix *Index) Outline(file string, tokens int) (string, error) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if _, err := ix.refresh(); err != nil {
		return "", err
	}
	f, err := ix.Lookup(file)
	if err != nil {
		return "", err
	}
	p := &page{left: budget(tokens, OutlineBudget) - 20}
	p.line(fmt.Sprintf("%s  %d lines%s", f.Path, f.Lines, note(f.Role, 120)))
	if f.Lang == "doc" {
		for _, h := range f.Headings {
			if !p.line("  " + h) {
				break
			}
		}
		return p.b.String(), nil
	}
	left := 0
	for _, r := range f.Routes {
		if !p.line(fmt.Sprintf("  %s %s %s", r.Verb, r.URI, short(r.Class+r.Page+r.View))) {
			left++
		}
	}
	for _, y := range f.Syms {
		if left > 0 || !p.line("  "+span(y.Start, y.End)+" "+y.Name) {
			left++
		}
	}
	if left > 0 {
		p.left += 20
		p.line(fmt.Sprintf("  (%d more, raise budget)", left))
	}
	if len(f.Syms)+len(f.Routes) == 0 {
		p.line("  no named parts")
	}
	return p.b.String(), nil
}

func short(c string) string { return c[strings.LastIndexByte(c, '\\')+1:] }

// Related answers "what else is touched by a change here".
func (ix *Index) Related(file, symbol string, tokens int) (string, error) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if _, err := ix.refresh(); err != nil {
		return "", err
	}
	f, err := ix.Lookup(file)
	if err != nil {
		return "", err
	}
	a, ok := ix.G.ByPath[f.Path]
	if !ok {
		return "", fmt.Errorf("%s is a document; related works on code files", f.Path)
	}
	symbol = strings.Trim(strings.TrimSpace(symbol), "()$ ")
	if i := strings.LastIndexAny(symbol, ".:>\\"); i >= 0 {
		symbol = symbol[i+1:]
	}
	p := &page{left: budget(tokens, RelatedBudget) - 25}
	if symbol != "" {
		return ix.usage(p, f, a, symbol)
	}
	p.line(fmt.Sprintf("%s  %d lines%s", f.Path, f.Lines, note(f.Role, 90)))
	score := ix.G.Related(a)
	type group struct {
		title string
		files []int
	}
	groups := []*group{{title: "used by"}, {title: "tests"}, {title: "uses"}, {title: "often changed together"}, {title: "one step away"}}
	place := map[int]int{}
	rel := map[int]string{}
	for _, l := range ix.G.Links[a] {
		g := 2
		switch {
		case l.Rel == graph.Changes:
			g = 3
		case l.Rel == graph.Twin:
			g = 0
		case x.IsTest(ix.G.Files[l.To].Path):
			g = 1
		case !l.Out:
			g = 0
		}
		if o, ok := place[l.To]; !ok || g < o {
			place[l.To] = g
		}
		if l.Rel != graph.Import && l.Rel != graph.SameNS && l.Rel != graph.Changes && l.Rel != graph.Tests {
			r := graph.Names[l.Rel]
			if l.Note != "" && (l.Rel == graph.Route || l.Rel == graph.Calls || l.Rel == graph.Twin) {
				r += " " + l.Note
			}
			if rel[l.To] != "" {
				r = rel[l.To] + ", " + r
			}
			rel[l.To] = r
		}
	}
	far := 0
	for _, h := range ranked(score) {
		g, ok := place[h.I]
		if !ok {
			if far == 5 || ix.G.Co[a][h.I] < .2 && h.Score < .35 {
				continue
			}
			far++
			g = 4
			if ix.G.Co[a][h.I] >= .2 {
				g = 3
			}
		}
		groups[g].files = append(groups[g].files, h.I)
	}
	limits := [...]int{12, 5, 10, 5, 5}
	name := baseName(f.Path)
	names := []string{name}
	if f.Lang == "js" { // users name the exports, not the file
		names = nil
		for _, y := range f.Syms {
			if len(names) < 12 {
				names = append(names, y.Name)
			}
		}
	}
	for i, g := range groups {
		if len(g.files) == 0 {
			continue
		}
		if !p.line(fmt.Sprintf("%s (%d):", g.title, len(g.files))) {
			break
		}
		for k, t := range g.files {
			if k == limits[i] {
				p.line(fmt.Sprintf("  and %d more", len(g.files)-k))
				break
			}
			s := "  " + ix.G.Files[t].Path
			if i == 0 {
				s += lineList(ix.Root, ix.G.Files[t].Path, 3, names...)
			}
			if rel[t] != "" {
				s += "  " + rel[t]
			}
			if !p.line(s) {
				break
			}
		}
	}
	if len(score) == 0 {
		p.line("no links found; use grep for " + name)
	}
	return p.b.String() + "Links come from imports, routes, views and history; dynamic calls can be missing.", nil
}

// usage lists the lines that name a symbol, files linked to its own file first.
func (ix *Index) usage(p *page, f *x.File, a int, symbol string) (string, error) {
	at := ""
	for _, y := range f.Syms {
		if y.Name == symbol {
			at = "  " + span(y.Start, y.End)
			break
		}
	}
	if at == "" {
		return "", fmt.Errorf("%s has no symbol %q; call outline to see its symbols", f.Path, text.Mask(symbol))
	}
	p.line(f.Path + "  " + symbol + at)
	want := text.Split(symbol)
	type use struct {
		path   string
		lines  string
		linked bool
		test   bool
	}
	var uses []use
	for i, g := range ix.G.Files {
		if i == a {
			continue
		}
		ok := true
		for _, w := range want {
			if g.Words[w] == 0 {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		if l := lineList(ix.Root, g.Path, 6, symbol); l != "" {
			_, linked := ix.G.W[a][i]
			uses = append(uses, use{g.Path, l, linked, x.IsTest(g.Path)})
		}
	}
	sort.SliceStable(uses, func(i, j int) bool {
		if uses[i].test != uses[j].test {
			return !uses[i].test
		}
		return uses[i].linked && !uses[j].linked
	})
	if len(uses) == 0 {
		p.line("not named in any other file")
	} else {
		p.line(fmt.Sprintf("named in %d other files:", len(uses)))
	}
	for i, u := range uses {
		s := "  " + u.path + u.lines
		if !u.linked {
			s += "  (same name, no import found)"
		}
		if !p.line(s) {
			p.left += 20
			p.line(fmt.Sprintf("  and %d more, raise budget", len(uses)-i))
			break
		}
	}
	return p.b.String(), nil
}

// bareName reports whether a line holds only a name, as in a multi-line import.
func bareName(line string, words []string) bool {
	line = strings.TrimSuffix(strings.TrimPrefix(line, "type "), ",")
	for _, w := range words {
		if line == w {
			return true
		}
	}
	return false
}

// lineList returns ":12, :40" for the lines of a file that use one of the words.
func lineList(root, file string, limit int, words ...string) string {
	at, n := useLines(root, file, limit, words...)
	var out []string
	for _, l := range at {
		out = append(out, fmt.Sprintf(":%d", l))
	}
	if n > limit {
		out = append(out, fmt.Sprintf("+%d", n-limit))
	}
	return strings.Join(out, ", ")
}

// useLines returns the first lines of a file that use one of the words, and how
// many there are.
func useLines(root, file string, limit int, words ...string) ([]int, int) {
	if len(words) == 0 {
		return nil, 0
	}
	src, err := scan.Read(root, file)
	if err != nil {
		return nil, 0
	}
	alt := make([]string, len(words))
	for i, w := range words {
		alt[i] = regexp.QuoteMeta(w)
	}
	re, err := regexp.Compile(`(?:^|[^\w$])(?:` + strings.Join(alt, "|") + `)(?:$|[^\w])`)
	if err != nil {
		return nil, 0
	}
	var out []int
	n := 0
	for i, l := range strings.Split(src, "\n") {
		if re.MatchString(l) {
			t := strings.TrimSpace(l)
			if strings.HasPrefix(t, "use ") || strings.HasPrefix(t, "import ") || bareName(t, words) {
				continue // the import line is not where it is used
			}
			if n++; n <= limit {
				out = append(out, i+1)
			}
		}
	}
	return out, n
}
