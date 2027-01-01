package extract

import (
	"strings"
	"unsafe"
)

// blank returns two copies of src with the same length and line breaks:
// code has comments replaced by spaces, bare has string contents replaced as well.
func blank(src string, php bool) (code, bare string) {
	c, b := []byte(src), []byte(src)
	wipe := func(buf []byte, i, j int) {
		for ; i < j && i < len(buf); i++ {
			if buf[i] != '\n' {
				buf[i] = ' '
			}
		}
	}
	n := len(src)
	type tpl struct{ depth, from int }
	var stack []tpl   // open template literals with an active ${ }
	i, failed := 0, 0 // characters read in search of the end of a regex that has none
	if php {
		i = phpOpen(src, 0)
		wipe(b, 0, i)
	}
	var prev byte                 // last significant byte, to tell a regex from a division
	template := func(i int) int { // i is just after ` or the closing } of ${ }
		for i < n {
			switch src[i] {
			case '\\':
				wipe(b, i, i+2)
				i += 2
				continue
			case '`':
				return i + 1
			case '$':
				if i+1 < n && src[i+1] == '{' {
					stack = append(stack, tpl{0, i})
					return i + 2
				}
			}
			wipe(b, i, i+1)
			i++
		}
		return n
	}
	for i < n {
		ch := src[i]
		switch {
		case ch == '/' && i+1 < n && src[i+1] == '*':
			j := strings.Index(src[i+2:], "*/")
			if j < 0 {
				j = n
			} else {
				j += i + 4
			}
			wipe(c, i, j)
			wipe(b, i, j)
			i = min(j, n)
			continue
		case ch == '/' && i+1 < n && src[i+1] == '/' && (i == 0 || src[i-1] != ':'), php && ch == '#' && !(i+1 < n && src[i+1] == '['):
			j := lineEnd(src, i)
			if php {
				if k := strings.Index(src[i:j], "?>"); k >= 0 {
					j = i + k
				}
			}
			wipe(c, i, j)
			wipe(b, i, j)
			i = j
			continue
		case php && ch == '?' && i+1 < n && src[i+1] == '>':
			j := phpOpen(src, i+2)
			wipe(b, i, j)
			i = j
			continue
		case php && ch == '<' && strings.HasPrefix(src[i:], "<<<"):
			if j := heredoc(src, i); j > 0 {
				wipe(b, i, j)
				i = j
				prev = '\''
				continue
			}
		case ch == '\'' || ch == '"':
			j := i + 1
			for j < n && src[j] != ch {
				if src[j] == '\\' {
					j++
				} else if src[j] == '\n' && !php {
					break
				}
				j++
			}
			wipe(b, i+1, j)
			i = min(j+1, n)
			prev = ch
			continue
		case !php && ch == '`':
			i = template(i + 1)
			prev = ch
			continue
		case !php && ch == '/' && failed <= 4*n && regexCanStart(src, i, prev):
			j, ok := regexEnd(src, i)
			if ok {
				wipe(b, i+1, j-1)
				i = j
				prev = '/'
				continue
			}
			failed += j - i
		case !php && len(stack) > 0 && ch == '{':
			stack[len(stack)-1].depth++
		case !php && len(stack) > 0 && ch == '}':
			t := &stack[len(stack)-1]
			if t.depth == 0 {
				if stack = stack[:len(stack)-1]; len(stack) == 0 {
					wipe(b, t.from, i+1) // text and code at the left edge are no statements
				}
				i = template(i + 1)
				prev = '`'
				continue
			}
			t.depth--
		}
		if ch > ' ' {
			prev = ch
		}
		i++
	}
	return frozen(c), frozen(b)
}

// frozen returns b as a string without a copy. Nobody may change b afterwards.
func frozen(b []byte) string { return unsafe.String(unsafe.SliceData(b), len(b)) }

func lineEnd(s string, i int) int {
	if j := strings.IndexByte(s[i:], '\n'); j >= 0 {
		return i + j
	}
	return len(s)
}

// phpOpen returns the position after the next "<?php" or "<?=" tag.
func phpOpen(s string, i int) int {
	j := strings.Index(s[min(i, len(s)):], "<?")
	if j < 0 {
		return len(s)
	}
	i += j + 2
	if strings.HasPrefix(s[i:], "php") {
		return i + 3
	}
	return min(i+1, len(s))
}

func heredoc(s string, i int) int {
	j := i + 3
	for j < len(s) && (s[j] == ' ' || s[j] == '"' || s[j] == '\'') {
		j++
	}
	k := j
	for k < len(s) && word(s[k]) {
		k++
	}
	if k == j {
		return 0
	}
	id := s[j:k]
	for p := lineEnd(s, k); p < len(s); {
		p++
		q := p
		for q < len(s) && (s[q] == ' ' || s[q] == '\t') {
			q++
		}
		if strings.HasPrefix(s[q:], id) && (q+len(id) == len(s) || !word(s[q+len(id)])) {
			return q + len(id)
		}
		p = lineEnd(s, p)
	}
	return len(s)
}

func word(c byte) bool { return wordChar[c] }

var wordChar = func() (t [256]bool) {
	for c := range t {
		t[c] = c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
	}
	return t
}()

func regexCanStart(s string, i int, prev byte) bool {
	if i+1 < len(s) && (s[i+1] == '>' || s[i+1] == ' ') {
		return false
	}
	if prev == 0 || strings.IndexByte("(,=:[!&|?{};+*%~^", prev) >= 0 {
		return true
	}
	return strings.HasSuffix(strings.TrimRight(s[max(0, i-8):i], " "), "return")
}

// regexEnd returns the position after a regex, or where the search for its end stopped.
func regexEnd(s string, i int) (int, bool) {
	class := false
	j := i + 1
	for ; j < len(s) && s[j] != '\n'; j++ {
		switch s[j] {
		case '\\':
			j++
		case '[':
			class = true
		case ']':
			class = false
		case '/':
			if !class {
				return j + 1, true
			}
		}
	}
	return j, false
}
