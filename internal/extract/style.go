package extract

import "strings"

// style says how a language writes comments and strings.
type style struct {
	line   []string // starts a comment to the end of the line
	block  [][2]string
	quotes string // characters that open and close a string on one line
	triple string // characters that open a long string when written three times
	char   bool   // ' holds one character only, as in C or Rust
	raw    bool   // ` holds a string over several lines
	asIs   byte   // stands before a string without escapes: r in Rust, R in C++, @ in C#
	here   bool   // <<~SQL holds a string on the next lines
	long   bool   // a string goes on over line breaks
}

// asIsEnd returns the end of a string such as r#"…"#, R"(…)" or @"…" that opens
// with the quote at i, or 0. It may run over several lines.
func asIsEnd(src string, i int, mark byte) int {
	k := i
	for mark == 'r' && k > 0 && src[k-1] == '#' {
		k--
	}
	if mark == '@' && k > 1 && src[k-1] == '$' { // @$"…"
		k--
	}
	if k == 0 || src[k-1] != mark || mark != '@' && k > 1 && ascii(src[k-2]) && !strings.ContainsRune("bcu8UL", rune(src[k-2])) {
		return 0
	}
	end := `"` + src[k:i]
	switch mark {
	case '#': // Swift: #"a "b" c"#
		end = `"#`
	case '@':
		for j := i + 1; j < len(src); j++ {
			if src[j] != '"' {
				continue
			}
			if j++; j == len(src) || src[j] != '"' { // "" is a quote in the text
				return j
			}
		}
		return len(src)
	case 'R':
		p := strings.IndexByte(src[i:min(len(src), i+18)], '(')
		if p < 0 {
			return 0
		}
		end = ")" + src[i+1:i+p] + `"`
	}
	if j := strings.Index(src[i+1:], end); j >= 0 {
		return i + 1 + j + len(end)
	}
	return len(src)
}

// hereEnd returns the end of the text that <<~SQL or <<-"SQL" at i announces, or
// 0 when there is none. The text starts behind the line break at from.
func hereEnd(src string, i, from int) int {
	j := i + 2
	for j < min(len(src), i+4) && strings.IndexByte("~-\"'`", src[j]) >= 0 {
		j++
	}
	k := j
	for k < len(src) && word(src[k]) {
		k++
	}
	if k == j {
		return 0
	}
	for from < len(src) {
		to := lineEnd(src, from+1)
		if strings.TrimSpace(src[from+1:to]) == src[j:k] {
			return to
		}
		from = to
	}
	return 0
}

var cLike = style{line: []string{"//"}, block: [][2]string{{"/*", "*/"}}, quotes: `"`, char: true}
var hashLike = style{line: []string{"#"}, quotes: `"'`}

var styles = map[string]style{
	"py":      {line: []string{"#"}, quotes: `"'`, triple: `"'`},
	"java":    {line: cLike.line, block: cLike.block, quotes: `"`, triple: `"`, char: true},
	"kotlin":  {line: cLike.line, block: cLike.block, quotes: `"`, triple: `"`, char: true},
	"scala":   {line: cLike.line, block: cLike.block, quotes: `"`, triple: `"`, char: true},
	"swift":   {line: cLike.line, block: cLike.block, quotes: `"`, triple: `"`, asIs: '#'},
	"csharp":  {line: cLike.line, block: cLike.block, quotes: `"`, triple: `"`, char: true, asIs: '@'},
	"rust":    {line: cLike.line, block: cLike.block, quotes: `"`, char: true, asIs: 'r', long: true},
	"c":       {line: cLike.line, block: cLike.block, quotes: `"`, char: true, asIs: 'R'},
	"dart":    {line: cLike.line, block: cLike.block, quotes: `"'`, triple: `"'`},
	"ruby":    {line: hashLike.line, block: [][2]string{{"\n=begin", "\n=end"}}, quotes: `"'`, here: true},
	"elixir":  {line: hashLike.line, quotes: `"`, triple: `"`},
	"shell":   {line: hashLike.line, quotes: `"'`, here: true},
	"lua":     {line: []string{"--"}, block: [][2]string{{"--[[", "]]"}}, quotes: `"'`},
	"proto":   cLike,
	"graphql": {line: hashLike.line, quotes: `"`, triple: `"`},
	"css":     {line: []string{"//"}, block: cLike.block, quotes: `"'`},
}

// blankFor is blank for the languages in styles: code has comments replaced by
// spaces, bare has strings replaced as well. Length and line breaks stay.
func blankFor(src string, st style) (code, bare string) {
	c, b := []byte(src), []byte(src)
	wipe := func(buf []byte, i, j int) {
		for ; i < j && i < len(buf); i++ {
			if buf[i] != '\n' {
				buf[i] = ' '
			}
		}
	}
	n := len(src)
	var start [256]bool // characters that can begin a comment or string
	for _, l := range st.line {
		start[l[0]] = true
	}
	for _, p := range st.block {
		start[p[0][0]] = true
	}
	for i := 0; i < len(st.quotes); i++ {
		start[st.quotes[i]] = true
	}
	if st.char {
		start['\''] = true
	}
	if st.here {
		start['<'], start['\n'] = true, true
	}
	here, failed := 0, 0 // end of the texts that the current line announces; characters read in search of an end
next:
	for i := 0; i < n; {
		ch := src[i]
		if !start[ch] {
			i++
			continue
		}
		if ch == '\n' && i < here {
			i = here
			continue
		}
		if ch == '<' && strings.HasPrefix(src[i:], "<<") && failed <= 4*n {
			from := max(here, lineEnd(src, i))
			if to := hereEnd(src, i, from); to > 0 {
				wipe(b, from, to)
				here = to
			} else {
				failed += n - from
			}
			i += 2
			continue
		}
		for _, p := range st.block {
			if strings.HasPrefix(src[i:], p[0]) {
				j := n
				if k := strings.Index(src[i+len(p[0]):], p[1]); k >= 0 {
					j = i + len(p[0]) + k + len(p[1])
				}
				wipe(c, i, j)
				wipe(b, i, j)
				i = j
				continue next
			}
		}
		for _, l := range st.line {
			if strings.HasPrefix(src[i:], l) && !(l == "//" && i > 0 && src[i-1] == ':') && !(l == "#" && i > 0 && (src[i-1] == '$' || src[i-1] == '{')) {
				j := lineEnd(src, i)
				wipe(c, i, j)
				wipe(b, i, j)
				i = j
				continue next
			}
		}
		if st.char && ch == '\'' { // 'x', '\n' or '\u{1F600}', but not a Rust lifetime
			j := i + 1
			if j < n && src[j] == '\\' {
				j++
			}
			for k := j; k < min(n, j+12) && src[k] != '\n'; k++ {
				if k > i+1 && src[k] == '\'' && (k > j || src[j-1] == '\\') {
					if src[i+1] == '\\' || k-i <= 5 {
						wipe(b, i+1, k)
						i = k + 1
						continue next
					}
					break
				}
			}
			i++
			continue
		}
		if strings.IndexByte(st.quotes, ch) < 0 {
			i++
			continue
		}
		if q := src[i : i+1]; strings.IndexByte(st.triple, ch) >= 0 && strings.HasPrefix(src[i:], q+q+q) {
			j := n
			if k := strings.Index(src[i+3:], q+q+q); k >= 0 {
				j = i + 3 + k + 3
			}
			wipe(b, i, j)
			i = j
			continue
		}
		if st.asIs != 0 {
			if j := asIsEnd(src, i, st.asIs); j > 0 {
				wipe(b, i, j)
				i = j
				continue
			}
		}
		j := i + 1
		for j < n && src[j] != ch && src[j] != '\n' {
			if src[j] == '\\' && j+1 < n && src[j+1] != '\n' {
				j++
			}
			j++
		}
		if k := j; st.long && j < n && src[j] == '\n' && failed <= 4*n {
			for k < n && src[k] != ch {
				if src[k] == '\\' {
					k++
				}
				k++
			}
			if k < n {
				j = k
			} else {
				failed += n - j
			}
		}
		wipe(b, i+1, j)
		i = min(j+1, n)
		if j < n && src[j] == '\n' {
			i = j
		}
	}
	return frozen(c), frozen(b)
}
