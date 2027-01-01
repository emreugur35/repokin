package index

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	x "repokin/internal/extract"
	"repokin/internal/text"
)

// Limits of the excerpts.
const (
	codeTokens  = 1500 // all quoted code: many short parts hold the answer more often than a few long ones
	blockTokens = 650  // one part
	askedTokens = 1100 // a function that the question names: agents open the rest of it anyway
	maxLines    = 45   // code lines of one part
	askedLines  = 100  // the same for a function that the question names
	minWeight   = .05  // parts that are so much weaker than the best one are left out
	wholeTokens = 2200 // a document up to this size is shown in full
	shortTokens = 1300 // the same behind a list of lines
	openTokens  = 900  // the opening of a longer document
	docTokens   = 450  // each further section
	lineChars   = 300  // longer code lines are generated or data
)

// excerpts adds the text of the best matches: the document about the topic first,
// then the parts of code that fit best. It reports whether anything was added.
// Parts in shown are left out; behind a list of lines the document is kept short.
func (ix *Index) excerpts(p *page, doc *x.File, list []Hit, t *topic, shown map[int][]part, listed bool) bool {
	any := false
	if doc != nil {
		if lines := ix.source(doc.Path); lines != nil {
			whole := wholeTokens
			if listed {
				whole = shortTokens
			}
			any = ix.document(p, doc, lines, t.words, whole)
		}
	}
	c := &page{left: min(p.left, codeTokens)}
	before := c.left
	any = c.code(list, t, shown) || any
	p.left -= before - c.left
	p.b.WriteString(c.b.String())
	return any
}

// code quotes the parts of all listed files that fit best, as many as there is
// space for. They are printed file by file in the order of their lines.
func (p *page) code(list []Hit, t *topic, shown map[int][]part) bool {
	type pick struct {
		part
		file  int
		w     float64
		quote string
	}
	var picks, out []pick
	for _, h := range list {
		for _, r := range t.files[h.I].parts {
			if r.name != "" || r.to > r.from { // one line alone says little
				picks = append(picks, pick{part: r, file: h.I, w: h.Score * r.v})
			}
		}
	}
	sort.SliceStable(picks, func(i, j int) bool { return picks[i].w > picks[j].w })
	place := map[int]int{}
	for _, c := range picks {
		if p.left < 100 || c.w < minWeight*picks[0].w {
			break
		}
		s := t.files[c.file]
		if overlaps(shown[c.file], c.part) || keyFile(s.lines) {
			continue
		}
		limit, name := blockTokens, c.name
		if c.asked {
			limit = askedTokens
		}
		if c.in != "" {
			name += " (inside " + c.in + ")"
		}
		b := &page{left: p.left}
		if c.to = b.excerpt(s.f, name, s.lines, c.from, c.to, limit); c.to == 0 { // the rest was cut
			continue
		}
		if c.name != "" {
			b.helpers(s.f, s.lines, c.part, t.words)
		}
		p.left, c.quote = b.left, b.b.String()
		shown[c.file] = append(shown[c.file], c.part)
		if _, ok := place[c.file]; !ok {
			place[c.file] = len(place)
		}
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if a, b := place[out[i].file], place[out[j].file]; a != b {
			return a < b
		}
		return out[i].from < out[j].from
	})
	for _, c := range out {
		p.b.WriteString(c.quote)
	}
	return len(out) > 0
}

// helpers names what the quoted lines use from the rest of their file: constants
// with their value, functions with their lines.
func (p *page) helpers(f *x.File, lines []string, c part, q []string) {
	used := map[string]bool{}
	for i := c.from; i <= min(c.to, len(lines)); i++ {
		if comment(f.Lang, lines[i-1]) {
			continue
		}
		for _, w := range strings.FieldsFunc(lines[i-1], func(r rune) bool { return r > 0x7f || !wordChar(r) }) {
			used[w] = true
		}
	}
	var all []x.Symbol
	for _, y := range f.Syms {
		if used[y.Name] && y.Name != c.name && y.Start <= len(lines) && y.Kind != "class" && (y.Start > c.to || y.End < c.from) && len(text.Split(y.Name)) > 1 {
			all = append(all, y)
		}
	}
	place := func(y x.Symbol) int { // the value of a constant costs one line and saves a search
		if y.Kind == "const" && y.Start == y.End {
			return 100
		}
		return matches(y.Name, q)
	}
	sort.SliceStable(all, func(i, j int) bool { return place(all[i]) > place(all[j]) })
	var at, what []string
	for _, y := range all {
		s := text.Mask(y.Name)
		if y.Start == y.End && y.Kind == "const" {
			s = cutLine(maskFor(f.Lang, lines, y.Start-1))
		} else if k := slices.Index(what, s); k >= 0 { // overloads
			if strings.Count(at[k], ",") < 3 {
				at[k] += "," + span(y.Start, y.End)
			}
			continue
		}
		if len(what) == 8 {
			break
		}
		at, what = append(at, span(y.Start, y.End)), append(what, s)
	}
	for k := range what {
		what[k] = at[k] + " " + what[k]
	}
	if len(what) > 0 {
		p.put("used above, same file: " + strings.Join(what, " | "))
	}
}

// matches counts the search words in a name.
func matches(name string, q []string) int {
	n := 0
	for _, w := range text.Split(name) {
		if slices.Contains(q, w) {
			n++
		}
	}
	return n
}

// document shows a short document in full. Of a longer one it shows the opening,
// the sections that fit best and where the others start.
func (ix *Index) document(p *page, f *x.File, lines []string, q []string, whole int) bool {
	if text.Tokens(strings.Join(lines, "\n"))+2*len(lines) <= whole {
		return p.excerpt(f, "", lines, 1, len(lines), whole+200) > 0
	}
	all := sections(lines)
	ix.rate(all, lines, q)
	size := func(s part, limit int) int {
		return min(limit, text.Tokens(strings.Join(lines[s.from-1:s.to], "\n"))+2*(s.to-s.from)+20)
	}
	order := make([]int, len(all)-1)
	for k := range order {
		order[k] = k + 1
	}
	sort.SliceStable(order, func(i, j int) bool { return all[order[i]].v > all[order[j]].v })
	left := whole - size(all[0], openTokens)
	show := map[int]bool{0: true}
	for _, k := range order {
		if all[k].v < all[order[0]].v*.35 {
			break
		}
		if n := size(all[k], docTokens); n <= left {
			left -= n
			show[k] = true
		}
	}
	any := false
	var rest []string
	for k, s := range all {
		switch {
		case k == 0:
			any = p.excerpt(f, "", lines, s.from, s.to, openTokens) > 0
		case show[k] && size(s, 1<<20) > docTokens:
			at, name := ix.start(lines, s, q), s.name
			if at > s.from {
				name += inPart(s.from, s.to)
			}
			any = p.excerpt(f, name, lines, at, s.to, docTokens) > 0 || any
		case show[k]:
			any = p.excerpt(f, "", lines, s.from, s.to, docTokens) > 0 || any
		case len(rest) < 15:
			rest = append(rest, span(s.from, s.to)+" "+s.name)
		}
	}
	if len(rest) > 0 {
		p.line("other sections: " + strings.Join(rest, "; "))
	}
	return any
}

// start returns the line of a long section from which docTokens cover the search
// words best. A long table is of no use when it is cut before the row in question.
func (ix *Index) start(lines []string, s part, q []string) int {
	want := map[string]float64{}
	for _, w := range q {
		want[w] = ix.docs.idf(w)
	}
	best, at := 0., s.from
	for a := s.from; a <= s.to; a++ {
		v, left := 0., docTokens
		seen := map[string]bool{}
		for i := a; i <= s.to; i++ {
			if left -= text.Tokens(lines[i-1]) + 2; left < 0 {
				break
			}
			text.EachWord(lines[i-1], func(w string) {
				if x, ok := want[w]; ok {
					if v += .1 * x; !seen[w] {
						seen[w] = true
						v += x
					}
				}
			})
		}
		if v > best*1.001 {
			best, at = v, a
		}
	}
	return at
}

func overlaps(shown []part, r part) bool {
	for _, s := range shown {
		if r.from <= s.to && s.from <= r.to {
			return true
		}
	}
	return false
}

// source returns the lines of a file, or nil when it must not be quoted.
func (ix *Index) source(path string) []string {
	l := ix.lines(path)
	if keyFile(l) {
		return nil
	}
	return l
}

func keyFile(lines []string) bool {
	return slices.ContainsFunc(lines, func(s string) bool { return strings.Contains(s, "PRIVATE KEY-----") })
}

// excerpt adds numbered lines of one file, as many as fit the limit and the page.
// It returns the last one, or 0 when nothing was added.
func (p *page) excerpt(f *x.File, name string, lines []string, from, to, limit int) int {
	head := "\n== " + text.Mask(f.Path) + " "
	high := maxLines
	if limit == askedTokens {
		high = askedLines
	}
	if to-from < high+high/3 && text.Tokens(strings.Join(lines[from-1:to], "\n"))+3*(to-from) < limit+limit/3 {
		high, limit = high+high/3, limit+limit/3 // almost all of it fits, and a cut invites to open the rest
	}
	left := min(limit, p.left) - text.Tokens(head+name) - 12
	var b strings.Builder
	last := from - 1
	for i := from; i <= to && (f.Lang == "doc" || i < from+high); i++ {
		l := strings.TrimRight(maskFor(f.Lang, lines, i-1), " \t") // before the cut, as a pattern may need the end of a value
		if f.Lang != "doc" && len(l) > lineChars {
			l = strings.ToValidUTF8(l[:lineChars], "") + " [cut]"
		}
		l = fmt.Sprintf("%d %s\n", i, l)
		n := text.Tokens(l) + 1
		if n > left {
			break
		}
		left -= n
		b.WriteString(l)
		last = i
	}
	if last-from < min(3, to-from) {
		return 0 // too little to be of use
	}
	head += span(from, last)
	if last < to {
		head += fmt.Sprintf(" (continues to %d)", to)
	}
	if name != "" {
		head += " " + text.Mask(name)
	}
	if !p.put(head + "\n" + strings.TrimSuffix(b.String(), "\n")) {
		return 0
	}
	return last
}

// maskFor hides credentials in line i without hiding ordinary expressions in program
// code. Shell scripts and documents write values without quotes, so more is hidden there.
func maskFor(lang string, lines []string, i int) string {
	mask, most, line := text.MaskCode, 12*lineChars, lines[i]
	if lang == "doc" || lang == "shell" {
		mask, most = text.Mask, 6*wholeTokens
	}
	if len(line) > most { // nobody sees the rest, and a bundle of 400 kB in one line takes a second
		line = strings.ToValidUTF8(line[:most], "")
	}
	if i > 0 && strings.ContainsAny(line, "0123456789\"'`") { // a value can stand below its name
		if name := strings.TrimRight(lines[i-1], " \t"); name != "" && len(name) < most && strings.ContainsAny(name[len(name)-1:], ":=(>") {
			s := mask(name + "\n" + line)
			return s[strings.LastIndexByte(s, '\n')+1:]
		}
	}
	return mask(line)
}

// sections splits a document at its headings. There is always at least one.
func sections(lines []string) []part {
	var out []part
	fence := false
	start, name := 0, ""
	add := func(end int) {
		for start < end && strings.TrimSpace(lines[start]) == "" {
			start++
		}
		for end > start && strings.TrimSpace(lines[end-1]) == "" {
			end--
		}
		if end > start {
			out = append(out, part{from: start + 1, to: end, name: name})
		}
	}
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fence = !fence
		}
		if fence || !strings.HasPrefix(l, "#") {
			continue
		}
		if i > start+1 || i == 1 {
			add(i)
			start = i
		}
		name = text.Mask(strings.TrimSpace(strings.TrimLeft(l, "#")))
	}
	add(len(lines))
	if len(out) == 0 {
		out = []part{{from: 1, to: len(lines)}}
	}
	return out
}

// rate scores sections by the search words in them. A section that explains the
// mechanism gets a bonus, because that is what a reader opens next.
func (ix *Index) rate(all []part, lines []string, q []string) {
	pos := map[string]bool{}
	sum := 0.
	for _, w := range q {
		pos[w] = true
		sum += ix.docs.idf(w)
	}
	for k := range all {
		s := &all[k]
		seen := map[string]float64{}
		for i := s.from - 1; i < s.to; i++ {
			text.EachWord(lines[i], func(w string) {
				if !pos[w] {
					return
				}
				if i == s.from-1 {
					seen[w] = 2
				} else if seen[w] < 1 {
					seen[w] += .5
				}
			})
		}
		for _, w := range q { // not over the map: the order of a sum changes its last digit
			s.v += seen[w] * ix.docs.idf(w)
		}
		links := 0
		for _, l := range lines[s.from-1 : s.to] {
			if strings.Contains(l, "](#") {
				links++
			}
		}
		switch n := strings.ToLower(s.name); {
		case links > 3 && links*2 > s.to-s.from: // a table of contents names everything and says nothing
			s.v = 0
		case strings.Contains(n, "how it works") || strings.Contains(n, "overview"):
			s.v += .5 * sum
		case strings.HasPrefix(n, "test"): // the answer lists the tests anyway
			s.v *= .3
		}
	}
}
