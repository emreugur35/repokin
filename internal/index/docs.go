package index

import (
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"

	x "repokin/internal/extract"
	"repokin/internal/text"
)

// Two kinds of documents need two kinds of answers. One explains the code and
// names its files: it is quoted at length, as it answers what no single function
// can. The other tells users how to call the program. It is named with the lines
// that fit, because a change often has to be made there too, and only its best
// passage is quoted.
const (
	listedDocs    = 3   // documents in the list
	docNames      = 3   // a document that names so many code files explains the code
	docShare      = .25 // part of the question that a document must hold to be listed
	rootShare     = .5  // the same for one in the root that explains the code: it would fit every question
	passageShare  = .5  // part of the question that a quoted passage must hold
	passageLines  = 24  // length of a passage
	passageTokens = 250 // the same for a quoted one
)

// dull matches documents that say nothing about how the program works, or that
// the agent has read already. ARCHITECTURE.md and WEBHOOKS.md are not among them.
var dull = regexp.MustCompile(`(?i)^(?:\.github/.*|(?:agents?|claude|gemini|changelog|changes|history|news|releases?(?:[_-]notes)?|licen[sc]e|notice|authors|contributors|maintainers|contributing|code[_-]of[_-]conduct|security|support)(?:[._-][a-z]{2}(?:[_-][a-z]{2,4})?)?\.(?:mdx?|rst))$`) // also CHANGELOG.de.md

// readme matches the document that every agent opens first. Its passages are
// worth a place, but not all of it.
var readme = regexp.MustCompile(`(?i)^readme[^/]*$`)

// documents lists the documents that fit, with the lines of their best passages.
// It returns the first one, which is worth quoting.
func (ix *Index) documents(p *page, docs, hits []Hit, q []string) *x.File {
	q = ix.known(q)
	var best *x.File
	n := 0
	for _, d := range ix.preferLinked(docs, hits) {
		f := ix.docFiles[d.I]
		if n == listedDocs || d.Score < .6 {
			break
		}
		least := docShare
		if !strings.Contains(f.Path, "/") && ix.explains(f) {
			least = rootShare
		}
		if dull.MatchString(f.Path) || ix.share(d.I, q) < least {
			continue
		}
		var at []string
		for _, s := range ix.passages(f, q, passageLines, 1<<20) {
			at = append(at, strings.TrimSpace(s.name+" "+span(s.from, s.to)))
		}
		p.line(strings.TrimSpace("doc: " + f.Path + "  " + strings.Join(at, ", ")))
		if n++; n == 1 {
			best = f
		}
	}
	return best
}

// known leaves out the words that are nowhere in the project. A question about
// something new holds such words, and they say nothing against a document.
func (ix *Index) known(q []string) []string {
	return slices.DeleteFunc(slices.Clone(q), func(w string) bool { return len(ix.full.with(w)) == 0 && len(ix.docs.with(w)) == 0 })
}

// explains reports whether a document is about the code and not only about its use.
func (ix *Index) explains(f *x.File) bool {
	if readme.MatchString(f.Path) {
		return false
	}
	files := map[int]bool{}
	for _, r := range f.Refs {
		for d := path.Dir(f.Path); ; d = path.Dir(d) { // a path counts from the root or from a folder above the document
			if i, ok := ix.G.ByPath[path.Join(d, r.Name)]; ok {
				files[i] = true
				break
			}
			if d == "." {
				break
			}
		}
	}
	return len(files) >= docNames
}

// passages returns the best lines of the two sections that fit best. The value of
// each is the part of the question that it holds.
func (ix *Index) passages(f *x.File, q []string, size, tokens int) []part {
	lines := ix.lines(f.Path)
	if lines == nil {
		return nil
	}
	sum := 1e-9
	for _, w := range q {
		sum += ix.docs.idf(w)
	}
	all := sections(f, lines)
	for k := range all {
		s := &all[k]
		name := text.Split(s.name)
		s.from, s.to, s.v = ix.window(lines, *s, q, size, tokens)
		for _, w := range q {
			if slices.Contains(name, w) {
				s.v += .5 * ix.docs.idf(w)
			}
		}
		s.v /= sum
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].v > all[j].v })
	return slices.DeleteFunc(all[:min(2, len(all))], func(s part) bool { return s.v == 0 || s.v < .6*all[0].v })
}

// passage quotes the best lines of a document for users.
func (ix *Index) passage(p *page, f *x.File, lines []string, q []string) bool {
	l := ix.passages(f, ix.known(q), passageLines, passageTokens)
	return len(l) > 0 && l[0].v >= passageShare && p.excerpt(f, l[0].name, lines, l[0].from, l[0].to, passageTokens+60) > 0
}

// window returns the part of a section, up to a number of lines and tokens, that
// covers the question best, and its value. A long table is of no use when it is
// cut before the row in question.
func (ix *Index) window(lines []string, s part, q []string, size, tokens int) (int, int, float64) {
	pos := map[string]int{}
	idf := make([]float64, len(q))
	for i, w := range q {
		pos[w], idf[i] = i, ix.docs.idf(w)
	}
	hit := make([][]int, s.to-s.from+1)
	cost := make([]int, len(hit))
	all := 0
	for i := range hit {
		l := lines[s.from-1+i]
		cost[i] = text.Tokens(l) + 2
		all += cost[i]
		text.EachWord(l, func(w string) {
			if k, ok := pos[w]; ok {
				hit[i] = append(hit[i], k)
			}
		})
	}
	best, from, to := 0., 0, min(size, len(hit))-1
	for i := range hit {
		if len(hit[i]) == 0 {
			continue
		}
		seen := make([]bool, len(q))
		v, left, last := 0., tokens, i
		for j := i; j < len(hit) && j-i < size; j++ {
			if left -= cost[j]; left < 0 && j > i {
				break
			}
			for _, k := range hit[j] {
				if v += .1 * idf[k]; !seen[k] {
					seen[k] = true
					v += idf[k]
				}
				last = j
			}
		}
		if v > best*1.001 {
			best, from, to = v, i, last
		}
	}
	if len(hit) <= size && all <= tokens {
		return s.from, s.to, best
	}
	from, to = s.from+max(0, from-1), s.from+min(len(hit)-1, to+2) // a line before and two after it
	for from < to && strings.TrimSpace(lines[from-1]) == "" {
		from++
	}
	for to > from && strings.TrimSpace(lines[to-1]) == "" {
		to--
	}
	return from, to, best
}

var markup = regexp.MustCompile("<[^>]*>|\\{[:#][^}]*\\}|\\]\\([^)]*\\)|[\\[`*]")

// title is a heading without links, tags and anchors, and not too long for a list.
// The pattern would need minutes for a heading of 400 kB.
func title(s string) string {
	s = strings.Join(strings.Fields(markup.ReplaceAllString(strings.ToValidUTF8(s[:min(len(s), 500)], ""), "")), " ")
	if r := []rune(s); len(r) > 50 {
		s = strings.TrimSpace(string(r[:50])) + "..."
	}
	return text.Mask(s)
}
