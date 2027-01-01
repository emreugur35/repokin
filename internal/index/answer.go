package index

import (
	"fmt"
	"path"
	"regexp"
	"slices"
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
	RelatedBudget = 700
	UsageBudget   = 1500 // related with a symbol
	OutlineBudget = 900
	maxBudget     = 5800 // VS Code writes answers above 20,480 bytes to a file and shows a preview only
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
	return ix.find(keywords, tokens), nil
}

func (ix *Index) find(keywords []string, tokens int) string {
	q := text.Query(keywords)
	if len(q) == 0 && len(keywords) > 0 {
		return "These words are too common to search for. Add names you expect in the code, such as a function, class, file or setting."
	}
	if len(q) == 0 {
		return `The argument "keywords" is missing; call this tool again with 3 to 10 of them, such as {"keywords": ["checkout", "discount", "trial"]}`
	}
	if len(ix.G.Files)+len(ix.docFiles) == 0 {
		return text.Mask(ix.Root) + " holds no file in a language that is searched here. Use grep." + ix.gapNote(true)
	}
	hits := ix.Search(keywords)
	docs := ranked(ix.docs.score(q))
	if len(hits) == 0 && len(docs) == 0 {
		return "Nothing found for these keywords. Try synonyms in the language of the code, or use grep." + ix.gapNote(true)
	}
	foot := "This is a starting list and may be incomplete. Open the listed ranges first; grep only for what is missing."
	const footCode = "The numbered lines above are the exact current text of the files, so do not open them again. If they answer the question, answer now. Otherwise open only the missing ranges from the list."
	gap := ix.gapNote(true)
	total := budget(tokens, FindBudget) - text.Tokens(footCode) - text.Tokens(gap) - 40
	p := &page{left: min(total, listBudget)}
	total -= p.left
	n := 0
	var bestDoc *x.File
	for _, d := range ix.preferLinked(docs, hits) {
		f := ix.docFiles[d.I]
		if n == 2 || d.Score < .6 {
			break
		}
		if common.MatchString(f.Path) || !strings.Contains(f.Path, "/") && ix.share(d.I, q) < rootShare {
			continue
		}
		p.line("doc: " + f.Path + note(f.Role, 60))
		if n++; n == 1 {
			bestDoc = f
		}
	}
	var tests, rest []string
	var list []Hit
	parts := map[int][]part{}
	key := map[int][]string{} // the matching symbols of the best files
	asked := map[string]bool{}
	for _, w := range strings.Fields(strings.Join(keywords, " ")) {
		if w = last(strings.Trim(w, "()$`'\",;")); len(text.Split(w)) > 1 {
			asked[w] = true
		}
	}
	for _, h := range hits {
		f := ix.G.Files[h.I]
		if f.Test {
			if len(tests) < 3 && h.Score >= .1 {
				tests = append(tests, f.Path)
			}
			continue
		}
		if len(list) >= 6 && h.Score < .25 || len(list) >= 20 {
			if len(rest) < 20 && !strings.Contains(f.Path, "migrations/") {
				rest = append(rest, f.Path)
			}
			continue
		}
		parts[h.I] = ix.ranges(f, q, asked, 5)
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
		if !p.line(s) && (main > 0 || !p.line(f.Path)) { // the best file is always named
			break
		}
	}
	for len(rest) > 0 && !p.line("weaker matches: "+fold(rest)) {
		rest = rest[:len(rest)/2]
	}
	if len(tests) > 0 {
		p.line("tests: " + strings.Join(tests, ", "))
	}
	if p.left += total; total > 0 {
		rank := map[string]int{}
		for k, h := range list {
			rank[ix.G.Files[h.I].Path] = k
		}
		shown := map[int][]part{}
		done, listed := ix.mentions(p, keywords, q, rank, shown)
		if ix.excerpts(p, bestDoc, list, parts, q, shown, listed) {
			foot = footCode
		}
		if len(done) > 0 {
			foot = "The search for " + strings.Join(done, " and ") + " above is finished: a grep over the indexed code gives the same lines, apart from imports. " + foot
		}
	}
	return p.b.String() + foot + gap
}

// Gap names what is not in the index although it is code or, with docs, a
// document. Without this an answer would look complete when it is not.
func (ix *Index) Gap(docs bool) string {
	var out []string
	add := func(n int, what string) {
		if n > 0 {
			out = append(out, fmt.Sprintf("%d %s", n, what))
		}
	}
	add(ix.Truncated, "code files (tests first, then the deepest folders)")
	if docs {
		add(ix.TruncatedDocs, "documents in the deepest folders")
	}
	var large []string
	for _, p := range ix.list.Large {
		if docs || x.Lang(p) != "doc" {
			large = append(large, p)
		}
	}
	if n := len(large); n > 3 {
		add(n, fmt.Sprintf("files above %d kB, such as %s", scan.MaxSize/1000, large[0]))
	} else if n > 0 {
		out = append(out, fmt.Sprintf("%s (above %d kB)", strings.Join(large, ", "), scan.MaxSize/1000))
	}
	if c := ix.list.Closed; len(c) > 3 {
		add(len(c), "git repositories inside of this folder, such as "+c[0])
	} else if len(c) > 0 {
		out = append(out, "the git repository "+strings.Join(c, ", "))
	}
	if ix.list.Partial {
		out = append(out, "a part of this folder, which has too many files")
	}
	return strings.Join(out, "; ")
}

func (ix *Index) gapNote(docs bool) string {
	if s := ix.Gap(docs); s != "" {
		return " Not indexed: " + text.Mask(s) + "."
	}
	return ""
}

// fold writes paths of one folder and type as app/Models/{Order,User}.php.
func fold(paths []string) string {
	names := map[string][]string{}
	var keys []string
	for _, p := range paths {
		dir, name := path.Split(p)
		base := baseName(name)
		k := dir + "\x00" + name[len(base):]
		if names[k] == nil {
			keys = append(keys, k)
		}
		names[k] = append(names[k], base)
	}
	for i, k := range keys {
		dir, ext, _ := strings.Cut(k, "\x00")
		if n := names[k]; len(n) > 1 {
			keys[i] = dir + "{" + strings.Join(n, ",") + "}" + ext
		} else {
			keys[i] = dir + n[0] + ext
		}
	}
	return strings.Join(keys, " ")
}

// part is a range of lines that fits the search words.
type part struct {
	label    string // as shown in the list
	name     string // symbol name, empty for a plain range
	in       string // " (inside 10-300)" when the range is a part of the symbol
	from, to int    // first and last line, counted from 1
	v        float64
}

// common matches the documents in the root that say little about the code, or
// that the agent has read already. ARCHITECTURE.md and WEBHOOKS.md are not among them.
var common = regexp.MustCompile(`(?i)^(?:readme|agents?|claude|gemini|changelog|changes|history|news|releases?(?:[_-]notes)?|licen[sc]e|notice|authors|contributors|maintainers|contributing|code[_-]of[_-]conduct|security|support)(?:[._-][a-z]{2}(?:[_-][a-z]{2,4})?)?\.mdx?$`) // also README.zh-CN.md

// rootShare is the part of the question that a document in the root must hold. A
// guide there is often the only document, and would be quoted for every question.
const rootShare = .5

// share says how much of the question a document holds, weighted by how rare the
// words are in the code.
func (ix *Index) share(doc int, q []string) float64 {
	has, all := 0., 1e-9
	for _, w := range q {
		v := ix.full.idf(w)
		if all += v; ix.docs.has(w, doc) {
			has += v
		}
	}
	return has / all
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
	done := ownNames(ix.G.Files[i]) // what it defines itself is not used from elsewhere
	for _, h := range list {
		if _, linked := ix.G.W[i][h.I]; !linked || h.I == i || len(out) == 2 {
			continue
		}
		for _, n := range key[h.I] {
			if done[last(n)] {
				continue
			}
			if l := ix.lineList(ix.G.Files[i], 2, n); l != "" {
				done[last(n)] = true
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
	r := []rune(text.Mask(s)) // before the cut, which could hide the end of a pattern
	if len(r) > n {
		k := n
		for k > n/2 && r[k] != ' ' {
			k--
		}
		return "  - " + string(r[:k]) + "..."
	}
	return "  - " + string(r)
}

// ranges picks the parts of a file that fit the search words best.
func (ix *Index) ranges(f *x.File, q []string, asked map[string]bool, limit int) []part {
	lines := ix.lines(f.Path)
	if lines == nil {
		return nil
	}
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
		seen := make([]float64, len(q)) // a slice, as sums in map order differ in the last digit
		text.EachWord(y.Name, func(w string) {
			if k, ok := pos[w]; ok {
				seen[k] = 1.5
			}
		})
		size := y.End - y.Start + 1
		if skipped(f, y) {
			continue
		}
		for i := y.Start - 1; i < y.End && i < len(lines); i++ {
			for _, k := range hit[i] {
				if seen[k] < 1 {
					seen[k] += .5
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
			in, from, to := "", y.Start, y.End
			if size > wide {
				if a, b := densest(hit, idf, y.Start-1, min(y.End, len(lines))); b-a < size/2 {
					in, from, to = inPart(y.Start, y.End), a+1, b+1
				}
			}
			parts = append(parts, part{y.Name + " " + span(from, to) + in, y.Name, in, from, to, v})
		}
	}
	best := 0.
	for _, r := range parts {
		best = max(best, r.v)
	}
	for i, r := range parts {
		if asked[last(r.name)] {
			parts[i].v = 1.01 * best // the question names this part, so it comes first
		}
	}
	if len(f.Syms) > 0 {
		parts = append(parts, open(f, lines, hit, idf)...)
	}
	if len(parts) == 0 { // views, routes and config: the densest groups of matching lines
		const gap = 10
		for i := 0; i < len(lines); i++ {
			if len(hit[i]) == 0 {
				continue
			}
			j, last := i, i
			seen := make([]bool, len(q))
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
			for k, ok := range seen {
				if ok {
					v += idf[k]
				}
			}
			from, to := i+1, last+1
			if last-i > 40 { // a long run of weak matches: its best stretch
				a, b := densest(hit, idf, i, last+1)
				from, to = a+1, b+1
			}
			parts = append(parts, part{"lines " + span(from, to), "", "", from, to, v})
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

// skipped reports whether a symbol is too wide or too thin to be worth opening.
func skipped(f *x.File, y x.Symbol) bool {
	return y.Kind == "class" && y.End-y.Start >= 60 && len(f.Syms) > 1 || y.Kind == "type" && strings.HasSuffix(y.Name, "Props")
}

// importLines marks the lines that only bring names into a file.
func importLines(lines []string) []bool {
	in := make([]bool, len(lines)+1)
	end := ""
	for i, l := range lines {
		if end != "" {
			in[i] = true
			if strings.Contains(l, end) {
				end = ""
			}
			continue
		}
		if in[i] = imports(l); in[i] {
			for _, b := range [...]string{"()", "{}"} {
				if strings.Contains(l, b[:1]) && !strings.Contains(l, b[1:]) {
					end = b[1:]
				}
			}
		}
	}
	return in
}

// open scores the lines that belong to no function: fields of a class, constants
// and statements at the top level.
func open(f *x.File, lines []string, hit [][]int, idf []float64) []part {
	in := importLines(lines)
	for _, y := range f.Syms {
		if skipped(f, y) {
			continue
		}
		for i := y.Start - 1; i < y.End && i < len(lines); i++ {
			in[i] = true
		}
	}
	var out []part
	for i := 0; i < len(lines); i++ {
		if in[i] || len(hit[i]) == 0 {
			continue
		}
		seen := make([]float64, len(idf))
		last := i
		for j := i; j < len(lines) && !in[j] && j-last <= 20 && j-i < 40; j++ {
			for _, k := range hit[j] {
				if seen[k] < 1 {
					seen[k] += .5
				}
				last = j
			}
		}
		v := 0.
		for k, n := range seen {
			v += n * idf[k]
		}
		from, to := max(1, i-1), min(len(lines), last+3) // a line around it
		for from < i+1 && (in[from-1] || strings.TrimSpace(lines[from-1]) == "") {
			from++
		}
		for to > last+1 && (in[to-1] || strings.TrimSpace(lines[to-1]) == "") {
			to--
		}
		label := "lines " + span(from, to)
		if from == to {
			label = "line " + span(from, to)
		}
		out = append(out, part{label, "", "", from, to, v})
		i = last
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

func inPart(a, b int) string { return " (inside " + span(a, b) + ")" }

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
		for k, h := range f.Headings {
			if !p.line(fmt.Sprintf("  %d %s", h.Line, h.Text)) {
				p.left += 20
				p.line(fmt.Sprintf("  (%d more, raise budget)", len(f.Headings)-k))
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
	for i := 0; i < len(f.Syms); {
		y, n := f.Syms[i], 1
		for ; i+n < len(f.Syms) && f.Syms[i+n].Name == y.Name && f.Syms[i+n].Start > y.End; n++ { // overloads
			y.End = f.Syms[i+n].End
		}
		s := "  " + span(y.Start, y.End) + " " + y.Name
		if n > 1 {
			s += fmt.Sprintf(" (%d times)", n)
		}
		if left > 0 || !p.line(s) {
			left += n
		}
		i += n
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

// last returns the last part of a name such as Shop::Order or $this->total.
func last(n string) string { return n[strings.LastIndexAny(n, ".:>\\")+1:] }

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
		return "", fmt.Errorf("%s is a document; related works on code files, outline lists its sections", f.Path)
	}
	symbol = strings.TrimSpace(symbol)
	if !slices.ContainsFunc(f.Syms, func(y x.Symbol) bool { return y.Name == symbol }) { // outline shows names such as Shop.Order and $Types
		if symbol = strings.Trim(symbol, "()$ "); symbol != "" {
			symbol = last(symbol)
		}
	}
	if symbol != "" {
		return ix.usage(&page{left: budget(tokens, UsageBudget) - 25}, f, a, symbol)
	}
	p := &page{left: budget(tokens, RelatedBudget) - 25}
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
		case l.Rel == graph.Twin || l.Rel == graph.Mirror:
			g = 0
		case ix.G.Files[l.To].Test:
			g = 1
		case !l.Out:
			g = 0
		}
		if o, ok := place[l.To]; !ok || g < o {
			place[l.To] = g
		}
		if l.Rel != graph.Import && l.Rel != graph.SameNS && l.Rel != graph.Changes && l.Rel != graph.Tests {
			r := graph.Names[l.Rel]
			if l.Note != "" && (l.Rel == graph.Route || l.Rel == graph.Calls || l.Rel == graph.Twin || l.Rel == graph.Mirror) {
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
				s += ix.lineList(ix.G.Files[t], 3, ix.namesUsed(f, ix.G.Files[t])...)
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
		p.line("no links found; use grep for " + baseName(f.Path))
	}
	return p.b.String() + "Links come from imports, routes, views and history; dynamic calls can be missing." + ix.gapNote(false), nil
}

// usage lists every line that names a symbol, with its text, files linked to the
// symbol's own file first.
func (ix *Index) usage(p *page, f *x.File, a int, symbol string) (string, error) {
	at := ""
	for _, y := range f.Syms {
		if y.Name == symbol || at == "" && last(y.Name) == symbol {
			at = "  " + span(y.Start, y.End)
		}
		if y.Name == symbol {
			break
		}
	}
	if at == "" {
		var in []string
		for _, g := range ix.G.Files {
			if slices.ContainsFunc(g.Syms, func(y x.Symbol) bool { return last(y.Name) == symbol }) {
				in = append(in, g.Path)
			}
		}
		symbol = text.Mask(cutLine(symbol))
		if len(in) > 0 {
			return "", fmt.Errorf("%s does not define %q; call related with a file that does (%d): %s", f.Path, symbol, len(in), strings.Join(in[:min(6, len(in))], ", "))
		}
		return "", fmt.Errorf("%s has no symbol %q, and no other file defines it; call outline to see the symbols, or use grep", f.Path, symbol)
	}
	p.line(f.Path + "  " + symbol + at)
	if strings.Trim(symbol, "[]+-*/%<>=!~^&|@") == "" { // def [](key)
		return p.b.String() + "an operator; its uses cannot be found by name", nil
	}
	rank := map[string]int{f.Path: 0}
	for b := range ix.G.W[a] {
		rank[ix.G.Files[b].Path] = 1
	}
	var files []*x.File
	for _, i := range ix.holding(symbol) {
		files = append(files, ix.G.Files[i])
	}
	outside := ix.outside(symbol, false)
	code, tests := split(ix.lookup(files, func(_ *x.File, l []string) []int { return wholeWord(l, symbol, false) }), rank)
	apart := 0
	for _, g := range code {
		if _, ok := rank[g.file.Path]; !ok {
			apart++
		}
	}
	p.put(fmt.Sprintf("%d lines in %d code files and %d in tests name it, its definition included:", count(code), len(code), count(tests)))
	if len(code) == 0 {
		code, tests = tests, nil // the only lines there are
	}
	const same, more = "; a grep over them gives the same lines, apart from imports.", ". The list above is cut; a grep gives the rest."
	head := fmt.Sprintf("searched: all %d indexed code files, whole word", len(ix.G.Files))
	foot := outside()
	if apart > 0 && apart < len(code) {
		foot += fmt.Sprintf(" Files without a link to %s come last (%d); the name may mean something else there.", baseName(f.Path), apart)
	}
	docs := ""
	if len(text.Split(symbol)) > 1 { // documents use a plain word in its ordinary sense
		if docs = ix.inDocs(symbol, false); docs != "" {
			docs = text.Mask("documents: "+docs) + "\n"
		}
	}
	p.left -= text.Tokens(docs + head + same + foot)
	if p.print(code, tests) {
		return p.b.String() + docs + head + same + foot, nil
	}
	return p.b.String() + docs + head + more + foot, nil
}

// ownNames returns the names that a file defines.
func ownNames(f *x.File) map[string]bool {
	out := map[string]bool{}
	for _, y := range f.Syms {
		out[last(y.Name)] = true
	}
	return out
}

// offers returns the names by which other files use a file: its types or what
// stands at its top level, then the longer names of its members. A template has
// only the name of its file.
func offers(f *x.File) (out [2][]string) {
	add := func(k int, n string) {
		if n = last(n); !slices.Contains(out[k], n) && len(out[k]) < 200 {
			out[k] = append(out[k], n)
		}
	}
	for _, n := range append(slices.Clone(f.Classes), f.Types...) {
		add(0, n)
	}
	types, end := len(out[0]) > 0, 0
	if len(f.Syms) == 0 {
		b := baseName(f.Path)
		if b == "mod" || b == "index" || b == "__init__" { // named like its folder
			b = path.Base(path.Dir(f.Path))
		}
		add(0, b)
	}
	for _, y := range f.Syms {
		if !types && y.Start > end && y.In == "" {
			add(0, y.Name)
		} else if len(text.Split(y.Name)) > 1 {
			add(1, y.Name)
		}
		if y.Kind != "const" {
			end = max(end, y.End)
		}
	}
	return out
}

// namesUsed returns the names by which file t uses file f: those in its imports
// and references, or else all that stand in it. What t defines itself is another
// thing with the same name.
func (ix *Index) namesUsed(f, t *x.File) []string {
	own, ref := ownNames(t), map[string]bool{}
	top := offers(f)
	if t.Lang == "js" { // its references are paths; the names stand in front of them
		lines := ix.lines(t.Path)
		in := importLines(lines)
		for i, l := range lines {
			if in[i] || strings.Contains(l, "require(") { // const View = require('./view')
				for _, w := range identifiers(l[:strings.IndexAny(l+"'", `'"`)]) {
					ref[w], own[w] = true, false
				}
			}
		}
		if b := baseName(f.Path); ref[b] { // a component has the name of its file
			top[0] = append(top[0], b)
		}
	} else {
		for _, r := range t.Refs {
			ref[r.Name[strings.LastIndexAny(r.Name, `\/.#:`)+1:]] = true
		}
	}
	for _, names := range top {
		var all, named []string
		for _, n := range names {
			if own[n] || slices.ContainsFunc(text.Split(n), func(w string) bool { return len(w) <= x.MaxWord && t.Words[w] == 0 }) {
				continue
			}
			if all = append(all, n); ref[n] {
				named = append(named, n)
			}
		}
		if len(named) > 0 {
			return named
		}
		if len(all) > 0 {
			return all
		}
	}
	return nil
}

func identifiers(l string) []string {
	return strings.FieldsFunc(l, func(r rune) bool { return !wordChar(r) })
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

// uses reports whether a line has w as a whole name. A PHP variable $w is
// another name.
func uses(line, w string) bool {
	for at := 0; w != ""; at++ {
		k := strings.Index(line[at:], w)
		if k < 0 {
			break
		}
		at += k
		if whole(line, at, at+len(w)) && (at == 0 || line[at-1] != '$') {
			return true
		}
	}
	return false
}

// lineList returns ":12, :40" for the lines of a file that use one of the words.
func (ix *Index) lineList(f *x.File, limit int, words ...string) string {
	at, n := ix.useLines(f, limit, words...)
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
// many there are. Imports and comments are not where it is used.
func (ix *Index) useLines(f *x.File, limit int, words ...string) ([]int, int) {
	if len(words) == 0 {
		return nil, 0
	}
	var out []int
	n := 0
	lines := ix.lines(f.Path)
	var in []bool
	for i, l := range lines {
		if slices.ContainsFunc(words, func(w string) bool { return uses(l, w) }) {
			if in == nil {
				in = importLines(lines)
			}
			t := strings.TrimSpace(l)
			if in[i] || imports(t) || strings.HasPrefix(strings.TrimLeft(t, "# "), "include ") || bareName(t, words) || comment(f.Lang, t) && !strings.HasPrefix(t, "#[") {
				continue
			}
			if n++; n <= limit {
				out = append(out, i+1)
			}
		}
	}
	return out, n
}
