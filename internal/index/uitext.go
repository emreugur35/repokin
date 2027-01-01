package index

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	x "repokin/internal/extract"
	"repokin/internal/text"
)

// uiText is a text of the interface that the question quotes. Code names such a
// text by a key, so no search for the text finds the code that shows it.
type uiText struct {
	phrase, key, file string
	line              int
	used              []found
}

// entry is a line of a translation file.
type entry struct {
	file string
	line int
	text string
}

var (
	// "key": "text", 'key' => 'text', key: text, key = text and <string name="key">text
	keyBefore = regexp.MustCompile(`(?:"((?:[^"\\]|\\.)+)"|'((?:[^'\\]|\\.)+)'|([\w.\-]+))\s*(?::|=>|=)\s*["'` + "`" + `]?$|<string name="([\w.]+)"[^>]*>"?$`)
	keyGroup  = regexp.MustCompile(`^\s*["']?([\w.\-]+)["']?\s*(?::|=>)\s*(?:[{\[]|array\()?\s*$`)
)

const (
	uiFiles = 6          // a key that more files name is shared, and says little
	uiLines = 12         // the same for its lines
	uiTried = 80         // entries with one text, which is enough for the same key in every language
	uiBytes = 12_000_000 // of translation files are read at most
)

// translation reports whether a file holds the texts of the interface in one language.
// It is asked for every file of the project, so the pattern of the languages comes last.
func translation(p string) bool {
	switch path.Ext(p) {
	case ".json", ".yml", ".yaml", ".php", ".js", ".ts", ".arb", ".properties", ".xml", ".strings", ".toml":
	default:
		return false
	}
	for at := p; ; {
		dir, rest, ok := strings.Cut(at, "/")
		if !ok {
			return false
		}
		switch dir {
		case "locale", "locales", "lang", "langs", "i18n", "l10n", "intl", "translation", "translations", "messages":
		default:
			if !strings.HasPrefix(dir, "values") && !strings.HasSuffix(dir, ".lproj") {
				at = rest
				continue
			}
		}
		found := at == "values/strings.xml"
		tongues(at, func(_, t string) { found = found || t != "src" && t != "lib" && t != "app" && t != "api" && t != "web" })
		return found
	}
}

// uiTexts looks the keywords of several words up in the translation files.
func (ix *Index) uiTexts(keywords []string) []uiText {
	var phrases []string
	for _, k := range keywords {
		k = strings.Trim(strings.TrimSpace(k), "\"'`.!?")
		if n := len(strings.Fields(k)); n >= 2 && n <= 14 && len(k) >= 8 && !strings.Contains(k, "\n") {
			phrases = append(phrases, lowerASCII(k))
		}
	}
	if len(phrases) == 0 {
		return nil
	}
	var files []string
	size := int64(0)
	for _, f := range ix.list.Files {
		if translation(f.Path) && size+f.Size < uiBytes {
			files, size = append(files, f.Path), size+f.Size
		}
	}
	hits := make([][]entry, len(files)) // by file, or the order would change
	each(len(files), func(i int) {
		src, _ := ix.tree.Read(files[i])
		low := lowerASCII(src)
		for _, k := range phrases {
			for at := 0; ; {
				a := strings.Index(low[at:], k)
				if a < 0 {
					break
				}
				a += at
				from, to := strings.LastIndexByte(src[:a], '\n')+1, len(src)
				if b := strings.IndexByte(src[a:], '\n'); b >= 0 {
					to = a + b
				}
				if to-from < 2000 {
					hits[i] = append(hits[i], entry{files[i], strings.Count(src[:from], "\n") + 1, src[from:to]})
				}
				at = to
			}
		}
	})
	all := slices.Concat(hits...)
	var out []uiText
	for _, k := range phrases {
		keys := map[string]bool{}
		l := entriesOf(all, k)
		for _, e := range l[:min(uiTried, len(l))] {
			key := ix.keyOf(e, k)
			if keys[key] || len(keys) == 4 || len(out) == 2 {
				continue
			}
			keys[key] = true
			if used := ix.usesOf(key); used != nil {
				out = append(out, uiText{k, key, e.file, e.line, used})
			}
		}
	}
	return out
}

// lowerASCII keeps every position, which strings.ToLower does not.
func lowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// entriesOf returns the lines that give a key exactly this text, or else a text that starts with it.
func entriesOf(all []entry, phrase string) []entry {
	var exact, start []entry
	for _, e := range all {
		a := strings.LastIndex(lowerASCII(e.text), phrase)
		if a < 0 || !keyBefore.MatchString(e.text[:a]) {
			continue
		}
		switch rest := strings.TrimLeft(e.text[a+len(phrase):], ".!?:… "); {
		case rest == "" || strings.ContainsAny(rest[:1], "\"'`,<"):
			exact = append(exact, e)
		case whole(e.text, a, a+len(phrase)):
			start = append(start, e)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	return start
}

// keyOf names the key of an entry together with the groups around it, such as
// errors.fileTooBig. The groups are read from the indentation.
func (ix *Index) keyOf(e entry, phrase string) string {
	m := keyBefore.FindStringSubmatch(e.text[:strings.LastIndex(lowerASCII(e.text), phrase)])
	key := m[1] + m[2] + m[3] + m[4]
	indent := func(s string) int { return len(s) - len(strings.TrimLeft(s, " \t")) }
	src, _ := ix.tree.Read(e.file)
	lines := strings.Split(src, "\n")
	for i, at := min(e.line-2, len(lines)-1), indent(e.text); i >= 0 && at > 0; i-- {
		if strings.TrimSpace(lines[i]) == "" || indent(lines[i]) >= at {
			continue
		}
		at = indent(lines[i])
		if g := keyGroup.FindStringSubmatch(lines[i]); g != nil {
			key = g[1] + "." + key
		}
	}
	if strings.HasSuffix(e.file, ".php") {
		key = baseName(path.Base(e.file)) + "." + key
	}
	return key
}

// usesOf finds the code that names a key. Code may leave out the first groups,
// but a single common word such as "title" says nothing.
func (ix *Index) usesOf(key string) []found {
	for name := key; ; {
		var files []*x.File
		for _, i := range ix.holding(name) {
			if f := ix.G.Files[i]; !translation(f.Path) {
				files = append(files, f)
			}
		}
		if len(files) <= 200 {
			used := ix.lookup(files, func(_ *x.File, lines []string) []int { return wholeWord(lines, name, false) })
			if n := count(used); n > 0 {
				if len(used) > uiFiles || n > uiLines {
					return nil
				}
				return used
			}
		}
		_, rest, ok := strings.Cut(name, ".")
		if !ok || !strings.Contains(rest, ".") && len(text.Split(rest)) < 2 {
			return nil
		}
		name = rest
	}
}

// uiBlock lists the lines that show the quoted texts.
func (p *page) uiBlock(l []uiText, rank map[string]int) bool {
	any := false
	for _, t := range l {
		code, tests := split(t.used, rank)
		if len(code) == 0 || !p.put(text.Mask(fmt.Sprintf("\n== text %q has the key %s (%s:%d), used here:", t.phrase, t.key, t.file, t.line))) {
			continue
		}
		p.print(code, tests)
		any = true
	}
	return any
}
