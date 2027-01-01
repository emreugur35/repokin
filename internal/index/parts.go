package index

import (
	"math"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"

	x "repokin/internal/extract"
	"repokin/internal/text"
)

// Settings for the choice of parts. Questions with known lines from 14
// repositories and commits of 28 agreed on them; values nearby do as well.
const (
	longPart    = 60  // lines; of a longer function only its best stretches count
	stretch     = 30  // lines of a stretch
	stretchGap  = 8   // a stretch ends before so many lines without a search word
	blockLines  = 20  // lines; a word is rare when few blocks of this length hold it
	likeWord    = .25 // weight of a word that only begins like a search word
	inName      = 1.5 // weight of a search word in the name of a part
	listedParts = 5   // parts of one file in the list
	maxStarts   = 2e4 // lines of one file where a stretch may start; generated code can nest functions without end
)

// part is a range of lines that fits the search words.
type part struct {
	name     string // symbol name, empty for a plain range
	at       string // lines as shown in the list, without the comment above
	in       string // lines of the whole function, when this is a stretch of it
	from, to int    // first and last line, counted from 1
	asked    bool   // the question names it
	v        float64
	share    float64 // of the search words that it holds, weighted by how rare they are
}

// place is a search word on a line.
type place struct {
	word   int
	weight float64
}

// searched is a listed file with the places of the search words.
type searched struct {
	f      *x.File
	lines  []string
	places [][]place // by line
	near   []float64 // rareness of the different words on a line and the two below
	parts  []part    // best first
	starts int       // tried for stretches
}

// topic is what one question looks for.
type topic struct {
	words []string
	rare  []float64 // how rare each word is in the listed files
	all   float64
	best  float64 // the largest share of the words that one part holds
	files map[int]*searched
}

// each calls f for 0 to n-1, several at a time.
func each(n int, f func(i int)) {
	var wg sync.WaitGroup
	step := min(runtime.NumCPU(), 8)
	for w := range min(step, n) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := w; i < n; i += step {
				f(i)
			}
		}()
	}
	wg.Wait()
}

// look finds the parts of the listed files that fit the question. Parts of all
// files are rated alike, so that they can be compared with each other. Files with
// a weak match do not change what counts as a rare word.
func (ix *Index) look(list, weak []Hit, q []string, asked map[string]bool) *topic {
	t := &topic{words: q, rare: make([]float64, len(q)), files: map[int]*searched{}}
	strong := len(list)
	list = append(slices.Clip(list), weak...)
	all := make([]*searched, len(list))
	each(len(list), func(i int) {
		f := ix.G.Files[list[i].I]
		all[i] = &searched{f: f, lines: ix.lines(f.Path)}
		all[i].find(q)
	})
	blocks, with := 0, make([]int, len(q))
	for i, s := range all {
		if t.files[list[i].I] = s; i >= strong {
			continue
		}
		blocks += len(s.lines)/blockLines + 1
		last := make([]int, len(q))
		for k, l := range s.places {
			for _, p := range l {
				if b := k/blockLines + 1; p.weight == 1 && last[p.word] != b {
					last[p.word] = b
					with[p.word]++
				}
			}
		}
	}
	for k, n := range with {
		t.rare[k] = math.Log(1 + float64(blocks)/float64(max(1, n)))
		t.all += t.rare[k]
	}
	each(len(all), func(i int) { t.rate(all[i], asked) })
	for _, s := range all[:strong] {
		for _, p := range s.parts {
			t.best = max(t.best, p.share)
		}
	}
	return t
}

// find notes where the search words are.
func (s *searched) find(q []string) {
	s.places = make([][]place, len(s.lines))
	known := map[string]place{}
	for i, l := range s.lines {
		text.EachWord(l, func(w string) {
			p, ok := known[w]
			if !ok {
				for k, v := range q {
					if v == w {
						p = place{k, 1}
						break
					} else if p.weight == 0 && alike(v, w) {
						p = place{k, likeWord}
					}
				}
				known[w] = p
			}
			if p.weight > 0 {
				s.places[i] = append(s.places[i], p)
			}
		})
	}
}

// alike reports whether two words have the same beginning, such as rotate and rotation.
func alike(a, b string) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	n := 0
	for n < len(a) && a[n] == b[n] {
		n++
	}
	return n >= 4 && n == len(a) || n >= 5 && n >= len(a)-2
}

// score is BM25 for one part, with a bonus for words in its name. It grows with
// the share of the search words that the part holds, and that stand close together.
func (t *topic) score(n, name []float64, size int, near float64) (v, share float64) {
	has := 0.
	for k, tf := range n {
		if tf+name[k] > 0 {
			v += t.rare[k] * (tf*(k1+1)/(tf+k1*(.5+float64(size)/40)) + name[k])
			has += t.rare[k]
		}
	}
	share = has / t.all
	return v * math.Sqrt(math.Sqrt(share)) * (1 + near/t.all), share
}

// rate collects the parts of a file: functions, stretches of long functions, and
// stretches of the code around them, such as fields, tables and options.
func (t *topic) rate(s *searched, asked map[string]bool) {
	f, lines := s.f, s.lines
	s.near = make([]float64, len(lines))
	for i := range lines {
		if len(s.places[i]) == 0 {
			continue
		}
		seen := make([]bool, len(t.words))
		for _, l := range s.places[i:min(i+3, len(lines))] {
			for _, p := range l {
				if p.weight == 1 && !seen[p.word] {
					seen[p.word] = true
					s.near[i] += t.rare[p.word]
				}
			}
		}
	}
	taken := importLines(lines)
	for i, l := range lines {
		taken[i] = taken[i] || header(l)
	}
	best := 0.
	for _, y := range f.Syms {
		if skipped(f, y) || y.Start > len(lines) {
			continue
		}
		from, to := above(f.Lang, lines, y.Start-1), min(y.End, len(lines))
		if to <= from {
			continue
		}
		for i := from; i < to; i++ {
			taken[i] = true
		}
		name := make([]float64, len(t.words))
		text.EachWord(y.Name, func(w string) {
			for k, v := range t.words {
				if v == w {
					name[k] = inName
				}
			}
		})
		at, named := span(y.Start, y.End), asked[last(y.Name)]
		if to-from > longPart && !named {
			at = span(from+1, y.End)
			for k := range name {
				name[k] /= 3 // the name says less about a stretch
			}
			for _, p := range t.stretches(s, nil, name, from, to, 3) {
				p.name, p.in = y.Name, at
				s.parts = append(s.parts, p)
				best = max(best, p.v)
			}
			continue
		}
		n, near := make([]float64, len(t.words)), 0.
		for i := from; i < to; i++ {
			near = max(near, s.near[i])
			for _, p := range s.places[i] {
				n[p.word] += p.weight
			}
		}
		v, share := t.score(n, name, to-from, near)
		if y.Kind == "class" || y.Kind == "type" || y.End-y.Start < 2 {
			v /= 2 // a declaration explains less than the code that uses it
		}
		if v > 0 {
			s.parts = append(s.parts, part{name: y.Name, at: at, from: from + 1, to: to, asked: named, v: v, share: share})
			best = max(best, v)
		}
	}
	for i, p := range s.parts {
		if p.asked {
			s.parts[i].v = 1.01 * best // the question names this part, so it comes first
		}
	}
	s.parts = append(s.parts, t.stretches(s, taken, make([]float64, len(t.words)), 0, len(lines), listedParts)...)
	sort.SliceStable(s.parts, func(a, b int) bool { return s.parts[a].v > s.parts[b].v })
}

// listed returns the best parts of the file at place k of the list. Far down the
// list more than the best part is not worth its space.
func (s *searched) listed(k int) []part {
	n, most := 0, listedParts
	if k >= 10 {
		most = 1
	} else if k >= 6 {
		most = 3
	}
	for n < min(most, len(s.parts)) && s.parts[n].v >= s.parts[0].v*.3 {
		n++
	}
	return s.parts[:n]
}

// labels names parts with their lines. Parts with the same name share one label.
func labels(parts []part) string {
	type group struct{ name, in string }
	var order []group
	at := map[group][]string{}
	for _, p := range parts {
		g := group{p.name, p.in}
		if at[g] == nil {
			order = append(order, g)
		}
		at[g] = append(at[g], p.at)
	}
	var out []string
	for _, g := range order {
		l := strings.Join(at[g], ", ")
		if g.in != "" {
			l += " (inside " + g.in + ")"
		}
		if g.name == "" && strings.ContainsAny(l, "-,") {
			g.name = "lines"
		} else if g.name == "" {
			g.name = "line"
		}
		out = append(out, g.name+" "+l)
	}
	return strings.Join(out, ", ")
}

// stretches returns the best separate groups of matching lines between from and
// to (counted from 0, to excluded) that hold no taken line.
func (t *topic) stretches(s *searched, taken []bool, name []float64, from, to, limit int) []part {
	free := func(i int) bool { return taken == nil || !taken[i] }
	var all []part
	n := make([]float64, len(t.words))
	for i := from; i < to; i++ {
		if len(s.places[i]) == 0 || !free(i) {
			continue
		}
		if s.starts++; s.starts > maxStarts {
			break
		}
		clear(n)
		best, near := part{}, 0.
		for j, last := i, i; j < min(to, i+stretch) && j-last <= stretchGap && free(j); j++ {
			if len(s.places[j]) == 0 {
				continue
			}
			last = j
			near = max(near, s.near[j])
			for _, p := range s.places[j] {
				n[p.word] += p.weight
			}
			if v, share := t.score(n, name, j-i+5, near); v > best.v {
				best = part{from: i, to: j, v: v, share: share}
			}
		}
		all = append(all, best)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].v > all[j].v })
	var out []part
next:
	for _, p := range all {
		if len(out) == limit || p.v < .3*all[0].v {
			break
		}
		for _, o := range out {
			if p.from <= o.to+3 && o.from <= p.to+3 {
				continue next
			}
		}
		out = append(out, p)
	}
	for i := range out { // two lines around it, and numbers from 1
		p := &out[i]
		a, b := max(from, p.from-2), min(to-1, p.to+2)
		for a < p.from && (!free(a) || strings.TrimSpace(s.lines[a]) == "") {
			a++
		}
		for b > p.to && (!free(b) || strings.TrimSpace(s.lines[b]) == "") {
			b--
		}
		p.from, p.to, p.at = a+1, b+1, span(a+1, b+1)
	}
	return out
}

// above returns the line (from 0) where the comment right above a definition starts.
func above(lang string, lines []string, at int) int {
	for i := at; i > 0 && at-i < 12; i-- {
		if l := strings.TrimSpace(lines[i-1]); !comment(lang, l) && !strings.HasPrefix(l, "@") && !strings.HasPrefix(l, "--") {
			return i
		}
	}
	return max(0, at-12)
}
