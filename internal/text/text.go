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
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if !ascii {
		s = folder.Replace(s)
	}
	r := []rune(nil)
	if !ascii {
		r = []rune(s)
	}
	at := func(i int) rune {
		if r != nil {
			return r[i]
		}
		return rune(s[i])
	}
	n := len(s)
	if r != nil {
		n = len(r)
	}
	emit := func(a, b int) {
		if b-a < 2 {
			return
		}
		var w string
		if r != nil {
			w = string(r[a:b])
		} else {
			w = s[a:b]
		}
		f(Stem(strings.ToLower(w)))
	}
	start := -1
	for i := 0; i < n; i++ {
		c := at(i)
		if !unicode.IsLetter(c) && !unicode.IsDigit(c) {
			if start >= 0 {
				emit(start, i)
				start = -1
			}
			continue
		}
		if start < 0 {
			start = i
			continue
		}
		p := at(i - 1)
		up := unicode.IsUpper(c)
		if up && (!unicode.IsUpper(p) || (i+1 < n && unicode.IsLower(at(i+1)))) {
			emit(start, i)
			start = i
		}
	}
	if start >= 0 {
		emit(start, n)
	}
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
