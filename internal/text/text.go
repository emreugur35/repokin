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

func stem(w string) string {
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
		f(stem(strings.ToLower(w)))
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
	regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|glpat-[A-Za-z0-9_\-]{16,}|xox[abprs]-[A-Za-z0-9\-]{10,}|AKIA[0-9A-Z]{16}|AIza[0-9A-Za-z_\-]{30,})`),
	regexp.MustCompile(`\beyJ[A-Za-z0-9_\-]{10,}\.[A-Za-z0-9_\-]{10,}\.[A-Za-z0-9_\-]*`),
}
var urlCred = regexp.MustCompile(`(://[^/\s:@]+:)[^@\s/]+@`)
var assigned = regexp.MustCompile(`(?i)([\w\-]*(?:password|passwd|pwd|secret|token|api[_\-]?key|parola|şifre|sifre)["'` + "`" + `*]*\s*(?:=>|[:=])\s*["'` + "`" + `*]*\s*)([^\s"'` + "`" + `,;*|]{6,})`)

// Mask hides values that look like credentials. Every text that leaves the
// program passes through it.
func Mask(s string) string {
	for _, r := range secrets {
		s = r.ReplaceAllString(s, "[masked]")
	}
	s = urlCred.ReplaceAllString(s, "${1}[masked]@")
	return assigned.ReplaceAllString(s, "${1}[masked]")
}

// An expression such as $request->input(, config( or a type name, not a value.
var expression = regexp.MustCompile(`^(?:[$!([{&]|new$|[A-Za-z_]\w*(?:\(|\.[A-Za-z_]|->|::|\[|\?|<)|[A-Za-z_]+[)\]}>]*$)`)

// Words that stand next to "password" in validation rules and casts.
var rule = regexp.MustCompile(`^(?:required|nullable|sometimes|string|hashed|encrypted|confirmed|password|current[-_]password|new[-_]password)$`)

// A literal given after the name of a secret, as in env('API_KEY', 'value').
var argument = regexp.MustCompile(`(?i)(["'][\w\-.]*(?:password|passwd|pwd|secret|token|api[_\-]?key)[\w\-]*["']\s*,\s*["'])([^"'\s]{6,})(["'])`)

// MaskCode is Mask for PHP and JavaScript lines. Mask would also hide harmless
// expressions there, such as $token = $request->input('token').
func MaskCode(s string) string {
	for _, r := range secrets {
		s = r.ReplaceAllString(s, "[masked]")
	}
	s = urlCred.ReplaceAllString(s, "${1}[masked]@")
	s = argument.ReplaceAllStringFunc(s, func(m string) string {
		g := argument.FindStringSubmatch(m)
		if rule.MatchString(g[2]) {
			return m
		}
		return g[1] + "[masked]" + g[3]
	})
	return assigned.ReplaceAllStringFunc(s, func(m string) string {
		g := assigned.FindStringSubmatch(m)
		quoted := strings.ContainsAny(strings.TrimSpace(g[1])[len(strings.TrimSpace(g[1]))-1:], "\"'`")
		if quoted && rule.MatchString(g[2]) || !quoted && expression.MatchString(g[2]) {
			return m
		}
		return g[1] + "[masked]"
	})
}
