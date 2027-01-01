package extract

import (
	"regexp"
	"strings"
)

// window is a stretch of whole lines.
type window struct{ from, to int }

// windows returns the lines around each key, from the start of the line that
// holds it to the end of the line reach bytes further. Overlaps are merged.
//
// Most files hold no match for most patterns, and looking for a fixed word is
// far cheaper than running a regular expression over the whole file.
func windows(s string, reach int, keys ...string) []window {
	var out []window
	at := make([]int, len(keys)) // next position of every key
	for i, k := range keys {
		at[i] = strings.Index(s, k)
	}
	for {
		best := -1
		for i, p := range at {
			if p >= 0 && (best < 0 || p < at[best]) {
				best = i
			}
		}
		if best < 0 {
			return out
		}
		p := at[best]
		if n := len(out); n > 0 && p <= out[n-1].to { // no second search for the ends of a very long line
			if p+reach > out[n-1].to {
				out[n-1].to = lineEnd(s, min(len(s), p+reach))
			}
		} else {
			out = append(out, window{strings.LastIndexByte(s[:p], '\n') + 1, lineEnd(s, min(len(s), p+reach))})
		}
		for i, k := range keys {
			if at[i] >= 0 && at[i] <= p {
				next := p + 1
				if j := strings.Index(s[next:], k); j >= 0 {
					at[i] = next + j
				} else {
					at[i] = -1
				}
			}
		}
	}
}

// near is FindAllStringSubmatchIndex for a pattern that can only match close to one of the keys.
func near(re *regexp.Regexp, s string, reach int, keys ...string) [][]int {
	var out [][]int
	for _, w := range windows(s, reach, keys...) {
		for _, m := range re.FindAllStringSubmatchIndex(s[w.from:w.to], -1) {
			for i := range m {
				if m[i] >= 0 {
					m[i] += w.from
				}
			}
			out = append(out, m)
		}
	}
	return out
}

// onLines matches a pattern that starts with ^ on every line that passes the
// filter, and returns at most limit matches. A match may end on the next line.
// A pattern on a few short lines costs a fraction of the same pattern on a file.
func onLines(re *regexp.Regexp, s string, limit int, filter func(line, next string) bool) [][]int {
	var out [][]int
	done := 0 // end of the last match
	for at, to := 0, lineEnd(s, 0); at < len(s) && len(out) < limit; {
		to2 := to
		if to < len(s) {
			to2 = lineEnd(s, to+1)
		}
		if at >= done && filter(s[at:to], s[min(to+1, to2):to2]) {
			if m := re.FindStringSubmatchIndex(s[at:to2]); m != nil && m[0] == 0 {
				for i := range m {
					if m[i] >= 0 {
						m[i] += at
					}
				}
				done = m[1]
				out = append(out, m)
			}
		}
		at, to = to+1, to2
	}
	return out
}

// wordSet returns the words of a list that is separated by "|".
func wordSet(lists ...string) map[string]bool {
	set := map[string]bool{}
	for _, l := range lists {
		for _, w := range strings.Split(l, "|") {
			set[w] = true
		}
	}
	return set
}

// ascii reports whether \w matches the byte.
func ascii(c byte) bool { return c < 0x80 && word(c) }

// capitals calls do for every word that starts with a capital letter.
func capitals(s string, do func(from, to int)) {
	for i := 0; i < len(s); i++ {
		if !ascii(s[i]) {
			continue
		}
		from := i
		for i < len(s) && ascii(s[i]) {
			i++
		}
		if s[from] >= 'A' && s[from] <= 'Z' {
			do(from, i)
		}
	}
}

// group returns a submatch of near, or "" when it took no part in the match.
func group(s string, m []int, n int) string {
	if m[2*n] < 0 {
		return ""
	}
	return s[m[2*n]:m[2*n+1]]
}

// before returns the position of the last character before i that is no white space, or -1.
func before(s string, i int) int {
	for i--; i >= 0 && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r'); i-- {
	}
	return i
}

// wordBefore returns the start of the identifier that ends at i (exclusive).
func wordBefore(s string, i int) int {
	for i > 0 && word(s[i-1]) {
		i--
	}
	return i
}
