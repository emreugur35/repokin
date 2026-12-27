package index

import (
	"fmt"
	"sort"
	"strings"

	x "repokin/internal/extract"
	"repokin/internal/scan"
	"repokin/internal/text"
)

// Limits of the excerpts.
const (
	maxLines    = 45   // code lines of one part
	blockTokens = 650  // a single function must not use up the answer
	wholeTokens = 2200 // a document up to this size is shown in full
	openTokens  = 900  // the opening of a longer document
	docTokens   = 450  // each further section
	lineChars   = 300  // longer code lines are generated or data
	maxParts    = 8
)

// excerpts adds the text of the best matches: the document about the topic first,
// then the parts of code that fit best, with one place where each is used.
// It reports whether anything was added.
func (ix *Index) excerpts(p *page, doc *x.File, list []Hit, parts map[int][]part, q []string) bool {
	any := false
	if doc != nil {
		if lines := ix.source(doc.Path); lines != nil {
			any = ix.document(p, doc, lines, q)
		}
	}
	type pick struct {
		i int
		part
		w float64
	}
	top := 0.
	for _, h := range list {
		for _, r := range parts[h.I] {
			top = max(top, r.v)
		}
	}
	var picks []pick
	for k, h := range list {
		if k == 10 {
			break
		}
		for n, r := range parts[h.I] {
			if r.name == "" && r.to-r.from < 3 {
				continue // one matching line of a view says little
			}
			picks = append(picks, pick{h.I, r, (.4 + .6*h.Score) * r.v / top * (1 - .25*float64(n))})
		}
	}
	shown := map[int][]part{}
	for n := 0; n < maxParts && len(picks) > 0; {
		best := 0
		for k := range picks {
			if picks[k].w > picks[best].w {
				best = k
			}
		}
		c := picks[best]
		picks = append(picks[:best], picks[best+1:]...)
		if c.w < .25 && n > 1 {
			break
		}
		f := ix.G.Files[c.i]
		lines := ix.source(f.Path)
		if overlaps(shown[c.i], c.part) || lines == nil || c.to > len(lines) || !p.excerpt(f, c.name, lines, c.from, c.to, blockTokens) {
			continue
		}
		any = true
		n++
		shown[c.i] = append(shown[c.i], c.part)
		if len(text.Split(c.name)) < 2 || f.Lang == "php" && c.name[0] < 'a' && strings.ToUpper(c.name) != c.name {
			continue // a class is named in too many places to show one
		}
		for _, h := range list { // the first linked file that uses it
			if _, linked := ix.G.W[c.i][h.I]; !linked || h.I == c.i {
				continue
			}
			g := ix.G.Files[h.I]
			at, _ := useLines(ix.Root, g.Path, 1, c.name)
			if len(at) == 0 {
				continue
			}
			picks = append(picks, pick{h.I, part{from: max(1, at[0]-4), to: min(g.Lines, at[0]+6)}, c.w * .8})
			break
		}
	}
	return any
}

// document shows a short document in full. Of a longer one it shows the opening,
// the sections that fit best and where the others start.
func (ix *Index) document(p *page, f *x.File, lines []string, q []string) bool {
	if text.Tokens(strings.Join(lines, "\n"))+2*len(lines) <= wholeTokens {
		return p.excerpt(f, "", lines, 1, len(lines), wholeTokens+200)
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
	left := wholeTokens - size(all[0], openTokens)
	show := map[int]bool{0: true}
	for _, k := range order {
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
			any = p.excerpt(f, "", lines, s.from, s.to, openTokens)
		case show[k]:
			any = p.excerpt(f, "", lines, s.from, s.to, docTokens) || any
		case len(rest) < 15:
			rest = append(rest, span(s.from, s.to)+" "+s.name)
		}
	}
	if len(rest) > 0 {
		p.line("other sections: " + strings.Join(rest, "; "))
	}
	return any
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
	src, err := scan.Read(ix.Root, path)
	if err != nil || src == "" || strings.Contains(src, "PRIVATE KEY-----") {
		return nil
	}
	return strings.Split(src, "\n")
}

// excerpt adds numbered lines of one file, as many as fit the limit and the page.
func (p *page) excerpt(f *x.File, name string, lines []string, from, to, limit int) bool {
	head := "\n== " + f.Path + " "
	left := min(limit, p.left) - text.Tokens(head+name) - 12
	var b strings.Builder
	last := from - 1
	for i := from; i <= to && (f.Lang == "doc" || i < from+maxLines); i++ {
		l := strings.TrimRight(lines[i-1], " \t")
		if f.Lang == "doc" {
			l = text.Mask(l)
		} else {
			if len(l) > lineChars {
				l = strings.ToValidUTF8(l[:lineChars], "") + " [cut]"
			}
			l = maskFor(f.Lang, l)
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
		return false // too little to be of use
	}
	head += span(from, last)
	if last < to {
		head += fmt.Sprintf(" (continues to %d)", to)
	}
	if name != "" {
		head += " " + name
	}
	return p.put(head + "\n" + strings.TrimSuffix(b.String(), "\n"))
}

// maskFor hides credentials without hiding ordinary expressions in program code.
func maskFor(lang, line string) string {
	if lang == "php" || lang == "js" {
		return text.MaskCode(line)
	}
	return text.Mask(line)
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
		name = strings.TrimSpace(strings.TrimLeft(l, "#"))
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
		for w, n := range seen {
			s.v += n * ix.docs.idf(w)
		}
		if n := strings.ToLower(s.name); strings.Contains(n, "how it works") || strings.Contains(n, "overview") {
			s.v += .5 * sum
		}
	}
}
