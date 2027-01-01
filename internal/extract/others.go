package extract

import (
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// Languages that share one extractor. A definition is a keyword and a name; the
// languages in methods also define functions without a keyword.
var (
	keywordName = regexp.MustCompile(`^[ \t]*(?:class\s+|struct\s+)?(?:\[\[[^\]\n]*\]\]\s*)?(?:(?:<(?:->|[^>\n])*>|<(?:[^<>\n]|<[^<>\n]*>)*>)\s*)?(?:[\w.]+(?:<[^\n(]*>\??|\?)\.)?((?:self\.)?[A-Za-z_$][\w.:$]*[?!]?|` + "`[^`\n]+`)")
	operator    = regexp.MustCompile(`^[ \t]+(?:self\.)?(\[\]=?|[+\-*/%<>=!~^&|]+@?)`) // def <=>(other)
	methodSym   = regexp.MustCompile(`^([ \t]*)(?:@\w+(?:\([^)\n]*\))?[ \t]+)*(?:extern[ \t]+"[ \t]*"[ \t]+)?(?:(?:[\w.:<>\[\],?&*~@$]|<\([^()\n]*\))+[ \t*&]+)*?((?:[\w.:$]+(?:<[^()\n]*>)?(?:::|\.))?(?:operator[ \t]*(?:\(\)|[^\s\w()]{1,3})|[~A-Za-z_$][\w:~$]*))[ \t]*(?:<[^>\n]*>|<(?:[^<>(\n]|<[^<>(\n]*>)*>|\n[ \t]*)?\(`)
	constSym    = regexp.MustCompile(`^[ \t]*(?:#[ \t]*define[ \t]+|(?:[\w<>\[\].]+[ \t]+)*?)([A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+)\b[ \t]*(?:[:=]|(?m:$)|[ \t]["\d(])`)
	rubyConst   = regexp.MustCompile(`^[ \t]*([A-Z]\w*)[ \t]*(?:\|\|)?=(?:[^=~>]|$)`)
	typedefSym  = regexp.MustCompile(`(?m)^[ \t]*typedef[ \t]+(?:struct|union|enum)[ \t]*(?:\w+[ \t]*)?(?:\n[ \t]*)?\{`)
	typedefName = regexp.MustCompile(`^\}\s*(\w+)\s*;`)
	valueSym    = regexp.MustCompile(`^[ \t]*(?:\w+[ \t]+)*?(?:const|constexpr|static[ \t]+final|static[ \t]+readonly)[ \t]+(?:[\w.:<>\[\],?*&]+[ \t*&]+)+?(\w+)[ \t]*(?:\[[^\]\n]*\][ \t]*)*[={;]`)
	propertySym = regexp.MustCompile(`^[ \t]*(?:(?:public|private|protected|internal|static|override|virtual|sealed|new|readonly|partial|required|unsafe)[ \t]+)+[\w.]+(?:<[^=;{}\n]*>)?(?:\[[, ]*\])*\??[ \t]+(\w+)\s*(?:=>|\{)`)

	jvmPackage = regexp.MustCompile(`(?m)^\s*package\s+([\w.]+)`)
	jvmImport  = regexp.MustCompile(`(?m)^\s*import\s+(?:static\s+)?([\w.]+(?:\.[*_]|\.\{[^}]*\})?)`)
	csSpace    = regexp.MustCompile(`(?m)^\s*namespace\s+([\w.]+)`)
	csUsing    = regexp.MustCompile(`(?m)^\s*(?:global\s+)?using\s+(static\s+)?(?:\w+\s*=\s*)?([\w.]+)\s*;`)
	cInclude   = regexp.MustCompile(`(?m)^[ \t]*#[ \t]*(?:include|import)[ \t]*[<"]([^>"\n]+)[>"]`)
	rustUse    = regexp.MustCompile(`(?m)^\s*(?:pub(?:\([a-z: ]+\))?\s+)?use\s+([^;]+);`)
	rustMod    = regexp.MustCompile(`(?m)^\s*(?:pub(?:\([a-z: ]+\))?\s+)?mod\s+(\w+)\s*;`)
	rustBody   = regexp.MustCompile(`(?m)^[ \t]*(?:pub(?:\([a-z: ]+\))?\s+)?mod\s+\w+\s*\{`)
	rustPath   = regexp.MustCompile(`\b(?:crate|super|self)(?:::\w+)+`)
	rubyReq    = regexp.MustCompile(`(?m)^\s*(require_relative|require|load)\s*\(?\s*["']([\w./\-]+)["']`)
	rubyHas    = regexp.MustCompile(`(?m)^\s*(belongs_to|has_one|has_many|has_and_belongs_to_many)\s+:(\w+)`)
	dartImport = regexp.MustCompile(`(?m)^\s*(?:import|export|part)\s+["']([^"'\n]+)["']`)
	luaRequire = regexp.MustCompile(`\brequire\s*\(?\s*["']([\w./\-]+)["']`)
	shSource   = regexp.MustCompile(`(?m)(?:^|[;&|]|\bthen|\bdo)[ \t]*(?:source|\.|bash|sh|exec)[ \t]+["']?([^\s"';&|]+)`)
	shRun      = regexp.MustCompile(`(?:^|[\s"'/(])((?:[\w\-]+/)*[\w\-]+\.(?:sh|py|js|rb|php|mjs|ts))\b`)
	shFunc     = regexp.MustCompile(`(?m)^([ \t]*)(?:function[ \t]+)?([\w\-:]+)[ \t]*\(\)`)
	cssImport  = regexp.MustCompile(`@(?:import|use|forward)\s+(?:url\(\s*)?["']([^"'\n]+)["']`)
	protoImp   = regexp.MustCompile(`(?m)^\s*import\s+(?:public\s+|weak\s+)?"([^"\n]+)"`)
	tplInclude = regexp.MustCompile(`\{%-?\s*(?:(?:include|extends|import|from|embed|use|static)\s+["']([^"'\n]+)["']|include\s+([\w./\-]+\.\w+))|\{\{-?\s*template\s+"([^"\n]+)"`)
	erbRender  = regexp.MustCompile(`\brender[ (]+(?::?(?:partial|template)(?:\s*=>|:)\s*)?["']([\w./\-]+)["']`)
	springMap  = regexp.MustCompile(`@(Get|Post|Put|Patch|Delete|Request)Mapping\s*(?:\(\s*(?:(?:value|path)\s*=\s*)?\{?\s*"([^"\n]*)")?`)
	tplString  = regexp.MustCompile(`"([\w\-]+(?:/[\w\-]+)+)"`)
	implFor    = regexp.MustCompile(`^[^{;]*?\sfor\s+(?:&?(?:'\w+\s+)?(?:mut\s+)?)?(?:\w+::)*(\w+)`)
	typeBody   = regexp.MustCompile(`^\s*(?:final\s*)?(?::[^;{()]*)?\{`)
	macroName  = regexp.MustCompile(`^(?:[A-Z][A-Z0-9_]*|__\w+|alignas)$`)
	behind     = regexp.MustCompile(`^(?:\s*\((?:[^()\n]|\([^()\n]*\))*\))?\s*([A-Za-z_]\w*)\s*(?:final\s*)?(?::[^;{()]*)?\{`)
	gtest      = regexp.MustCompile(`^\s*\(\s*(\w+)\s*,\s*(\w+)\s*\)`)
	tuple      = regexp.MustCompile(`^\s*\([^()\n]*\)\??\s+(\w+)\s*(?:<[^>\n]*>)?\(`)
)

// own holds what the other patterns miss in one language. The first group names a constant or a type, the
// others a function or a computed property, which counts only when it has more than one line.
var own = map[string]struct {
	keys []string                     // one of them stands on the line
	test func(line, next string) bool // sorts out most of the lines, because the pattern is slow
	re   *regexp.Regexp
}{
	"kotlin": {[]string{"val ", "var "}, func(l, next string) bool {
		return l[0] > ' ' || strings.HasPrefix(strings.TrimLeft(next, " \t"), "get(")
	}, regexp.MustCompile(`^(?:(?:public|internal|private|const|lateinit|actual|expect)\s+)*(?:val|var)\s+(?:<[^>\n]*>\s*)?(?:[\w.]+(?:<[^>\n]*>)?\??\.)?(\w+)|^[ \t]+(?:\w+[ \t]+)*(?:val|var)[ \t]+(?:[^\n:=]*\.)?(\w+)[^=\n]*\n[ \t]*get\(`)},
	"dart": {[]string{"get ", "operator", "const ", "final ", "typedef "}, func(l, _ string) bool {
		return l[0] > ' ' || !strings.HasSuffix(l, ";") && (strings.Contains(l, "get ") || strings.Contains(l, "operator"))
	}, regexp.MustCompile(`^(?:late[ \t]+)?(?:const|final|typedef)[ \t]+(?:[^\n=;(]*[ \t])?([\w$]+)[ \t]*(?:<[^=\n]*>)?[ \t]*=|^[ \t]*(?:[^\n=(]*[ \t])?(?:get[ \t]+([\w$]+)|operator[ \t]*([^\w\s(]+)[ \t]*\()`)},
	"swift": {[]string{"var ", "init", "subscript"}, func(l, _ string) bool {
		return strings.HasSuffix(strings.TrimRight(l, " \t\r"), "{") || strings.Contains(l, "init") && !strings.Contains(l, ".init")
	}, regexp.MustCompile(`^()[ \t]*(?:@?\w+(?:\([^)\n]*\))?[ \t]+)*(?:var[ \t]+(\w+)[ \t]*:[^=\n{]*\{|(init|subscript)[?!]?(?:<[^(\n]*>)?\()`)},
	"rust": {[]string{"const ", "static "}, func(l, _ string) bool {
		l = strings.TrimLeft(l, " \t")
		return strings.HasPrefix(l, "const ") || strings.HasPrefix(l, "static ") || strings.HasPrefix(l, "pub")
	}, regexp.MustCompile(`^[ \t]*(?:pub(?:\([^)\n]*\))?[ \t]+)?(?:const|static)[ \t]+(?:mut[ \t]+)?([A-Z]\w*)[ \t]*:`)},
	"lua": {[]string{"= function", "=function"}, func(_, _ string) bool { return true },
		regexp.MustCompile(`^()[ \t]*(?:local[ \t]+)?([\w.:]+)[ \t]*=[ \t]*function\b`)},
}

// Words that may stand before the keyword of a definition, the keywords, and
// words in front of a bracket that do not name a function.
var (
	modifiers = wordSet("export|public|private|protected|internal|static|async|abstract|final|sealed|open|override|virtual|inline|suspend|operator|infix|tailrec|external|pub|unsafe|const|extern|partial|data|value|case|implicit|lazy|inner|annotation|actual|expect|package|consuming|prefix|postfix|readonly|ref|file|indirect|mutating|nonisolated|convenience|required|fileprivate|local|default|typedef|fun|class|template")
	keywords  = wordSet("func|function|def|defp|defmacro|defmacrop|defdelegate|defguard|defguardp|defimpl|macro|defmodule|defprotocol|class|struct|interface|enum|trait|impl|fn|fun|type|typealias|module|mod|object|protocol|extension|record|mixin|actor|namespace|union|message|service|rpc|input|init")
	notFunc   = wordSet("if|for|while|switch|catch|return|new|else|do|try|throw|sizeof|typeof|defined|using|lock|foreach|synchronized|assert|await|yield|delete|case|when|with|super|this|base|in|is|as|not|and|or|decltype|alignof|static_assert|__attribute__|require|print|echo|function|Function")
	statement = wordSet("if|for|while|switch|catch|return|function|Function|defined|sizeof|typeof|decltype|alignof|static_assert|__attribute__|__asm__|__typeof__|__declspec")
)

// ownWords are the keywords of languages in which the others are ordinary names,
// such as the type in "public object Load()" of C#.
var ownWords = map[string]map[string]bool{
	"c":      wordSet("class|struct|interface|enum|union"),
	"csharp": wordSet("class|struct|interface|enum|record"),
	"java":   wordSet("class|@interface|interface|enum|record|trait|def"), // also Groovy
}

// definition is a keyword with a name: "public static class Shop".
type definition struct {
	indent                   string
	kw, kwEnd, name, nameEnd int
}

// definitions finds the lines that define something with a keyword. It is a
// hand-written pattern, because it runs on every line of most languages.
func definitions(s string, words map[string]bool, limit int) []definition {
	var out []definition
	done := 0
	for at, next := 0, 0; at < len(s) && len(out) < limit; at = next {
		to := lineEnd(s, at)
		if next = to + 1; at < done {
			continue
		}
		i := at
		for i < to && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		var starts [12]int // of words before which only modifiers stand
		n := 0
		for ; i >= 0 && n < len(starts); n++ {
			starts[n], i = i, modifier(s[:to], i)
		}
		for n--; n >= 0; n-- { // "class" and "fun" can be both
			a := starts[n]
			b := a
			if b < to && s[b] == '@' { // @interface Since {
				b++
			}
			for b < to && ascii(s[b]) {
				b++
			}
			if s[a:b] == "macro_rules" && b < to && s[b] == '!' {
				b++
			} else if !words[s[a:b]] {
				continue
			}
			var m []int
			if s[a:b] == "def" || s[a:b] == "func" {
				m = operator.FindStringSubmatchIndex(s[b:to])
			}
			if m != nil && s[a:b] == "func" && strings.IndexByte("(<", (strings.TrimLeft(s[b+m[1]:to], " ") + " ")[0]) < 0 {
				m = nil // func = 1
			}
			if m == nil {
				m = keywordName.FindStringSubmatchIndex(s[b:lineEnd(s, min(len(s), next))])
			}
			if m != nil {
				out = append(out, definition{s[at:starts[0]], a, b, b + m[2], b + m[3]})
				done = b + m[1]
				break
			}
		}
	}
	return out
}

// modifier returns the start of the next word when a modifier stands at i, or -1.
func modifier(l string, i int) int {
	j := i
	if j < len(l) && l[j] == '@' { // an annotation, maybe with arguments
		j++
	}
	from := j
	for j < len(l) && ascii(l[j]) {
		j++
	}
	w := l[from:j]
	if w == "" || from == i && !modifiers[w] {
		return -1
	}
	space := func(k int) int {
		for k < len(l) && (l[k] == ' ' || l[k] == '\t') {
			k++
		}
		return k
	}
	open, end := byte('('), ")"
	switch {
	case w == "extern":
		if k := space(j); k < len(l) && l[k] == '"' {
			if k = space(k + 1); k < len(l) && l[k] == '"' { // the text is blank
				j = k + 1
			}
		}
		open = 0
	case w == "template" && from == i:
		if j = space(j); j == len(l) || l[j] != '<' {
			return -1
		}
		j, open = j+angles(l[j:]), 0
	case j < len(l) && l[j] == '[': // private[shop]
		open, end = '[', "]"
	case w != "pub" && from == i:
		open = 0
	}
	if open != 0 && j < len(l) && l[j] == open {
		k := strings.Index(l[j:], end)
		if k < 0 {
			return -1
		}
		j += k + 1
	}
	if k := space(j); k > j && k < len(l) {
		return k
	}
	return -1
}

// holdsConst reports whether a word like MAX_ITEMS stands at the start of a
// line or after a space, and behind it what constSym asks for.
func holdsConst(l, _ string) bool {
	if strings.IndexByte(l, '_') <= 0 {
		return false
	}
	for i := 0; i < len(l); i++ {
		if l[i] < 'A' || l[i] > 'Z' || i > 0 && l[i-1] != ' ' && l[i-1] != '\t' {
			continue
		}
		from := i
		for i < len(l) && (l[i] == '_' || l[i] >= 'A' && l[i] <= 'Z' || l[i] >= '0' && l[i] <= '9') {
			i++
		}
		rest := strings.TrimLeft(l[i:], " \t")
		if (rest == "" || rest[0] == ':' || rest[0] == '=' || len(rest) < len(l)-i && (rest[0] == '"' || rest[0] == '(' || rest[0] >= '0' && rest[0] <= '9')) && strings.IndexByte(l[from:i], '_') > 0 {
			return true
		}
	}
	return false
}

// heading reports whether a line can start a function with a body, as methodSym
// asks for: before the bracket stand only names and types.
func heading(l string) bool {
	if t := strings.TrimRight(l, " \t\r"); strings.HasSuffix(t, ";") && strings.IndexAny(t, "{=") < 0 {
		return false
	}
	for i := 0; i < len(l); i++ {
		switch l[i] {
		case '(', '<', '@', '"':
			return true
		case '=', '-', '+', '/', '|', '!', '%', '{', '}', ')', ';', '\'', '#', '\\':
			return strings.Contains(l, "operator")
		}
	}
	return true
}

// angles returns the length of the "<...>" at the start of s, or 0 when it has no end close by.
func angles(s string) int {
	depth, round := 0, 0
	for i := 0; i < min(len(s), 1000); i++ {
		switch c := s[i]; {
		case c == '(':
			round++
		case c == ')':
			round--
		case c == ';' || c == '{' || round < 0:
			return 0
		case round > 0:
		case c == '<':
			depth++
		case c == '>' && s[i-1] != '-' && (i+1 == len(s) || s[i+1] != '='): // not -> or >=
			if depth--; depth == 0 {
				return i + 1
			}
		}
	}
	return 0
}

// Languages whose blocks end by indentation or with a word instead of a brace.
var noBraces = map[string]bool{"ruby": true, "elixir": true, "lua": true, "graphql": false}

// Languages with functions that have no keyword of their own.
var methods = map[string]bool{"java": true, "csharp": true, "c": true, "dart": true}

func parseOther(f *File, src string) {
	st, known := styles[f.Lang]
	if !known {
		st = style{}
	}
	code, bare := blankFor(src, st)
	f.Role = topComment(src, st)
	switch f.Lang {
	case "css", "template":
		for _, m := range near(cssImport, code, 200, "@import", "@use", "@forward") {
			f.Refs = append(f.Refs, Ref{Kind: Include, Name: group(code, m, 1)})
		}
		for _, m := range near(tplInclude, code, 200, "{%", "{{") {
			f.Refs = append(f.Refs, Ref{Kind: Include, Name: group(code, m, 1) + group(code, m, 2) + group(code, m, 3)})
		}
		if strings.HasSuffix(f.Path, ".erb") {
			for _, m := range near(erbRender, code, 200, "render") {
				f.Refs = append(f.Refs, Ref{Kind: View, Name: group(code, m, 1)})
			}
		}
		return
	}
	ix := newLineIndex(src)
	lines := strings.Split(bare, "\n")
	match := map[int]int{}
	if f.Lang == "c" {
		bare = oneBranch(bare)
	}
	if !noBraces[f.Lang] {
		match = braces(bare)
	}
	end := func(at, line int, ind string) (int, bool) { // last line, and whether there is a body
		if noBraces[f.Lang] {
			return blockEnd(lines, line, ind), true
		}
		depth := 0
		args, fields := false, false                    // C++: Shop(int n) : count_{n}, open_(true) {
		for i := at; i < min(len(bare), at+6000); i++ { // no head of a function is longer
			switch bare[i] {
			case '(', '[':
				depth++
			case ')', ']':
				if depth--; depth < 0 && bare[i] == ']' {
					return line, false // the name stands in an attribute: [assembly: Order(1)]
				}
				args = args || depth == 0
			case ':':
				fields = fields || args && depth == 0 && (f.Lang == "c" || f.Lang == "dart")
			case ';':
				if depth <= 0 {
					return ix.at(i), fields && f.Lang == "dart" && ix.at(i) > line // Shop(this.a)\n : b = 1;
				}
			case '=':
				if depth <= 0 && (f.Lang == "kotlin" || f.Lang == "scala" || f.Lang == "csharp" || f.Lang == "dart" && strings.HasPrefix(bare[i:], "=>")) { // fun f() = expression
					return blockEnd(lines, ix.at(i), ind), true
				} else if f.Lang == "c" && args && depth <= 0 && strings.HasPrefix(bare[i-1:], " = ") {
					return line, false // Shop(Shop&) = delete
				}
			case '{':
				if e, ok := match[i]; depth <= 0 && !ok {
					return f.Lines, true
				} else if fields && depth <= 0 && word(bare[i-1]) {
					i = e
				} else if depth <= 0 {
					return ix.at(e), true
				}
			case '\n':
				if depth <= 0 && (f.Lang == "kotlin" || f.Lang == "swift" || f.Lang == "scala" || f.Lang == "graphql") && !opens(bare, i) {
					switch p := before(bare, i); {
					case bare[p] == ':' && f.Lang == "scala": // object Shop:
						return blockEnd(lines, ix.at(i), ind), true
					case bare[p] != ':' && bare[p] != ',' && bare[p] != '=':
						return ix.at(i), false
					}
				}
			}
		}
		return line, false
	}
	seen := map[int]bool{}
	defs := map[int]string{} // lines that define a type, with the keyword; an extension only adds to one
	words := ownWords[f.Lang]
	if words == nil {
		words = keywords
	}
	for _, d := range definitions(bare, words, 3000) {
		kw, name := bare[d.kw:d.kwEnd], strings.Trim(strings.TrimRight(strings.TrimPrefix(bare[d.name:d.nameEnd], "self."), ".:"), "`")
		if kw == "extension" && name == "on" { // Dart: an extension without a name
			name, _, _ = strings.Cut(firstWord(bare[d.nameEnd:lineEnd(bare, d.nameEnd)]), "<")
			name = strings.TrimRight(name, "?{")
		}
		kind := "func"
		switch kw {
		case "class", "struct", "interface", "@interface", "enum", "trait", "impl", "object", "protocol", "extension", "record", "defmodule", "defprotocol", "defimpl", "mixin", "actor", "message", "service", "input", "union":
			kind = "class"
		case "module", "mod", "namespace":
			if f.Lang != "ruby" {
				continue
			}
			kind = "class"
		case "type", "typealias":
			kind = "type"
		case "init":
			continue
		case "fn":
			if f.Lang == "elixir" { // a function without a name
				continue
			}
		}
		if name == "" || name == "var" || name == "let" || kind != "func" && notFunc[name] && !macroName.MatchString(name) || kind == "func" && f.Lang == "c" {
			continue // a function may be called delete or new
		}
		in := ""
		if i := strings.LastIndexAny(name, ".:"); i >= 0 && (kind == "func" || f.Lang == "c") && f.Lang != "elixir" {
			if in, name = strings.TrimRight(name[:i], ".:"), name[i+1:]; f.Lang == "kotlin" {
				in = "" // an extension function is imported by its own name
			}
		}
		if kw == "impl" { // impl Trait for Type
			if t := implFor.FindStringSubmatch(bare[d.name:min(len(bare), d.nameEnd+200)]); t != nil {
				name = t[1]
			}
			name = name[strings.LastIndexByte(name, ':')+1:]
		}
		if f.Lang == "c" && d.nameEnd < len(bare) && bare[d.nameEnd] == '<' { // struct formatter<Shop> {
			d.nameEnd += angles(bare[d.nameEnd:])
		}
		if rest := bare[d.nameEnd:min(len(bare), d.nameEnd+300)]; f.Lang == "c" && !typeBody.MatchString(rest) && macroName.MatchString(name) && behind.MatchString(rest) {
			m := behind.FindStringSubmatchIndex(rest) // class LIB_EXPORT Shop {
			name, d.nameEnd = rest[m[2]:m[3]], d.nameEnd+m[3]
		} else if f.Lang == "c" && !typeBody.MatchString(rest) {
			continue // a function that returns a struct, or a variable
		}
		a := ix.at(d.kw)
		e, body := end(d.nameEnd, a, d.indent)
		if f.Lang == "c" && !body || name == "" {
			continue
		}
		seen[a] = true
		f.Syms = append(f.Syms, Symbol{Name: name, Kind: kind, In: in, Start: a, End: max(a, e)})
		if kind == "class" && kw != "extension" && kw != "defimpl" {
			defs[a] = kw
		}
	}
	if f.Lang == "shell" {
		for _, m := range shFunc.FindAllStringSubmatchIndex(bare, 1000) {
			if a := ix.at(m[4]); !seen[a] {
				ind := bare[m[2]:m[3]]
				e, _ := end(m[5], a, ind)
				for i := a; i < len(lines) && e > a; i++ { // strings over several lines can hide a brace
					if strings.HasPrefix(lines[i], ind+"}") {
						e = i + 1
						break
					}
				}
				f.Syms = append(f.Syms, Symbol{Name: bare[m[4]:m[5]], Kind: "func", Start: a, End: max(a, e)})
			}
		}
	}
	if f.Lang == "csharp" {
		for _, m := range onLines(propertySym, bare, 2000, func(l, next string) bool {
			if i := strings.IndexAny(l, "({=;"); i >= 0 {
				return l[i] == '{' || strings.HasPrefix(l[i:], "=>")
			}
			next = strings.TrimLeft(next, " \t")
			return strings.HasPrefix(next, "{") || strings.HasPrefix(next, "=>")
		}) {
			a := ix.at(m[2])
			l := lines[a-1]
			e, body := end(m[3], a, l[:len(l)-len(strings.TrimLeft(l, " \t"))])
			if open := m[1] - 1; bare[open] == '{' { // { get; set; } says no more than a field
				body = strings.ContainsAny(bare[open+1:max(open+1, match[open])], "{>")
			}
			if body && !seen[a] && !notFunc[bare[m[2]:m[3]]] {
				seen[a] = true
				f.Syms = append(f.Syms, Symbol{Name: bare[m[2]:m[3]], Kind: "func", Start: a, End: max(a, e)})
			}
		}
	}
	if f.Lang == "c" {
		for _, m := range near(typedefSym, bare, 100, "typedef struct", "typedef union", "typedef enum") {
			if e, ok := match[m[1]-1]; ok && !seen[ix.at(m[0])] {
				if n := typedefName.FindStringSubmatch(bare[e:min(len(bare), e+200)]); n != nil { // typedef struct { ... } shop;
					seen[ix.at(m[0])] = true
					f.Syms = append(f.Syms, Symbol{Name: n[1], Kind: "class", Start: ix.at(m[0]), End: ix.at(e)})
				}
			}
		}
		for n, i := 0, 0; n < 500; n++ {
			j := strings.Index(bare[i:], "define ")
			if j < 0 {
				break
			}
			from := i + j
			for i = from + 7; i < len(bare) && (bare[i] == ' ' || bare[i] == '\t'); i++ {
			}
			name := i
			for i < len(bare) && ascii(bare[i]) {
				i++
			}
			if name == i || !strings.HasSuffix(strings.TrimRight(bare[max(0, from-9):from], " \t"), "#") {
				continue
			}
			a := ix.at(name)
			e := a
			for e < len(lines) && strings.HasSuffix(strings.TrimRight(lines[e-1], " \t\r"), "\\") {
				e++
			}
			seen[a] = true
			f.Syms = append(f.Syms, Symbol{Name: bare[name:i], Kind: "const", Start: a, End: e})
		}
	}
	if methods[f.Lang] {
		types := map[string]bool{}
		for _, y := range f.Syms {
			types[y.Name] = y.Kind == "class"
		}
		for _, m := range onLines(methodSym, bare, 5000, func(l, next string) bool {
			p := strings.IndexByte(l, '(')
			if p < 0 && !strings.HasPrefix(strings.TrimLeft(next, " \t"), "(") || p > 0 && strings.IndexByte(l[:p], '=') >= 0 && !(f.Lang == "c" && strings.Contains(l[:p], "operator")) {
				return false
			}
			t := strings.TrimLeft(l, " \t")
			n := 0
			for n < len(t) && ascii(t[n]) {
				n++
			}
			if n == 0 || n == len(t) {
				return heading(t)
			}
			call := t[n] == '(' && len(t) < len(l) && f.Lang == "c" && !types[t[:n]] // inside of a function
			return !call && !(notFunc[t[:n]] && (t[n] == '(' || t[n] == ' ')) && heading(t[n:])
		}) {
			name, a := bare[m[4]:m[5]], ix.at(m[4])
			head := strings.TrimSpace(bare[m[3]:m[4]])
			if strings.HasSuffix(head, "operator") { // explicit operator bool(
				name, head = "operator "+name[strings.LastIndexByte(name, ':')+1:], "explicit"
			} else if strings.Contains(name, "operator") {
				name = strings.Join(strings.Fields(name), "")
			} else if i := strings.IndexByte(name, '<'); i >= 0 { // Shop<Order>::find(
				name = name[:i] + name[strings.LastIndexByte(name, '>')+1:]
			}
			if f.Lang == "csharp" && modifiers[name] { // public (int, string) Find(
				if t := tuple.FindStringSubmatchIndex(bare[m[5]:lineEnd(bare, m[5])]); t != nil {
					name, head, m[5] = bare[m[5]+t[2]:m[5]+t[3]], name, m[5]+t[3]
				}
			}
			if of, n, ok := strings.Cut(name, "."); ok && f.Lang == "csharp" && head != "" { // void Shop.IShop.Save(
				name = last(n)
			} else if ok && (f.Lang != "dart" || !types[of]) {
				continue // a call; in Dart also a constructor with a name
			}
			if seen[a] || strings.HasSuffix(name, ":") || statement[name] || head == "" && notFunc[name] || notFunc[firstWord(head)] || strings.HasSuffix(head, "=") || strings.HasSuffix(head, ":") && f.Lang != "c" || strings.HasSuffix(head, ".") {
				continue
			}
			if f.Lang == "c" && (head == "" && !heads(bare, m[5], name, m[3] > m[2], types) || strings.Count(head, "<") > strings.Count(head, ">")) {
				continue // a call, or a name inside of template <...>
			}
			e, body := end(m[5], a, bare[m[2]:m[3]])
			if !body {
				continue
			}
			in := ""
			if i := strings.LastIndex(name, "::"); i >= 0 {
				in, name = name[:i], name[i+2:]
			} else if of, n, ok := strings.Cut(name, "."); ok {
				in, name = of, n
			} else if t := gtest.FindStringSubmatch(bare[m[5]:lineEnd(bare, m[5])]); t != nil && f.Lang == "c" && strings.Contains(name, "TEST") {
				in, name = t[1], t[2]
			}
			if name == "" {
				continue
			}
			seen[a] = true
			f.Syms = append(f.Syms, Symbol{Name: name, Kind: "func", In: in, Start: a, End: max(a, e)})
		}
	}
	if f.Lang == "ruby" { // every name with a capital is a constant
		text := strings.Split(code, "\n")
		for _, m := range onLines(rubyConst, bare, 500, func(l, _ string) bool { return strings.IndexByte(l, '=') > 0 }) {
			a := ix.at(m[2])
			e := valueEnd(lines, a, bare[m[0]:m[2]])
			for i := e; i < len(lines) && strings.TrimSpace(lines[i]) == ""; i++ {
				if strings.TrimSpace(text[i]) != "" { // the text of <<~SQL
					e = i + 1
				}
			}
			f.Syms = append(f.Syms, Symbol{Name: bare[m[2]:m[3]], Kind: "const", Start: a, End: e})
		}
	} else {
		o := own[f.Lang]
		found := windows(bare, 0, o.keys...) // one for each line
		for _, w := range found[:min(len(found), 20_000)] {
			a, to := ix.at(w.from), lineEnd(bare, min(len(bare), w.to+1))
			if seen[a] || !o.test(bare[w.from:w.to], bare[min(to, w.to+1):to]) {
				continue
			}
			m := o.re.FindStringSubmatchIndex(bare[w.from:to])
			if m == nil {
				continue
			}
			for i := range m {
				if m[i] >= 0 {
					m[i] += w.from
				}
			}
			ind := indent(bare[m[0]:m[1]])
			y := Symbol{Name: group(bare, m, 1), Kind: "const", Start: a}
			switch {
			case y.Name != "" && f.Lang == "rust":
				y.End, _ = end(m[1], a, ind)
				y.End = max(y.End, valueEnd(lines, a, ind)) // a long table
			case y.Name != "":
				if y.End = valueEnd(lines, a, ind); strings.HasPrefix(bare[m[0]:], "typedef") {
					y.Kind = "type"
				}
			default:
				for i := 2; 2*i < len(m); i++ {
					y.Name += group(bare, m, i)
				}
				if i := strings.LastIndexAny(y.Name, ".:"); i >= 0 {
					y.In, y.Name = y.Name[:i], y.Name[i+1:]
				}
				w, body := firstWord(bare[m[1]:min(len(bare), m[1]+80)]), false
				if y.End, body = end(m[1]-1, a, ind); !body || y.End == a || w == "willSet" || w == "didSet" {
					continue
				}
				y.Kind = "func"
			}
			seen[a] = true
			f.Syms = append(f.Syms, y)
		}
		value := func(m []int) {
			a := ix.at(m[2])
			if seen[a] {
				return
			}
			e, l := a, lines[a-1]
			if !strings.HasSuffix(strings.TrimSpace(l), ";") {
				e = valueEnd(lines, a, indent(l))
			}
			seen[a] = true
			f.Syms = append(f.Syms, Symbol{Name: bare[m[2]:m[3]], Kind: "const", Start: a, End: e})
		}
		for _, m := range onLines(constSym, bare, 500, func(l, next string) bool { return holdsConst(l, next) && (f.Lang != "c" || l[0] != '#') }) {
			alone := f.Lang == "c" && strings.TrimSpace(lines[ix.at(m[2])-1]) == bare[m[2]:m[3]] // LIB_BEGIN, or the last name of an enum
			if depthless(bare, m[0]) && (!alone || strings.HasPrefix(strings.TrimSpace(bare[m[3]:]), "}")) {
				value(m)
			}
		}
		if ownWords[f.Lang] != nil {
			for _, m := range onLines(valueSym, bare, 500, func(l, _ string) bool {
				if !strings.Contains(l, "const") && !strings.Contains(l, "static final ") && !strings.Contains(l, "static readonly ") {
					return false
				}
				i := strings.IndexAny(l, "({=;")
				return i > 0 && l[i] != '(' && (l[i] != ';' || f.Lang != "c")
			}) {
				value(m)
			}
		}
	}
	nest(f)
	f.Types = ownTypes(f, defs)
	if f.Role == "" {
		f.Role = docAbove(src, f.Syms)
	}
	if mark := attribute[f.Lang]; mark != "" { // the attributes above belong to the definition
		for i := range f.Syms {
			for y := &f.Syms[i]; y.Start > 1; {
				a := 0
				if mark == "template" {
					a = templateStart(lines, y.Start)
				} else {
					e := y.Start - 1
					for e > 1 && lines[e-1] != "" && strings.TrimSpace(lines[e-1]) == "" {
						e-- // a comment
					}
					a = attributeStart(lines, e, mark)
				}
				if a == 0 || seen[a] {
					break
				}
				y.Start = a
			}
		}
	}
	otherRefs(f, code, bare, match)
}

// core matches classes of Ruby itself, which programs open again to add methods.
var core = regexp.MustCompile(`^(?:Object|String|Symbol|Array|Hash|Integer|Float|Numeric|Range|Regexp|Proc|Struct|Time|Date|DateTime|File|Dir|IO|Module|Class|Kernel|Enumerable|Comparable|Exception|StandardError)$`)

// ownTypes returns the names by which files use a type without an import: the
// last part of the name in Swift and Ruby, the full name in Elixir.
func ownTypes(f *File, defs map[int]string) []string {
	if f.Lang != "swift" && f.Lang != "ruby" && f.Lang != "elixir" {
		return nil
	}
	inner, direct := map[string]bool{}, map[string]bool{}
	for _, s := range f.Syms {
		if s.Kind == "class" {
			inner[s.In] = true
		} else {
			direct[s.In] = true
		}
	}
	var out []string
	for _, s := range f.Syms {
		kw := defs[s.Start]
		if s.Kind != "class" || kw == "" {
			continue
		}
		n := s.Name
		switch {
		case f.Lang == "elixir":
			if s.In != "" {
				n = s.In + "." + n
			}
			out = append(out, n)
			continue
		case kw == "module" && inner[n] && !direct[n]: // only a wrapper, as "module Rails" around a class
			continue
		case f.Lang == "swift" && s.In != "": // other files write Order.Kind, and Kind alone is another type
			out = append(out, s.In[strings.LastIndexByte(s.In, '.')+1:]+"."+n)
			continue
		}
		if n = n[strings.LastIndexAny(n, ".:")+1:]; f.Lang != "ruby" || !core.MatchString(n) {
			out = append(out, n)
		}
	}
	return out
}

var exAlias = regexp.MustCompile(`(?m)^[ \t]*alias[ \t]+([\w.]*\w)(?:(\.\{)|[ \t]*,[ \t]*as:[ \t]*(\w+))?`)

// elixirNames returns the full names of the modules that a file uses.
func elixirNames(bare, self string) []string {
	short := map[string]string{}
	learn := func(as, full string) {
		if as == "" {
			as = full[strings.LastIndexByte(full, '.')+1:]
		}
		short[as] = full
	}
	if len(self) < 100 { // a longer one would blow up the text
		bare = strings.ReplaceAll(bare, "__MODULE__", self)
	}
	for _, m := range near(exAlias, bare, 2000, "alias ") {
		full, list := strings.TrimSuffix(group(bare, m, 1), "."), ""
		if m[4] < 0 {
			learn(group(bare, m, 3), full)
		} else if rest := bare[m[5]:min(len(bare), m[5]+4000)]; strings.IndexByte(rest, '}') > 0 {
			list = rest[:strings.IndexByte(rest, '}')]
		}
		for _, n := range strings.FieldsFunc(list, func(r rune) bool { return r != '.' && !word(byte(r)) }) {
			learn("", full+"."+n)
		}
	}
	var out []string
	seen := map[string]bool{}
	use := func(n string) {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	done := 0
	capitals(bare, func(from, to int) { // Shop.Orders is one name
		if from < done {
			return
		}
		for to+1 < len(bare) && bare[to] == '.' && bare[to+1] >= 'A' && bare[to+1] <= 'Z' {
			for to++; to < len(bare) && ascii(bare[to]); to++ {
			}
		}
		if done = to; strings.HasPrefix(bare[to:], ".{") {
			return // the names in the list are what is used
		}
		head, rest, _ := strings.Cut(bare[from:to], ".")
		if full := short[head]; full != "" {
			head = full
		}
		if rest != "" {
			head += "." + rest
		}
		use(head)
	})
	for _, as := range sortedKeys(short) { // also those written as Shop.{Order, Item}
		use(short[as])
	}
	return out
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// oneBranch blanks the braces of an #else branch when the first branch opens or
// closes a block, because only one of the two is compiled. When the first one is
// balanced, the braces of the other one belong to code further down.
func oneBranch(s string) string {
	type group struct {
		first, net int // open braces of the first and of the current branch
		sum        int // of all branches that count
		from       int // where the braces of the current branch start in at
		other      bool
	}
	b := []byte(s)
	var at []int // braces that count
	var open []group
	end := func() { // of the current branch
		g := &open[len(open)-1]
		switch {
		case !g.other:
			g.first, g.sum = g.net, g.net
		case g.net != 0 && g.first != 0:
			for _, i := range at[g.from:] {
				b[i] = ' '
			}
			at = at[:g.from]
		default:
			g.sum += g.net
		}
	}
	for i := 0; i < len(s); {
		to := lineEnd(s, i)
		if l := strings.TrimLeft(s[i:to], " \t"); strings.HasPrefix(l, "#") {
			switch l = strings.TrimLeft(l[1:], " \t"); {
			case strings.HasPrefix(l, "if"):
				open = append(open, group{from: len(at)})
			case strings.HasPrefix(l, "el") && len(open) > 0:
				end()
				g := &open[len(open)-1]
				g.net, g.from, g.other = 0, len(at), true
			case strings.HasPrefix(l, "endif") && len(open) > 0:
				end()
				sum := open[len(open)-1].sum
				if open = open[:len(open)-1]; len(open) > 0 {
					open[len(open)-1].net += sum
				}
			}
			for to < len(s) && strings.HasSuffix(strings.TrimRight(s[i:to], " \t"), "\\") { // the rest of a macro
				i, to = to+1, lineEnd(s, to+1)
			}
		} else if len(open) > 0 {
			for k := i; k < to; k++ {
				switch s[k] {
				case '{':
					open[len(open)-1].net++
					at = append(at, k)
				case '}':
					open[len(open)-1].net--
					at = append(at, k)
				}
			}
		}
		i = to + 1
	}
	return frozen(b)
}

// last returns the last part of a name such as Shop.IShop.Save.
func last(n string) string { return n[strings.LastIndexByte(n, '.')+1:] }

// heads reports whether a C++ name without a type before it starts a definition:
// a constructor, a destructor, or a macro such as TEST(a, b) with a body. A macro
// on a line of its own, such as LIB_BEGIN(x), must not take the next block.
func heads(s string, at int, name string, indented bool, types map[string]bool) bool {
	if macroName.MatchString(name) && !types[name] {
		depth := 0
		for to := min(len(s), at+2000); at < to; at++ {
			if s[at] == '(' {
				depth++
			} else if s[at] == ')' {
				if depth--; depth == 0 {
					break
				}
			}
		}
		rest := strings.TrimLeft(s[min(len(s), at+1):], " \t\r\n")
		return !indented && (strings.HasPrefix(rest, "{") || strings.HasPrefix(rest, ":"))
	}
	return !indented || types[strings.TrimPrefix(name, "~")]
}

// attribute says how a line with an attribute or annotation starts.
var attribute = map[string]string{"c": "template", "java": "@", "kotlin": "@", "scala": "@", "swift": "@", "dart": "@", "csharp": "[", "rust": "#["}

// templateStart returns the first line of the template <...> that ends right above line a, or 0.
func templateStart(lines []string, a int) int {
	open := 0
	for i := a - 2; i >= max(0, a-20); i-- {
		l := strings.TrimSpace(lines[i])
		if i == a-2 && (l == "" || strings.HasSuffix(l, ";") || strings.HasSuffix(l, "}")) {
			return 0
		}
		for k := 0; k < len(l); k++ {
			switch l[k] {
			case '(', '[', '{', '<':
				open++
			case ')', ']', '}':
				open--
			case '>':
				if k == 0 || l[k-1] != '-' {
					open--
				}
			}
		}
		if open >= 0 {
			if open == 0 && strings.HasPrefix(l, "template") {
				return i + 1
			}
			return 0
		}
	}
	return 0
}

// attributeStart returns the first line of the attribute that ends on line e, or 0.
func attributeStart(lines []string, e int, mark string) int {
	l := strings.TrimSpace(lines[e-1])
	if strings.HasPrefix(l, mark) && !strings.HasSuffix(l, ";") && !strings.HasSuffix(l, "}") {
		return e
	}
	if !strings.HasSuffix(l, ")") && !strings.HasSuffix(l, "]") {
		return 0
	}
	for a, open := e, 0; a > 0 && a > e-60; a-- { // @Query(\n  "select 1",\n)
		l := lines[a-1]
		if open += strings.Count(l, ")") + strings.Count(l, "]") - strings.Count(l, "(") - strings.Count(l, "["); open <= 0 {
			if a < e && strings.HasPrefix(strings.TrimSpace(l), mark) {
				return a
			}
			return 0
		}
	}
	return 0
}

func firstWord(s string) string {
	if w := strings.Fields(s); len(w) > 0 {
		return w[0]
	}
	return ""
}

// opens reports whether the statement goes on after the line break at i.
func opens(s string, i int) bool {
	j := i + 1
	for j < len(s) && (s[j] == ' ' || s[j] == '\t' || s[j] == '\n' || s[j] == '\r') {
		j++
	}
	return slices.ContainsFunc([]string{"{", ":", "=", "where", "->", "throws", "async", "extends ", "with ", "constructor(", "internal constructor("}, func(w string) bool { return strings.HasPrefix(s[j:], w) })
}

// depthless reports whether the line at i is indented like a member or less, so
// that constants inside function bodies are left out.
func depthless(s string, i int) bool {
	n := 0
	for ; i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n'); i++ {
		switch s[i] {
		case '\t':
			n += 4
		case '\n':
			n = 0
		default:
			n++
		}
	}
	return n <= 4
}

// nest names the class around each symbol and drops functions inside functions.
func nest(f *File) {
	sort.SliceStable(f.Syms, func(i, j int) bool {
		if f.Syms[i].Start != f.Syms[j].Start {
			return f.Syms[i].Start < f.Syms[j].Start
		}
		return f.Syms[i].End > f.Syms[j].End
	})
	var open []Symbol
	out := f.Syms[:0]
	for _, s := range f.Syms {
		for len(open) > 0 && open[len(open)-1].End < s.Start {
			open = open[:len(open)-1]
		}
		if n := len(open); n > 0 {
			o := open[n-1]
			if o.Kind == "func" && o.End > o.Start {
				continue
			}
			if s.In == "" && o.Kind == "class" {
				s.In = o.Name
			}
		}
		if s.Kind == "class" || s.Kind == "func" {
			open = append(open, s)
		}
		if n := len(out); n > 0 && s.Kind == "func" && out[n-1].Kind == "func" && out[n-1].Name == s.Name && out[n-1].In == s.In && s.Start-out[n-1].End <= 2 {
			out[n-1].End = s.End // several heads of one function, or overloads
			continue
		}
		out = append(out, s)
	}
	f.Syms = out
}

// topComment returns the first sentence of a comment at the top of the file
// unless it is a licence.
func topComment(src string, st style) string {
	s := strings.TrimLeft(src, "\ufeff \t\n")
	if strings.HasPrefix(s, "#!") {
		_, s, _ = strings.Cut(s, "\n")
		s = strings.TrimLeft(s, " \t\n")
	}
	doc := ""
	for _, l := range st.line {
		if strings.HasPrefix(s, l) {
			var d []string
			for _, t := range strings.SplitN(s, "\n", 12) {
				if !strings.HasPrefix(t, l) {
					break
				}
				d = append(d, strings.TrimLeft(t, l+"! "))
			}
			doc = strings.Join(d, "\n")
		}
	}
	for _, b := range st.block {
		if r, ok := strings.CutPrefix(s, b[0]); ok {
			doc, _, _ = strings.Cut(r, b[1])
			doc = strings.TrimLeft(doc, "!*")
		}
	}
	if l := strings.ToLower(doc); strings.Contains(l, "copyright") || strings.Contains(l, "licen") || strings.Contains(l, "eslint") || strings.Contains(l, "frozen_string") {
		return ""
	}
	return firstSentence(doc)
}

// docAbove returns the first sentence of the comment above the first type.
func docAbove(src string, syms []Symbol) string {
	at := 0
	for _, s := range syms {
		if s.Kind == "class" {
			at = s.Start
			break
		}
	}
	if at < 2 {
		return ""
	}
	lines := strings.SplitN(src, "\n", at)
	var doc []string
	for i := at - 2; i >= 0 && i >= at-60; i-- {
		t := strings.TrimSpace(lines[i])
		switch {
		case strings.HasPrefix(t, "@") || strings.HasPrefix(t, "#[") || strings.HasPrefix(t, "[") && len(doc) == 0:
			continue
		case strings.HasPrefix(t, "///"), strings.HasPrefix(t, "*"), strings.HasPrefix(t, "/**"), strings.HasPrefix(t, "# "), len(doc) > 0 && !strings.HasPrefix(doc[0], "///") && t != "" && strings.HasSuffix(doc[len(doc)-1], "*/"):
			doc = append(doc, t)
			if !strings.HasPrefix(t, "/**") {
				continue
			}
		}
		break
	}
	for i, j := 0, len(doc)-1; i < j; i, j = i+1, j-1 {
		doc[i], doc[j] = doc[j], doc[i]
	}
	d := strings.TrimSuffix(strings.Join(doc, "\n"), "*/")
	d = strings.NewReplacer("/**", "", "///", "", "<summary>", "", "</summary>", "", "# ", "").Replace(d)
	if l := strings.ToLower(d); strings.Contains(l, "licen") || strings.Contains(l, "copyright") {
		return ""
	}
	return firstSentence(d)
}

// otherRefs collects the imports of the language, written so that the graph can
// resolve them, and the type names that the file uses.
func otherRefs(f *File, code, bare string, match map[int]int) {
	add := func(k RefKind, n string) { f.Refs = append(f.Refs, Ref{Kind: k, Name: n}) }
	names := func(k RefKind) {
		seen := map[string]bool{}
		capitals(bare, func(from, to int) {
			if f.Lang == "ruby" && (strings.HasSuffix(bare[:from], "module ") || strings.HasSuffix(bare[:from], "class ")) {
				return // opens it, and does not use it
			}
			if from > 1 && bare[from-1] == '.' && bare[from-2] != '.' { // a member or an inner type
				if k == SameNS {
					return
				} else if f.Lang == "swift" {
					from = wordBefore(bare, from-1)
				}
			}
			if n := bare[from:to]; !seen[n] && strings.ContainsAny(n, "abcdefghijklmnopqrstuvwxyz") {
				seen[n] = true
				add(k, n)
			}
		})
	}
	top := func() { // types that other files can import
		for _, s := range f.Syms {
			if s.In == "" {
				f.Classes = append(f.Classes, s.Name)
			}
		}
	}
	slash := func(n string) string { return strings.ReplaceAll(n, ".", `\`) }
	if f.Lang == "java" || f.Lang == "kotlin" || f.Lang == "ruby" {
		for _, m := range near(tplString, code, 0, "/") {
			add(MaybeView, group(code, m, 1))
		}
	}
	switch f.Lang {
	case "java", "kotlin", "scala":
		if m := near(jvmPackage, bare, 200, "package"); m != nil {
			f.Namespace = slash(group(bare, m[0], 1))
		}
		top()
		for _, m := range near(jvmImport, bare, 400, "import") {
			n := group(bare, m, 1)
			if p, list, ok := strings.Cut(n, ".{"); ok { // scala: import a.b.{C, D}
				for _, c := range strings.FieldsFunc(list, func(r rune) bool { return !word(byte(r)) }) {
					add(Class, slash(p+"."+c))
				}
			} else if p, ok := strings.CutSuffix(strings.TrimSuffix(n, "_"), "."); ok || strings.HasSuffix(n, ".*") {
				add(Namespace, slash(strings.TrimSuffix(p, ".*")))
			} else {
				add(Class, slash(n))
			}
		}
		names(SameNS)
		springRoutes(f, code)
	case "csharp":
		if m := near(csSpace, bare, 200, "namespace"); m != nil {
			f.Namespace = slash(group(bare, m[0], 1))
		}
		top()
		for _, m := range near(csUsing, bare, 200, "using") {
			if n := slash(group(bare, m, 2)); group(bare, m, 1) != "" {
				add(Class, n)
			} else {
				add(Namespace, n)
			}
		}
		names(SameNS)
	case "c":
		for _, m := range near(cInclude, code, 200, "include", "import") {
			add(Include, group(code, m, 1))
		}
	case "rust":
		for _, m := range near(rustMod, bare, 100, "mod ") {
			add(RustPath, "mod::"+group(bare, m, 1))
		}
		var inline []window // "mod tests { }" is a module inside of the file
		for _, m := range near(rustBody, bare, 100, "mod ") {
			if e, ok := match[m[1]-1]; ok && len(inline) < 100 {
				inline = append(inline, window{m[1], e})
			}
		}
		up := func(at int, u string) string { // what "super" means there, seen from the file
			n := 0
			for _, w := range inline {
				if w.from <= at && at < w.to {
					n++
				}
			}
			k := 0
			for ; k < n && strings.HasPrefix(u, "super::"); k++ {
				u = u[len("super::"):]
			}
			switch {
			case k < n && u == "super":
				return ""
			case k > 0 && u != "super" && !strings.HasPrefix(u, "super::"):
				return "self::" + u
			}
			return u
		}
		for _, m := range near(rustUse, bare, 2000, "use ") {
			for _, u := range expandUse(group(bare, m, 1), 0) {
				add(RustPath, up(m[2], u))
			}
		}
		for _, m := range near(rustPath, bare, 0, "crate::", "super::", "self::") {
			add(RustPath, up(m[0], bare[m[0]:m[1]]))
		}
	case "ruby":
		for _, m := range near(rubyReq, code, 200, "require", "load") {
			n := group(code, m, 2)
			if group(code, m, 1) == "require" && !strings.Contains(n, "/") {
				continue // a gem
			}
			add(Include, strings.TrimSuffix(n, ".rb")+".rb")
		}
		names(Type)
		for _, m := range near(rubyHas, code, 200, "belongs_to ", "has_one ", "has_many ", "_to_many ") {
			n := group(code, m, 2)
			if strings.HasSuffix(group(code, m, 1), "many") { // has_many :order_lines is about OrderLine
				if s, ok := strings.CutSuffix(n, "ies"); ok {
					n = s + "y"
				} else {
					n = strings.TrimSuffix(n, "s")
				}
			}
			class := ""
			for _, w := range strings.Split(n, "_") {
				if w != "" {
					class += strings.ToUpper(w[:1]) + w[1:]
				}
			}
			add(Type, class)
		}
	case "dart":
		for _, m := range near(dartImport, code, 200, "import", "export", "part") {
			n := group(code, m, 1)
			if r, ok := strings.CutPrefix(n, "package:"); ok {
				_, r, _ = strings.Cut(r, "/")
				n = "lib/" + r
			}
			if !strings.Contains(n, ":") {
				add(Include, n)
			}
		}
	case "lua":
		for _, m := range near(luaRequire, code, 200, "require") {
			n := strings.ReplaceAll(group(code, m, 1), ".", "/")
			add(Include, n+".lua")
			add(Include, n+"/init.lua")
		}
	case "shell":
		for _, re := range [...]*regexp.Regexp{shSource, shRun} {
			for _, m := range re.FindAllStringSubmatch(code, 300) {
				n := m[1]
				if i := strings.LastIndexAny(n, "}$)"); i >= 0 { // "$DIR/lib.sh"
					if j := strings.IndexByte(n[i:], '/'); j >= 0 {
						n = n[i+j+1:]
					}
				}
				if path.Ext(n) != "" {
					add(Include, n)
				}
			}
		}
	case "proto":
		for _, m := range near(protoImp, code, 200, "import") {
			add(Include, group(code, m, 1))
		}
	case "swift":
		names(Type)
	case "elixir":
		self := ""
		if len(f.Types) > 0 {
			self = f.Types[0]
		}
		for _, n := range elixirNames(bare, self) {
			add(Type, n)
		}
	}
}

// springRoutes reads @GetMapping("/x") and the prefix on the class.
func springRoutes(f *File, code string) {
	prefix := ""
	class := strings.Index(code, " class ")
	for _, m := range near(springMap, code, 300, "Mapping") {
		verb, uri := strings.ToLower(group(code, m, 1)), group(code, m, 2)
		if verb == "request" {
			if m[0] < class {
				prefix = uri
				continue
			}
			verb = ""
		}
		f.selfRoute(verb, joinURI(prefix, uri))
	}
}

// expandUse turns "a::{b::C, d}" into "a::b::C" and "a::d".
func expandUse(s string, depth int) []string {
	i := strings.IndexByte(s, '{')
	if i < 0 || depth > 6 {
		s, _, _ = strings.Cut(strings.TrimSpace(s), " as ")
		return []string{strings.TrimSuffix(strings.ReplaceAll(s, " ", ""), "::*")}
	}
	head := s[:i]
	body := s[i+1:]
	if j := strings.LastIndexByte(body, '}'); j >= 0 {
		body = body[:j]
	}
	var out []string
	from, open := 0, 0
	for k := 0; k <= len(body); k++ {
		switch {
		case k == len(body) || body[k] == ',' && open == 0:
			if p := strings.TrimSpace(body[from:k]); p != "" && len(out) < 100 {
				out = append(out, expandUse(strings.TrimSpace(head)+p, depth+1)...)
			}
			from = k + 1
		case body[k] == '{':
			open++
		case body[k] == '}':
			open--
		}
	}
	return out
}
