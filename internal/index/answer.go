package index

import (
	"fmt"
	"path"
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
	ui, shows, asked := ix.uiTexts(keywords), map[string]bool{}, map[string]bool{}
	for _, t := range ui {
		for _, f := range t.used {
			shows[f.file.Path] = true
			for _, m := range f.lines {
				if n := last(m.in); len(text.Split(n)) > 1 {
					asked[n] = true
				}
			}
		}
	}
	hits := ix.search(keywords, shows)
	docs := best(ix.docs.score(q))
	confs := ix.searchConf(keywords, q)
	if len(hits) == 0 && len(docs) == 0 && len(confs) == 0 {
		return "Nothing found for these keywords. Try synonyms in the language of the code, or use grep." + ix.gapNote(true)
	}
	foot := "This is a starting list and may be incomplete. Open the listed ranges first; grep only for what is missing."
	const footCode = "The numbered lines above are the exact current text of the files, so do not open them again. If they answer the question, answer now. Otherwise open only the missing ranges from the list, all of them in one step."
	gap := ix.gapNote(true)
	total := budget(tokens, FindBudget) - text.Tokens(footCode) - text.Tokens(gap) - 40
	p := &page{left: min(total, listBudget)}
	total -= p.left
	bestDoc := ix.documents(p, docs, hits, q)
	var tests, rest []string
	var list, weak []Hit
	key := map[int][]string{} // the matching symbols of the best files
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
				if len(rest) < 8 {
					weak = append(weak, h)
				}
				rest = append(rest, f.Path)
			}
			continue
		}
		list = append(list, h)
	}
	t := ix.look(list, weak, q, asked)
	for k, h := range weak {
		if l := t.files[h.I].parts; len(l) > 0 {
			rest[k] += ":" + l[0].at
		}
	}
	for _, h := range list[:min(6, len(list))] {
		for _, r := range t.files[h.I].listed(0) {
			if len(text.Split(r.name)) >= 2 {
				key[h.I] = append(key[h.I], r.name)
			}
		}
	}
	for _, h := range confs {
		p.line(ix.confLine(h))
	}
	for main, h := range list {
		f := ix.G.Files[h.I]
		s := f.Path
		if l := labels(t.files[h.I].listed(main)); l != "" {
			s += "  " + l
		}
		if main < 10 {
			s += ix.calls(h.I, list, key)
		}
		if main < 8 && matches(f.Role, q) > 0 {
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
		p.line("tests: " + fold(tests))
	}
	if p.left += total; total > 0 {
		rank := map[string]int{}
		for k, h := range list {
			rank[ix.G.Files[h.I].Path] = k
		}
		shown := map[int][]part{}
		told := p.uiBlock(ui, rank)
		done, listed := ix.mentions(p, keywords, q, rank, shown)
		whole := wholeTokens
		if listed || told {
			whole = shortTokens
		}
		if ix.quoteConf(p, confs, t.best) {
			whole, foot = confDoc, footCode
		}
		if ix.excerpts(p, bestDoc, list, t, shown, whole) {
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
		add(ix.TruncatedConf, "config files in the deepest folders")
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

// preferLinked moves documents up that name the best code files or lie next to
// them, since several documents often share the words of a topic.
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
		dir := path.Dir(ix.docFiles[d.I].Path) + "/"
		if slices.ContainsFunc(hits[:min(3, len(hits))], func(h Hit) bool { return strings.HasPrefix(ix.G.Files[h.I].Path, dir) }) {
			docs[k].Score += .4
		}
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

// header reports whether a line at the top of a file only names its package or others.
func header(l string) bool {
	if strings.ContainsAny(l, "(=") {
		return false // using var scope = app.Services.CreateScope();
	}
	w, _, _ := strings.Cut(l, " ")
	switch w {
	case "using", "global", "namespace":
		return strings.HasSuffix(strings.TrimSpace(l), ";") || w == "namespace"
	case "package", "#include":
		return true
	}
	return strings.HasPrefix(l, "export * from ")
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
	if f.Lang == "conf" {
		ix.outlineConf(p, f)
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
		if f.Lang == "conf" {
			return "", fmt.Errorf("%s is a config file; related works on code files, outline lists its parts", f.Path)
		}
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
	const same, more = "; a grep over them gives the same lines, apart from imports.", ". The list above is cut and leaves out imports; a grep gives the rest."
	head := fmt.Sprintf("searched: all %d indexed code files, whole word", len(ix.G.Files))
	foot := outside()
	if apart > 0 && apart < len(code) {
		foot += fmt.Sprintf(" Files without a link to %s come last (%d); the name may mean something else there.", baseName(f.Path), apart)
	}
	docs := ""
	if len(text.Split(symbol)) > 1 { // documents and settings use a plain word in its ordinary sense
		if docs = ix.places(symbol, ix.docFiles, false); docs != "" {
			docs = text.Mask("documents: "+docs) + "\n"
		}
		if s := ix.places(symbol, ix.confFiles, false); s != "" {
			docs += text.Mask("config files: "+s) + "\n"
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
