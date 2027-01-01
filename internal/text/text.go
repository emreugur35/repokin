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

// issued matches credentials by the prefix that their issuer gives them, so that a
// leaked one can be found.
var issued = regexp.MustCompile(`\b(?:(?:sk|pk|rk)[-_][\w\-]{16,}|gh[pousr]_[\w.\-]{20,}|github_pat_\w{20,}|gl(?:pat|dt|rt|cbt|ptt|ft|oas|soat|imt|agent|ffct)-[\w.\-]{16,}|xox[a-z][-.][\w.\-]{10,}|xapp-[\w\-]{10,}` +
	`|A(?:KIA|SIA|BIA|CCA)[0-9A-Z]{16}|(?:npm|hf|r8)_[A-Za-z0-9]{30,}|SG\.[\w\-]{16,}\.[\w\-]{16,}|ya29\.[\w\-]{20,}|AIza[\w\-]{30,}|AQ\.[\w\-]{30,}|GOCSPX-[\w\-]{20,}|1//0[\w\-]{20,}` +
	`|(?:do[opr]_v1|shp(?:at|ss|ca|pa)|cf(?:k|ut|at|ast|oat)|dckr_[op]at|sntry[su]|sbp|sb_secret|pscale_[a-z]+|lsv2_[a-z]+|lin_[a-z]+|rubygems|whsec|bkua|figd|gsk|glsa|glc|ntn)_[\w=\-]{20,}` +
	`|(?:pypi|pul|pplx|xai|tskey|xkeysib|sq0[a-z]{3}|PMAK|NRAK|HRKU)-[\w\-]{20,}|(?:key-|dapi|SK)[0-9a-f]{32}|[0-9a-f]{32}-us\d{1,2}|hv[bsr]\.[\w\-]{20,}|pat[A-Za-z0-9]{14}\.[0-9a-f]{64}|\d{8,10}:AA[\w\-]{30,}|[\w~.]{3}\dQ~[\w~.\-]{30,}|AGE-SECRET-KEY-1[0-9A-Z]{50,}|eyJ[\w\-]{10,}\.[\w\-]{10,}(?:\.[\w\-]*)?)`)

// secrets holds other known forms, each with a text that it contains.
var secrets = []struct {
	has string
	*regexp.Regexp
}{
	{"PRIVATE KEY-----", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?(?:-----END [A-Z ]*PRIVATE KEY-----|$)`)},
	{"$", regexp.MustCompile(`\$(?:2[abxy]|apr1|[156]|argon2id?)\$[\w./$=,+]{20,}`)}, // the hash of a password
	{"https://", regexp.MustCompile(`https://(?:hooks\.slack\.com/(?:services|workflows|triggers)|(?:\w+\.)?discord(?:app)?\.com/api/webhooks|hooks\.zapier\.com/hooks/catch|\w+\.webhook\.office\.com/webhookb2)/[\w/@\-]{12,}`)},
	{" ", regexp.MustCompile(`(?i)\b(?:bearer|basic)\s+[A-Za-z0-9._~+/\-]{16,}=*`)},
}
var urlCred = regexp.MustCompile(`(://(?:[^/\s:@]*:)?)([^@\s/]+(?:@[^\s/"'` + "`" + `<>]+)?)@`)

// Names that hold a credential, and names behind which one is likely.
const (
	sure   = `password|passwd|pwd|passwort|contraseña|senha|parola|şifre|sifre|secret|token|api[_\-]?key`
	likely = `\bpass|_pass|(?-i:[a-z]Pass)|dbpass|passphrase|passcode|\bpw|_pw|secret_key_base|(?:secret|private|access|encryption|signing|auth|app|account|master|consumer|write)[_\-]?(?:access[_\-]?)?key`
	sign   = `["'` + "`" + `*\])\\]*\s*(?:=>|:=|[:=])\s*["'` + "`" + `*\\]*\s*)`
)

var (
	assigned = regexp.MustCompile(`(?i)([\w\-]*(?:` + sure + `)` + sign + `([^\s"'` + "`" + `,;*|]{6,})`)
	written  = regexp.MustCompile(`(?i)([\w\-]*(?:` + sure + `)` + sign + `([^\s"'` + "`" + `]{6,})`) // in a document, where a comma can be a part of it
	maybe    = regexp.MustCompile(`(?i)([\w\-.]*(?:` + likely + `)` + sign + `([^\s"'` + "`" + `]{8,})`)
)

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

// An expression such as $request->input(, config( or a type name, not a value.
var expression = regexp.MustCompile(`^(?:[$!([{&:]|new$|[A-Za-z_]\w*(?:\(|\.[A-Za-z_(]|->|::|\[|\?|<|\{(?:[A-Za-z}]|$))|[A-Za-z_]+[)\]}>]*:?$` +
	`|[@^][A-Za-z_]+(?:[.)\]}]|$)|String!|\.[A-Za-z_]*\(|%[A-Za-z_.]*\{|~[a-z][(\[{|/]|\.\$|<&?[A-Za-z_]+(?:[<>]|$))`)

// The same where the value may also be written without quotes, as in a document:
// only what can hardly be a credential.
var code = regexp.MustCompile(`^(?:(?i:string|str|bool|boolean|symbol|number|null|nil|none|undefined|return|raise|throw)[^\w]*$|\(?(?:[A-Za-z_]{3,}|[a-z]\.)[\w.:?]*[(\[][A-Za-z_()\[\]{}:?>.]*$` +
	`|(?:\w+(?:\.|->|::|\?\.))+\w*(?i:secret|key|token|password)[!?)\]}]*$|[A-Za-z]*[tT]oken[!?)\]}]*$|(?i:password|secret)[!?)\]}]+$)`)

// Names and placeholders that stand where a credential could be: validation rules,
// casts, form fields, addresses and values that are put in later.
var (
	rule = regexp.MustCompile(`^(?i:required|nullable|sometimes|string|hashed|encrypted|confirmed|pass|password|oauth2|argon2|base64:` +
		`|_?(?:(?:your|new|old|current|confirm|set|reset|access|refresh|id|csrf|session|client|auth|api|private|user|credentials?)[-_])+(?:password|token|secret|key)[12]?` +
		`|(?-i:(?:[A-Z][A-Z0-9]*[_\-])*(?:SECRET|KEY|TOKEN|PASSWORD|FILE|ENDPOINT)[!?)\]}]*)` +
		`|https?://[\w.\-/{}$:]+|[#.]{0,2}(?:/[A-Za-z_.\-]+)+/?|[+.][A-Za-z_.()\[\]]+[+(]|\.\$[A-Za-z_()\[\]>\-]+)$`)
	hole = regexp.MustCompile(`[#$]\{[^{}:\-]*(?:\}|$)|\$\([^)]*(?:\)|$)|\$[A-Z_]{3,}\b|^\{[A-Za-z_\-]*(?:\.[\w.\-]+|(?i:secret|token|key|password))\}|%[sdqv]\b|^%env\(.*|^</?[A-Za-z][A-Za-z \-]*(?:>|$)|^%\}.*`)
)

// harmless reports whether a value is no credential but a name or an expression.
func harmless(v string) bool {
	rest := hole.ReplaceAllString(v, "")
	return rule.MatchString(v) || rest != v && (len(rest) < 6 || rule.MatchString("https://x"+rest))
}

// A string given to a name that holds a secret, in any language:
// password := "x", apiKey: string = "x", SECRET_KEY = "x", define('AUTH_KEY', 'x'),
// secret = env.SECRET || "x", key := []byte("x"), password == "x".
var (
	literal   = regexp.MustCompile(secretName + valueText)
	fallback  = regexp.MustCompile(secretName + `[^;\n]{0,80}?(?:` + instead + `)` + valueText)
	otherwise = regexp.MustCompile(instead)
)

const (
	instead    = `\|\||\?\?|\bor\b|\[\]byte\(|\bfrom\(`
	secretName = `(?i)([\w\-.]*(?:password|passwd|pwd|_pass|(?-i:[a-z]Pass)|passphrase|parola|secret|token|credential|(?:api|access|auth|private|signing|encryption|master|consumer)[_\-]?key)([\w\-]*)["'` + "`" + `\])]*\s*:??\s*(?:&'static )?([\w.&*\[\]<>?| ]{0,30}?)\s*(:=|=>|[=!]==?|=|:|,|\(|\|\||\?\?)\s*`
	valueText  = `[\s(]*(?:[brfu@$]{1,2})?["'` + "`" + `])([^"'` + "`" + `\s$<>{}](?:[^"'` + "`" + `\n$<>{}]{4,}[^"'` + "`" + `\s$<>{}]))(["'` + "`" + `])`
)

// Names, words and paths, which say nothing on their own.
var plain = regexp.MustCompile(`^(?::?[A-Za-z]+(?:[_\-. :|][A-Za-z]+)*|[a-z_]*password[12]|[\w.\-\[\]=]*[/\\\[\]=][^+]*)$`)

// phrase reports whether several words are a pass phrase, and not a text for the
// user such as "Enter your password".
func phrase(v string) bool {
	return !message.MatchString(v) && (charKind(v[0]) != 3 || strings.ContainsAny(v, "0123456789"))
}

var message = regexp.MustCompile(`(?i)\b(?:password|token|secret|key|please|enter|your|must|is|are|not|required|invalid|for|the|with)\b`)

// What stands before a credential without a sign: a header, a flag, a tag, PASSWORD 'x'.
var header = regexp.MustCompile(`(?i)(\b(?:bearer|basic|requirepass)\s+|\bauthorization["']?\]?\s*[:,=]\s*["']?(?:token\s+)?|<[\w:.\-]*(?:password|token|secret|key)>|\bmysql\w*\b[^|]{0,60}?\s-p["']?|(?:^|\s)(?:-u|--user)[\s=]*["']?[\w.\-@]+:|(?:^|\s)--[\w\-]*(?:password|token|secret|key)\s+["']?|\b[\w\-]*(?:password|token|secret|key|identified by)\s+["']|\b(?:login|sshpass)\b.{0,60}?\s-p\s*["']?|\b(?:password|passwort|passphrase|token|secret|key) is:? [` + "`" + `"'*]+)([^\s"'` + "`" + `<>$(){}\[\],;|]{8,})`)

// maskLiterals hides string values that are given to such a name.
func maskLiterals(s string) string {
	for _, r := range [...]*regexp.Regexp{literal, fallback} { // in this order, or the fallback would be hidden in place of the value
		if !strings.ContainsAny(s, "\"'`") || r == fallback && !otherwise.MatchString(s) {
			continue
		}
		s = r.ReplaceAllStringFunc(s, func(m string) string {
			g := r.FindStringSubmatch(m)
			name, between, sign, v := g[2], g[3], g[4], g[5]
			assigned := name == "" && strings.Trim(sign, ",(!|?") == sign && !strings.HasPrefix(sign, "==")
			if strings.Contains(v, " ") && (!assigned || strings.TrimSpace(between) != "" || !phrase(v)) {
				return m
			}
			if first, _, _ := strings.Cut(v, "|"); harmless(first) || !assigned && plain.MatchString(v) {
				return m
			}
			return g[1] + "[masked]" + g[6]
		})
	}
	if !strings.ContainsAny(s, "0123456789") {
		return s
	}
	return header.ReplaceAllStringFunc(s, func(m string) string {
		if g := header.FindStringSubmatch(m); strings.ContainsAny(g[2], "0123456789") && !harmless(g[2]) && !strings.HasPrefix(strings.TrimLeft(g[2], "~."), "/") {
			return g[1] + "[masked]"
		}
		return m
	})
}

// Mask hides values that look like credentials. Every text that leaves the
// program passes through it.
func Mask(s string) string { return mask(s, written, code) }

// MaskCode is Mask for lines of a programming language, where a value without
// quotes is an expression, such as $token = $request->input('token').
func MaskCode(s string) string { return mask(s, assigned, expression) }

func mask(s string, set, expr *regexp.Regexp) string {
	s = Visible(s)
	named := speaks(s) >= 0
	for _, r := range secrets {
		if strings.Contains(s, r.has) && (named || r.has != " ") {
			s = r.ReplaceAllString(s, "[masked]")
		}
	}
	s = maskWords(s, named)
	if strings.Contains(s, "://") {
		s = urlCred.ReplaceAllStringFunc(s, func(m string) string {
			if g := urlCred.FindStringSubmatch(m); !harmless(g[2]) && (len(g[1]) > 3 || len(g[2]) >= 16 && mixed(g[2])) {
				return g[1] + "[masked]@"
			}
			return m
		})
	}
	at := speaks(s)
	if at < 0 {
		return s
	}
	at = max(0, strings.LastIndexAny(s[:at], " \t\n"))
	before, s := s[:at], maskLiterals(s[at:])
	if !strings.ContainsAny(s, ":=") {
		return before + s
	}
	for _, r := range [...]*regexp.Regexp{maybe, set} {
		s = r.ReplaceAllStringFunc(s, func(m string) string {
			g := r.FindStringSubmatch(m)
			name := strings.TrimSpace(g[1])
			quoted := strings.ContainsAny(name[len(name)-1:], "\"'`")
			v := strings.TrimRight(g[2], ",;\\")
			switch {
			case strings.HasPrefix(v, "[masked]"), harmless(v), !quoted && expr.MatchString(v) && !strings.Contains(v, ":-"):
				return m
			case r == maybe && !quoted && !mixed(v):
				return m
			}
			return g[1] + "[masked]" + g[2][len(v):]
		})
	}
	return before + s
}

var hints [256][]string // by their first byte

func init() {
	for _, n := range strings.Fields("pass pwd pw parola senha secret salt sifre şifre token key auth credential contrase identified bearer basic login mysql curl jwt hmac cookie -u") {
		hints[n[0]] = append(hints[n[0]], n)
	}
}

// speaks returns where a text begins to speak of a credential, or -1. Few lines do,
// and the patterns are slow.
func speaks(s string) int {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		for _, n := range hints[c] {
			if len(n) <= len(s)-i && strings.EqualFold(s[i:i+len(n)], n) {
				return i
			}
		}
	}
	return -1
}

// charKind is 1 for a digit, 2 for a small letter, 3 for a capital and 0 otherwise.
func charKind(c byte) int {
	switch {
	case '0' <= c && c <= '9':
		return 1
	case 'a' <= c && c <= 'z':
		return 2
	case 'A' <= c && c <= 'Z':
		return 3
	}
	return 0
}

// mixed reports whether a value has letters and at least two digits.
func mixed(v string) bool {
	var n [4]int
	for i := 0; i < len(v); i++ {
		n[charKind(v[i])]++
	}
	return n[1] > 1 && n[2]+n[3] > 0
}

// random reports whether a word looks drawn by lot: it goes from small letters to
// capitals and digits and back too often for a name.
func random(w string, size int) bool {
	var n [4]int
	turns, last := 0, 0
	for i := 0; i < len(w); i++ {
		c := charKind(w[i])
		n[c]++
		if c != 0 && last != 0 && c != last {
			turns++
		}
		last = c
	}
	letters := n[1] + n[2] + n[3]
	return letters >= size && n[1] > 1 && n[1]*2 < letters && n[2] > 0 && n[3] > 0 && turns*2 >= letters-1 && n[0]*8 <= len(w)
}

// maskWords hides the words that are issued or random. They are shorter where the
// line speaks of a credential. Only words that are long enough and hold a digit or a
// capital are looked at, which also keeps class names such as sk-cube-grid-animation.
func maskWords(s string, named bool) string {
	size := 24
	if named {
		size = 16
	}
	picture := strings.Contains(s, ";base64,")
	var out []byte
	from := 0
	for i := 0; i < len(s); i++ {
		a, odd := i, false
		for i < len(s) && (charKind(s[i]) != 0 || strings.IndexByte("_-./+:=~", s[i]) >= 0) {
			odd = odd || charKind(s[i])&1 == 1
			i++
		}
		if i-a < 15 || !odd {
			continue
		}
		w := issued.ReplaceAllString(s[a:i], "[masked]")
		if !picture && (i == len(s) || s[i] != '(') { // a function is no secret
			w = word.ReplaceAllStringFunc(w, func(w string) string {
				switch {
				case strings.HasPrefix(w, "sha") && charKind(w[3]) == 1: // the checksum of a script
					return w
				case random(w, 36) && !name.MatchString(w):
					return "[masked]"
				}
				return part.ReplaceAllStringFunc(w, func(w string) string {
					if random(w, size) && !name.MatchString(w) {
						return "[masked]"
					}
					return w
				})
			})
		}
		if w != s[a:i] {
			out, from = append(append(out, s[from:a]...), w...), i
		}
	}
	if from == 0 {
		return s
	}
	return string(append(out, s[from:]...))
}

var (
	word = regexp.MustCompile(`[\w+/\-]{16,}`)
	part = regexp.MustCompile(`[\w\-]{16,}`)            // of base64, or of a path
	name = regexp.MustCompile(`^(?:[tT]est|[bB]ase64)`) // in which digits are usual
)

var (
	// A name that holds a secret and a value without quotes, as in .env.example or a compose file.
	setting = regexp.MustCompile(`(?im)^([^\w\n]*(?:export\s+)?[\w.\-]*(?:pass|pwd|secret|token|credential|salt|dsn|(?:api|private|access|auth|app|account|encryption|signing|master|license|storage)[_.\-]?key|(?-i:[A-Z0-9]_KEY))[\w.\-]*["']?\s*[:=]\s*["']?)([^\s"'${}<>%]{8,})`)
	// The same as an XML element or as two attributes.
	element   = regexp.MustCompile(`(?i)(<[\w.:\-]*(?:password|passphrase|secret|token|key)(?:\s[^<>]*)?>\s*)([^<>${}\s]{6,})`)
	attribute = regexp.MustCompile(`(?i)((?:key|name)="[\w.:\-]*(?:password|pwd|secret|token|key)"(?:\s+(?:\w+="[^"]*"\s+)*value="|>))([^"<${}]{6,})`)
	pass      = regexp.MustCompile(`(?i)pass(?:word|phrase)`)
)

// MaskConf is Mask for settings, which give values in more ways than documents.
func MaskConf(s string) string {
	s = Mask(s)
	s = element.ReplaceAllStringFunc(s, func(m string) string { return keepWords(element, m) })
	s = attribute.ReplaceAllStringFunc(s, func(m string) string { return keepWords(attribute, m) })
	return setting.ReplaceAllStringFunc(s, func(m string) string { return keepWords(setting, m) })
}

// keepWords hides the value of a match unless it is made of plain words, as in "cache-key: modules".
func keepWords(r *regexp.Regexp, m string) string {
	if g := r.FindStringSubmatch(m); strings.ContainsAny(g[2], "0123456789") || pass.MatchString(g[1]) {
		return g[1] + "[masked]"
	}
	return m
}
