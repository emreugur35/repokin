// Package text holds the tokenizer and the output filters shared by all other packages.
package text

import (
	"regexp"
	"strings"
	"unicode"
)

var stop = set("a an the and or of to in for on with by is are be it its at as from that this one who whoever what how why when where whether not no so can may per each into than then their there they user users page pages also only used uses use app laravel new add get set")

func set(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// IsStop reports whether a stemmed word carries no search value.
func IsStop(w string) bool { return stop[w] }

// Stem returns the form under which a lower-case word is indexed.
func Stem(w string) string {
	switch {
	case len(w) > 4 && strings.HasSuffix(w, "ies"):
		return w[:len(w)-3] + "y"
	case len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss"):
		return w[:len(w)-1]
	}
	return w
}

var folder = strings.NewReplacer("ı", "i", "İ", "i", "ş", "s", "Ş", "s", "ğ", "g", "Ğ", "g", "ü", "u", "Ü", "u", "ö", "o", "Ö", "o", "ç", "c", "Ç", "c")

// Split breaks identifiers and prose into lower-case, lightly stemmed words:
// "routeUsageState" gives route, usage, state.
func Split(s string) []string {
	var out []string
	EachWord(s, func(w string) { out = append(out, w) })
	return out
}

// EachWord calls f for every word that Split would return.
func EachWord(s string, f func(string)) {
	pieces(s, func(w string) { f(Stem(strings.ToLower(w))) })
}

// Counter counts words. It remembers every spelling it has seen, so that a word
// is turned to its indexed form once and not for each file that holds it.
type Counter struct {
	longest int              // longer words are left out
	known   map[string]int32 // spelling to its place in words
	form    map[string]int32 // the same for the indexed form
	words   []string
	n       []int // how often each word is in the current text
}

// NewCounter returns a counter for words up to the given length.
func NewCounter(longest int) *Counter {
	return &Counter{longest: longest, known: map[string]int32{}, form: map[string]int32{}}
}

// Len is the number of spellings that the counter remembers.
func (c *Counter) Len() int { return len(c.known) }

// Count returns how often each word of EachWord is in s. The result holds no part of s.
func (c *Counter) Count(s string) map[string]int {
	var found []int32
	pieces(s, func(w string) {
		k, ok := c.known[w]
		if !ok {
			form := Stem(strings.ToLower(w))
			if len(form) > c.longest {
				return // not remembered, as most of these are keys and data
			}
			if k, ok = c.form[form]; !ok {
				k, form = int32(len(c.words)), strings.Clone(form)
				c.words, c.n, c.form[form] = append(c.words, form), append(c.n, 0), k
			}
			c.known[strings.Clone(w)] = k
		}
		if c.n[k]++; c.n[k] == 1 {
			found = append(found, k)
		}
	})
	out := make(map[string]int, len(found))
	for _, k := range found {
		out[c.words[k]], c.n[k] = c.n[k], 0
	}
	return out
}

// What a byte is in a word. Other scripts need a closer look.
const (
	lower = iota + 1
	upper
	digit
	script
)

var class = func() (t [256]byte) {
	for c := range t {
		switch {
		case c >= 0x80:
			t[c] = script
		case c >= 'a' && c <= 'z':
			t[c] = lower
		case c >= 'A' && c <= 'Z':
			t[c] = upper
		case c >= '0' && c <= '9':
			t[c] = digit
		}
	}
	return t
}()

// pieces calls f for every word of at least two letters as it is written:
// "routeUsageState" gives route, Usage, State.
func pieces(s string, f func(string)) {
	for i := 0; i < len(s); {
		if class[s[i]] == 0 {
			i++
			continue
		}
		from, prev := i, class[s[i]]
		other := prev == script
		for i++; i < len(s); i++ {
			c := class[s[i]]
			if c == 0 {
				break
			}
			other = other || c == script
			if c == upper && !other && (prev != upper || i+1 < len(s) && class[s[i+1]] == lower) {
				if i-from > 1 {
					f(s[from:i])
				}
				from = i
			}
			prev = c
		}
		if other {
			piecesOf([]rune(folder.Replace(s[from:i])), f)
		} else if i-from > 1 {
			f(s[from:i])
		}
	}
}

// piecesOf is pieces for a stretch of text with letters of any script.
func piecesOf(r []rune, f func(string)) {
	start := -1
	emit := func(end int) {
		if start >= 0 && end-start > 1 {
			f(string(r[start:end]))
		}
	}
	for i, c := range r {
		switch {
		case !unicode.IsLetter(c) && !unicode.IsDigit(c):
			emit(i)
			start = -1
		case start < 0:
			start = i
		case unicode.IsUpper(c) && (!unicode.IsUpper(r[i-1]) || i+1 < len(r) && unicode.IsLower(r[i+1])):
			emit(i)
			start = i
		}
	}
	emit(len(r))
}

// Query returns the distinct search words of the given phrases, in order.
func Query(phrases []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range phrases {
		for _, w := range Split(p) {
			if !stop[w] && !seen[w] {
				seen[w] = true
				out = append(out, w)
			}
		}
	}
	return out
}

// Tokens estimates the model tokens of s. Paths and code run denser than prose,
// so it counts 3.5 characters per token instead of the usual 4.
func Tokens(s string) int { return (len(s)*2 + 6) / 7 }

var secrets = []*regexp.Regexp{
	regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?(?:-----END [A-Z ]*PRIVATE KEY-----|$)`),
	regexp.MustCompile(`\b(?:sk|pk|rk)[-_](?:live|test|proj|ant)?[-_]?[A-Za-z0-9_\-]{16,}`),
	regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|glpat-[A-Za-z0-9_\-]{16,}|xox[abprs]-[A-Za-z0-9\-]{10,}|A(?:KIA|SIA)[0-9A-Z]{16}|npm_[A-Za-z0-9]{30,}|hf_[A-Za-z0-9]{30,}|SG\.[\w\-]{16,}\.[\w\-]{16,}|xapp-[\w\-]{10,}|ya29\.[\w\-]{20,}|dop_v1_[a-f0-9]{64}|AIza[0-9A-Za-z_\-]{30,})`),
	regexp.MustCompile(`https://hooks\.slack\.com/(?:services|workflows)/[\w/]{20,}`),
	regexp.MustCompile(`(?i)\b(?:bearer|basic)\s+[A-Za-z0-9._~+/\-]{16,}=*`),
	regexp.MustCompile(`\beyJ[A-Za-z0-9_\-]{10,}\.[A-Za-z0-9_\-]{10,}\.[A-Za-z0-9_\-]*`),
}
var urlCred = regexp.MustCompile(`(://[^/\s:@]+:)[^@\s/]+@`)
var assigned = regexp.MustCompile(`(?i)([\w\-]*(?:password|passwd|pwd|secret|token|api[_\-]?key|parola|şifre|sifre)["'` + "`" + `*]*\s*(?:=>|[:=])\s*["'` + "`" + `*]*\s*)([^\s"'` + "`" + `,;*|]{6,})`)

// quoted finds keys and pass phrases that are given as a string.
var quoted = regexp.MustCompile(`(?i)([\w\-]*(?:secret|private|access|encryption|signing|auth|app)[_\-]?(?:access[_\-]?)?key["']?\]?\s*(?:=>|:=|[:=])\s*["'` + "`" + `]|[\w\-]*(?:_pass|dbpass|passphrase)["']?\]?\s*(?:=>|:=|[:=])\s*["'` + "`" + `])([^\s"'` + "`" + `]{8,})`)

// Visible removes characters that a reader cannot see, such as Unicode tags and
// direction marks. They can carry instructions that nobody notices. The selector
// U+FE0F stays, as it is a part of many emoji.
func Visible(s string) string {
	plain := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x7f || s[i] < ' ' && s[i] != '\n' && s[i] != '\t' {
			plain = false
			break
		}
	}
	if plain {
		return s
	}
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case unicode.IsControl(r), r == 0x00ad, r == 0x061c, r == 0x180e, r == 0xfeff, r == 0x200b, r == 0x200e, r == 0x200f, r >= 0x202a && r <= 0x202e, r >= 0x2060 && r <= 0x206f, r >= 0xfe00 && r <= 0xfe0e, r >= 0xe0000 && r <= 0xe01ef:
			return -1
		}
		return r
	}, s)
}

// Mask hides values that look like credentials. Every text that leaves the
// program passes through it.
func Mask(s string) string {
	s = Visible(s)
	for _, r := range secrets {
		s = r.ReplaceAllString(s, "[masked]")
	}
	s = urlCred.ReplaceAllString(s, "${1}[masked]@")
	s = quoted.ReplaceAllString(s, "${1}[masked]")
	return assigned.ReplaceAllString(s, "${1}[masked]")
}

// An expression such as $request->input(, config( or a type name, not a value.
var expression = regexp.MustCompile(`^(?:[$!([{&:]|new$|[A-Za-z_]\w*(?:\(|\.[A-Za-z_]|->|::|\[|\?|<)|[A-Za-z_]+[)\]}>]*$)`)

// Words that stand next to "password" in validation rules and casts.
var rule = regexp.MustCompile(`^(?:required|nullable|sometimes|string|hashed|encrypted|confirmed|password|current[-_]password|new[-_]password)$`)

// A string given to a name that holds a secret, in any language:
// password := "x", apiKey: string = "x", SECRET_KEY = "x", define('AUTH_KEY', 'x'),
// secret = env.SECRET || "x", key := []byte("x").
var (
	literal  = regexp.MustCompile(secretName + valueText)
	fallback = regexp.MustCompile(secretName + `[^;\n]{0,80}?(?:\|\||\?\?|\bor\b|\[\]byte\()` + valueText)
)

const (
	secretName = `(?i)([\w\-.]*(?:password|passwd|pwd|_pass|(?-i:[a-z]Pass)|passphrase|parola|secret|token|credential|(?:api|access|auth|private|signing|encryption)[_\-]?key)([\w\-]*)["'` + "`" + `\])]*\s*:?[\w.&*\[\]<>?| ]{0,30}?\s*(:=|=>|=|:|,|\()\s*`
	valueText  = `\s*(?:[brfu@]{1,2})?["'` + "`" + `])([^"'` + "`" + `\s$<>{}]{6,})(["'` + "`" + `])`
)

// Names, words and paths, which say nothing on their own.
var plain = regexp.MustCompile(`^(?::?[A-Za-z]+(?:[_\-. :|][A-Za-z]+)*|[\w.\-\[\]=]*[/\\\[\]=][^+]*)$`)
var header = regexp.MustCompile(`(?i)(\b(?:bearer|basic)\s+|\s-u\s*[\w.\-]+:)([\w+/.\-=]{8,})`)

// maskLiterals hides string values that are given to such a name.
func maskLiterals(s string) string {
	for _, r := range [...]*regexp.Regexp{literal, fallback} { // in this order, or the fallback would be hidden in place of the value
		s = r.ReplaceAllStringFunc(s, func(m string) string {
			g := r.FindStringSubmatch(m)
			assigned := g[2] == "" && g[3] != "," && g[3] != "("
			if v, _, _ := strings.Cut(g[4], "|"); rule.MatchString(v) || !assigned && plain.MatchString(g[4]) {
				return m
			}
			return g[1] + "[masked]" + g[5]
		})
	}
	return header.ReplaceAllStringFunc(s, func(m string) string {
		if g := header.FindStringSubmatch(m); strings.ContainsAny(g[2], "0123456789") {
			return g[1] + "[masked]"
		}
		return m
	})
}

// MaskCode is Mask for lines of a programming language. Mask would also hide
// harmless expressions there, such as $token = $request->input('token').
func MaskCode(s string) string {
	s = Visible(s)
	for _, r := range secrets {
		s = r.ReplaceAllString(s, "[masked]")
	}
	s = urlCred.ReplaceAllString(s, "${1}[masked]@")
	s = maskLiterals(quoted.ReplaceAllString(s, "${1}[masked]"))
	return assigned.ReplaceAllStringFunc(s, func(m string) string {
		g := assigned.FindStringSubmatch(m)
		quoted := strings.ContainsAny(strings.TrimSpace(g[1])[len(strings.TrimSpace(g[1]))-1:], "\"'`")
		if quoted && rule.MatchString(g[2]) || !quoted && expression.MatchString(g[2]) {
			return m
		}
		return g[1] + "[masked]"
	})
}
