package index

import (
	"fmt"
	"math"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"

	x "repokin/internal/extract"
	"repokin/internal/scan"
	"repokin/internal/text"
)

// Config files are a kind of their own beside code and documents: workflows,
// build files, settings, manifests, translations. They never take a place in the
// ranking of the code. A question gets them when one block of a file holds a large
// share of its words.

// MaxConf is how many config files are indexed.
const MaxConf = 1000

const (
	maxAlike   = 12 // more files of one type side by side are data, such as the results of a benchmark
	confTried  = 8  // files whose blocks are compared
	confListed = 4
	confQuoted = 4   // blocks that are shown as text
	confTokens = 450 // of one block
	confDoc    = 450 // tokens of the document when a config file answers the question
	confRows   = 40  // lines of the longest block, and of a file that is shown in full
	confRun    = 30  // the same for neighbours in a block that is too long
	confSmall  = 24  // a block up to this size is not taken apart

	outerWord = .7 // a search word in the path or in the key around a block, compared to one inside
	dense     = .1 // for a block where every line fits
	confNamed = .3 // for a file that the question names
	minListed = .4
)

// quotes reports whether a config file with this share of the question is worth
// its space. The bar is higher when the code fits the question as well.
func quotes(share, code float64) bool { return share >= .3+.4*code }

// ---------- choice of the files ----------

// locale finds the language in en.json, lang/pt-BR/mail.json, messages_de.properties and values-fr/strings.xml.
var locale = regexp.MustCompile(`(?:^|[/._\-])([a-z]{2,3}(?:[_\-](?:r?[A-Z]{2,3}|[A-Z][a-z]{3}))?)[./]`)

// tongues calls f for every part of a path that may be a language, with the path around it.
func tongues(p string, f func(around, tongue string)) {
	for at := 0; ; {
		m := locale.FindStringSubmatchIndex(p[at:])
		if m == nil {
			return
		}
		f(p[:at+m[2]]+"*"+p[at+m[3]:], p[at+m[2]:at+m[3]])
		at += m[3]
	}
}

// chosen remembers which config files are worth reading, because the choice costs
// more than the rest of a refresh that finds nothing new.
type chosen struct {
	from []string
	keep map[string]int // the number of languages for a translation, otherwise 1
}

// settings picks the config files that are worth reading: of a translation one
// language, and no folders full of data.
func (ix *Index) settings(all []scan.File) []scan.File {
	if !slices.EqualFunc(all, ix.chosen.from, func(f scan.File, p string) bool { return f.Path == p }) {
		ix.chosen = choose(all)
	}
	var out []scan.File
	for _, f := range all {
		if ix.chosen.keep[f.Path] > 0 {
			out = append(out, f)
		}
	}
	return out
}

func choose(all []scan.File) chosen {
	c := chosen{keep: map[string]int{}}
	group := map[string][]string{} // languages with the same path around them
	for _, f := range all {
		c.from = append(c.from, f.Path)
		tongues(f.Path, func(around, t string) { group[around] = append(group[around], t) })
	}
	first := map[string]string{} // the language that is kept
	for k, l := range group {
		n := 0
		for _, t := range l {
			switch t[:2] {
			case "de", "fr", "es", "it", "pt", "ru", "ja", "nl", "pl", "tr", "ko":
				if len(t) != 3 {
					n++
				}
			}
		}
		if len(l) < 3 || n < 2 {
			continue // apps/web, apps/api and apps/ui are no languages
		}
		sort.Strings(l)
		first[k] = l[0]
		for _, t := range [...]string{"en_GB", "en-GB", "en_US", "en-US", "en"} {
			if slices.Contains(l, t) {
				first[k] = t
			}
		}
	}
	alike := map[string]int{}
	for _, p := range c.from {
		c.keep[p] = 1
		tongues(p, func(around, t string) {
			if f := first[around]; f == t {
				c.keep[p] = max(c.keep[p], len(group[around]))
			} else if f != "" {
				c.keep[p] = -1 << 20
			}
		})
		if c.keep[p] > 0 {
			alike[path.Dir(p)+path.Ext(p)]++
		}
	}
	for _, p := range c.from {
		if alike[path.Dir(p)+path.Ext(p)] > maxAlike && !strings.Contains("/"+p, "/.github/") {
			c.keep[p] = 0
		}
	}
	return c
}

// ---------- blocks ----------

// block is a part of a config file that belongs together: a key with its
// children, a step of a job, a target with its commands.
type block struct {
	from, to int // first and last line, counted from 0
	up       int // the block around it, or -1
	depth    int
}

// depths tells how deep every line is nested, or -1 for an empty line.
func depths(p string, lines []string) []int {
	base, ext := path.Base(p), strings.ToLower(path.Ext(p))
	out := make([]int, len(lines))
	for i, l := range lines {
		if strings.TrimSpace(l) == "" {
			out[i] = -1
			continue
		}
		t := strings.TrimLeft(l, " \t")
		in := l[:len(l)-len(t)]
		w := 2 * (len(in) + 3*strings.Count(in, "\t"))
		switch ext {
		case ".yml", ".yaml", ".neon":
			if strings.HasPrefix(t, "- ") {
				w++ // the items of a list may stand right below its key
			}
		case ".toml", ".ini", ".cfg", ".conf", ".iss":
			if l[0] != '[' {
				w += 2
			}
		default:
			if (strings.HasPrefix(base, "Dockerfile") || strings.HasPrefix(base, "Containerfile")) && !strings.HasPrefix(l, "FROM ") {
				w += 2
			}
		}
		out[i] = w
	}
	for i := len(lines) - 2; i >= 0; i-- { // a comment belongs to what follows
		if out[i] >= 0 && out[i+1] >= 0 && comment("conf", lines[i]) {
			out[i] = out[i+1]
		}
	}
	return out
}

// blocks splits a config file by its indentation.
func blocks(p string, lines []string) []block {
	var out []block
	var open []int
	for i, d := range depths(p, lines) {
		if d < 0 {
			continue
		}
		top := func() int { return out[open[len(open)-1]].depth }
		for len(open) > 0 && top() > d {
			open = open[:len(open)-1]
		}
		t := strings.TrimSpace(lines[i])
		goesOn := len(open) > 0 && top() == d && closes(t) // the end of a block stands at the depth of its start
		if !goesOn {
			if len(open) > 0 && top() == d {
				open = open[:len(open)-1]
			}
			up := -1
			if len(open) > 0 {
				up = open[len(open)-1]
			}
			out = append(out, block{from: i, up: up, depth: d})
			open = append(open, len(out)-1)
		}
		for _, k := range open {
			out[k].to = i
		}
		if goesOn && !strings.HasPrefix(t, "else") && !strings.ContainsAny(t[len(t)-1:], "{([") {
			open = open[:len(open)-1]
		}
	}
	return out
}

func closes(t string) bool {
	return strings.ContainsAny(t[:1], "}])") || t == "end" || strings.HasPrefix(t, "</") || strings.HasPrefix(t, "end") && strings.HasSuffix(t, ")") || strings.HasPrefix(t, "else")
}

// question is what a config file is compared with.
type question struct {
	words map[string]int // place of every search word
	idf   []float64
	all   float64 // sum of idf
}

// fitting finds up to three blocks of a config file that hold the most of the
// question, and the share of the question that the best one holds.
func (ix *Index) fitting(f *x.File, q question) ([]part, float64) {
	lines := ix.source(f.Path)
	hit := make([][]int, len(lines))      // search words per line
	hits := make([]int, len(lines)+1)     // lines with a search word above a line
	around := make([]float64, len(q.idf)) // what the path says holds for every block
	for i, l := range lines {
		text.EachWord(l, func(w string) {
			if k, ok := q.words[w]; ok {
				hit[i] = append(hit[i], k)
			}
		})
		hits[i+1] = hits[i] + min(1, len(hit[i]))
	}
	if hits[len(lines)] == 0 {
		return nil, 0
	}
	text.EachWord(f.Path, func(w string) {
		if k, ok := q.words[w]; ok {
			around[k] = outerWord
		}
	})
	bl := blocks(f.Path, lines)
	inner := make([][]int, len(bl)+1) // the blocks in every block, and first those at the top
	for k, b := range bl {
		inner[b.up+1] = append(inner[b.up+1], k)
	}
	type candidate struct {
		part
		share float64
	}
	var found []candidate
	for up, l := range inner {
		up-- // the block around the ones in l
		long := up < 0 && len(lines) > confRows || up >= 0 && bl[up].to-bl[up].from >= confRows
		outer := slices.Clone(around)
		for k := up; k >= 0; k = bl[k].up {
			for _, w := range hit[bl[k].from] {
				outer[w] = outerWord
			}
		}
		for a, k := range l {
			from := bl[k].from
			if hits[bl[k].to+1] == hits[from] || bl[k].to-from >= confRows {
				continue
			}
			seen := slices.Clone(outer)
			var top candidate         // one run for each start, or a file of short lines gives a million of them
			for n, j := range l[a:] { // neighbours only in a block that is too long to be shown
				b := bl[j]
				if n > 0 && (!long || b.to-from >= confRun) {
					break
				}
				if hits[b.to+1] == hits[b.from] {
					continue
				}
				for _, h := range hit[b.from : b.to+1] {
					for _, w := range h {
						seen[w] = 1
					}
				}
				share := 0.
				for w, s := range seen {
					share += s * q.idf[w] / q.all
				}
				rows, full := float64(b.to-from+1), float64(hits[b.to+1]-hits[from])
				v := share + dense*min(1, full/5)*full/rows
				if v > top.v {
					top = candidate{part{from: from, to: b.to, v: v}, share}
				}
			}
			if top.v > 0 {
				found = append(found, top)
			}
		}
	}
	if len(found) == 0 {
		return nil, 0
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].v > found[j].v })
	var out []part
	for _, r := range found {
		if len(out) == 3 || r.v < .6*found[0].v {
			break
		}
		from, to := widen(bl, lines, r.from, r.to)
		if p := (part{from: from + 1, to: to + 1, v: r.v}); !overlaps(out, p) {
			out = append(out, p)
		}
	}
	return out, found[0].share
}

// widen takes in the block around a few lines when it is short, and the comment above.
func widen(bl []block, lines []string, from, to int) (int, int) {
	if len(lines) <= confRows {
		at := from
		for from = 0; from < at && strings.HasPrefix(lines[from], "<?xml"); {
			from++
		}
		if from < at && strings.HasPrefix(lines[from], "<!--") { // a licence
			for from < at && !strings.Contains(lines[from], "-->") {
				from++
			}
			from++
		}
		for to = len(lines) - 1; to > 0 && strings.TrimSpace(lines[to]) == ""; {
			to--
		}
		return min(from, at), to
	}
	for k := len(bl) - 1; k >= 0; k-- {
		if b := bl[k]; b.from <= from && b.to >= to && b.to-b.from < confSmall {
			from, to = b.from, b.to
		}
	}
	for n := 0; n < 6 && from > 0 && comment("conf", lines[from-1]); n++ {
		from--
	}
	return from, to
}

// blockName names the block of the lines from a to b by its first line that says something, or by its comment.
func blockName(lines []string, a, b int) string {
	said, open := "", false // open: inside <!-- -->
	for i := a; i < b; i++ {
		l := strings.TrimSpace(lines[i])
		note := open || comment("conf", l) || strings.HasPrefix(l, ";") || strings.HasPrefix(l, "<!--")
		if open = (open || strings.HasPrefix(l, "<!--")) && !strings.Contains(l, "-->"); len(l) < 2 || l == ".TP" || strings.HasPrefix(l, "<?xml") || note && said != "" {
			continue
		}
		if l = strings.ReplaceAll(strings.TrimSpace(maskFor("conf", lines, i)), "\"", ""); strings.HasPrefix(l, ".") { // a manual page
			_, l, _ = strings.Cut(strings.ReplaceAll(l, "\\", ""), " ")
		} else {
			name, _, closed := strings.Cut(l, "</")
			if closed { // <id>shop</id>
				l = strings.Replace(name, ">", " ", 1)
			} else if strings.HasPrefix(l, "[") { // [profile.release]
				l = strings.Trim(l, "[]")
			}
			l = strings.TrimPrefix(strings.TrimLeft(l, "- .'<[#/*;!"), "name:")
		}
		if l = strings.Trim(strings.Join(strings.Fields(l), " "), "{[(:, '>"); len(l) < 2 {
			continue
		}
		if len(l) > 40 {
			l = strings.ToValidUTF8(l[:40], "") + "..."
		}
		if !note {
			return l
		}
		said = l
	}
	return said
}

// ---------- answer ----------

// confHit is one config file with its best blocks.
type confHit struct {
	f        *x.File
	parts    []part
	v, share float64
}

// searchConf ranks the config files. BM25 picks the candidates, the best block decides.
func (ix *Index) searchConf(keywords, words []string) []confHit {
	q := question{words: map[string]int{}}
	files := float64(len(ix.G.Files) + len(ix.confFiles))
	for i, w := range words {
		n := float64(len(ix.full.with(w)) + len(ix.conf.with(w)))
		v := math.Log(1 + (files-n+.5)/(n+.5))
		q.words[w], q.idf, q.all = i, append(q.idf, v), q.all+v
	}
	named := map[string]bool{}
	for _, k := range keywords {
		for _, w := range strings.Fields(strings.ToLower(k)) {
			named[strings.Trim(w, "()$`'\",;")] = true
		}
	}
	var out []confHit
	r := best(ix.conf.score(words))
	for _, h := range r[:min(confTried, len(r))] {
		f := ix.confFiles[h.I]
		parts, share := ix.fitting(f, q)
		if len(parts) == 0 {
			continue
		}
		if named[strings.ToLower(path.Base(f.Path))] {
			share += confNamed
			parts[0].v += confNamed
		}
		out = append(out, confHit{f, parts, parts[0].v + .1*h.Score, share})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].v > out[j].v })
	n := 0
	for n < min(confListed, len(out)) && out[n].v >= max(minListed, .5*out[0].v) {
		lines := ix.source(out[n].f.Path)
		for k := range out[n].parts {
			if r := &out[n].parts[k]; r.to <= len(lines) { // it may have changed since
				r.name = blockName(lines, r.from-1, r.to)
			}
		}
		n++
	}
	return out[:n]
}

// confLine is the line of a config file in the list.
func (ix *Index) confLine(h confHit) string {
	var l []string
	for _, p := range h.parts {
		l = append(l, strings.TrimSpace(p.name+" "+span(p.from, p.to)))
	}
	s := "config: " + h.f.Path + "  " + strings.Join(l, ", ")
	if n := ix.chosen.keep[h.f.Path]; n > 1 {
		s += fmt.Sprintf("  (one of %d languages)", n)
	}
	return s
}

// quoteConf adds the text of the blocks that fit the question, compared with the
// best part of the code. Of files with the same name, such as package.json, it
// quotes one.
func (ix *Index) quoteConf(p *page, hits []confHit, code float64) bool {
	n := 0
	used := map[string]bool{}
	for _, h := range hits {
		base := path.Base(h.f.Path)
		if used[base] || !quotes(h.share, code) {
			continue
		}
		used[base] = true
		lines := ix.source(h.f.Path)
		for _, r := range h.parts {
			if n < confQuoted && r.to <= len(lines) && p.excerpt(h.f, r.name, lines, r.from, r.to, confTokens) > 0 {
				n++
			}
		}
	}
	return n > 0
}

// outlineConf lists the parts of a config file at the top, or one step below when
// everything stands in one block, as in JSON.
func (ix *Index) outlineConf(p *page, f *x.File) {
	lines := ix.source(f.Path)
	bl := blocks(f.Path, lines)
	up := -1
	for k, b := range bl {
		if b.up < 0 && 2*(b.to-b.from) > len(lines) {
			up = k
		}
	}
	left := 0
	for _, b := range bl {
		t := blockName(lines, b.from, b.to+1)
		if b.up != up || t == "" || b.to == b.from && comment("conf", lines[b.from]) {
			continue
		}
		if left > 0 || !p.line("  "+span(b.from+1, b.to+1)+" "+t) {
			left++
		}
	}
	if left > 0 {
		p.left += 20
		p.line(fmt.Sprintf("  (%d more, raise budget)", left))
	}
}
