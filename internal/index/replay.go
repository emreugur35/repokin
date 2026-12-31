package index

import (
	x "repokin/internal/extract"
	"repokin/internal/text"
)

// Case is a past commit used as a question: which files does its title lead to?
type Case struct {
	Title string
	Must  []string // changed code files that still exist, without tests
}

// Replay takes the newest suitable commits as cases and forgets everything
// history says since the oldest of them, so that no answer is known in advance.
func (ix *Index) Replay(max int) ([]Case, error) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if _, err := ix.refresh(); err != nil {
		return nil, err
	}
	var cases []Case
	n := 0
	for ; n < len(ix.commits)*2/3 && len(cases) < max; n++ {
		c := Case{Title: ix.commits[n].Title}
		for _, f := range ix.commits[n].Files {
			if _, ok := ix.G.ByPath[f]; ok && !x.IsTest(f) {
				c.Must = append(c.Must, f)
			}
		}
		if len(c.Must) >= 2 && len(c.Must) <= 8 && len(text.Query([]string{c.Title})) >= 3 {
			cases = append(cases, c)
		}
	}
	ix.commits = ix.commits[n:]
	ix.build()
	return cases, nil
}

// Neighbours returns the files that related would name for a file, best first.
func (ix *Index) Neighbours(file string) []string {
	var out []string
	if i, ok := ix.G.ByPath[file]; ok {
		for _, h := range ranked(ix.G.Related(i)) {
			if p := ix.G.Files[h.I].Path; !x.IsTest(p) {
				out = append(out, p)
			}
		}
	}
	return out
}

// Plain ranks files by how many of the words they contain. It stands for a
// search with grep and is the line that Search has to beat.
func (ix *Index) Plain(phrases []string) []string {
	s := map[int]float64{}
	for _, w := range text.Query(phrases) {
		for i, f := range ix.G.Files {
			if f.Words[w] > 0 && !f.Test {
				s[i]++
			}
		}
	}
	var out []string
	for _, h := range ranked(s) {
		out = append(out, ix.G.Files[h.I].Path)
	}
	return out
}
