package index

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	x "repokin/internal/extract"
	"repokin/internal/scan"
	"repokin/internal/text"
)

// Limits of the blocks that list every line with a name, an option or a number.
const (
	mentionTokens  = 1700
	symbolTokens   = 450 // uses of a function, when an option or a number is listed too
	listLines      = 30  // the longest list of options that is shown in full
	mentionFiles   = 30  // a word in more files is not worth listing
	mentionLines   = 6   // lines of one file that are shown with their text
	mentionNumbers = 24  // line numbers of one file
	mentionChars   = 150
)

// mention is one line that names what was asked for.
type mention struct {
	line int
	in   string // innermost symbol around the line
	text string
}

// found holds the lines of one file.
type found struct {
	file  *x.File
	lines []mention
}

var plainNumber = regexp.MustCompile(`(?:^|[^\w.])(\d{1,6})(?:$|[^\w.%])`)

// mentions adds the lines that an agent would look for with grep next: every use
// of a named symbol, every place that holds an option, or a number close to the
// topic. It reports the words that a grep would not find anywhere else, and
// whether anything was added.
//
// Whether a value is in the way of a change cannot be seen from links alone, so
// questions about changes need these lines and not only a list of files.
func (ix *Index) mentions(p *page, keywords, q []string, rank map[string]int, shown map[int][]part) (done []string, any bool) {
	words := ix.targets(keywords)
	number := ""
	for _, k := range keywords {
		if m := plainNumber.FindStringSubmatch(k); m != nil {
			number = m[1]
			break
		}
	}
	if len(words) == 0 && number == "" {
		return nil, false
	}
	b := &page{left: min(p.left, mentionTokens)}
	start := b.left
	n := 0
	if number != "" && ix.numberBlock(b, number, q, rank) {
		n++
	}
	for _, w := range words {
		if n == 2 {
			break
		}
		c, lists := &page{left: b.left}, shown
		if !w.option {
			lists = nil
			if n > 0 {
				c.left = min(c.left, symbolTokens)
			}
		}
		before := c.left
		ok, whole := ix.wordBlock(c, w.word, rank, lists)
		if !ok {
			continue
		}
		if n++; whole {
			done = append(done, w.word)
		}
		b.left -= before - c.left
		b.b.WriteString(c.b.String())
	}
	p.left -= start - b.left
	p.b.WriteString(b.b.String())
	return done, n > 0
}

// target is a keyword that names one exact thing.
type target struct {
	word   string
	option bool // a value of a list; otherwise a symbol
}

// targets picks the keywords that are a value of a list which few files know, or
// a symbol that is defined in few files. Options come first: a question that
// holds one is about that option.
func (ix *Index) targets(keywords []string) []target {
	var out []target
	seen := map[string]bool{}
	for _, k := range keywords {
		k = strings.Trim(strings.TrimSpace(k), "()$`'\"")
		if i := strings.LastIndexAny(k, ".:>\\"); i >= 0 {
			k = k[i+1:]
		}
		if len(k) > 3 && !strings.ContainsAny(k, " \t/") && len(text.Split(k)) > 1 && !seen[k] {
			defs := 0
			for _, f := range ix.G.Files {
				for _, s := range f.Syms {
					if s.Name == k && s.Kind != "class" && !f.Test {
						defs++
						break
					}
				}
			}
			if defs > 0 && defs <= 3 {
				seen[k] = true
				out = append(out, target{k, false})
				continue
			}
		}
		for _, w := range append([]string{k}, strings.Fields(k)...) {
			w = strings.ToLower(w)
			if len(w) < 3 || seen[w] || strings.Contains(w, " ") || !ix.option(w) {
				continue
			}
			seen[w] = true
			out = append(out, target{w, true})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].option && !out[j].option })
	return out[:min(2, len(out))]
}

// option reports whether a word is a value of a list and rare enough to follow.
func (ix *Index) option(w string) bool {
	limit := 0
	if ix.G.Shared[w] {
		limit = mentionFiles
	} else {
		for _, f := range ix.G.Files {
			for _, l := range f.Lists {
				if limit == 0 && !f.Test && slices.Contains(l.Items, w) {
					limit = 8
				}
			}
		}
	}
	if limit == 0 {
		return false
	}
	n := 0
	for _, i := range ix.holding(w) {
		if !ix.G.Files[i].Test {
			n++
		}
	}
	return n >= 2 && n <= limit
}

// holding returns the code files that contain all parts of a word.
// For a name without such parts, as "t", that is every file.
func (ix *Index) holding(word string) []int {
	parts := text.Split(word)
	var out []int
next:
	for i, f := range ix.G.Files {
		for _, w := range parts {
			if f.Words[w] == 0 && len(w) <= x.MaxWord {
				continue next
			}
		}
		out = append(out, i)
	}
	return out
}

// spelled is holding for a word whose case does not matter: "weathercode" has to
// find weatherCode, which is indexed as weather and code. It returns every file
// whose words can be put together to the word.
func (ix *Index) spelled(word string, files []*x.File) []*x.File {
	word = strings.ToLower(word)
	if len(word) > x.MaxWord || strings.ContainsFunc(word, func(r rune) bool { return r >= 0x80 }) {
		return files
	}
	type step struct {
		to   int
		word string
	}
	steps := make([][]step, len(word)) // from every position over a possible word
	for i := range word {
		if !wordChar(rune(word[i])) || word[i] == '_' {
			steps[i] = append(steps[i], step{i + 1, ""})
			continue
		}
		for j := i + 2; j <= len(word) && wordChar(rune(word[j-1])) && word[j-1] != '_'; j++ {
			steps[i] = append(steps[i], step{j, text.Stem(word[i:j])})
		}
	}
	const single = 3 // letters that stand alone, as in getXCoord, are not indexed
	var out []*x.File
	for _, f := range files {
		var at [x.MaxWord + 1]int // 1 + the letters that are left; 0 is out of reach
		at[0] = single + 1
		for i, l := range steps {
			if at[i] == 0 {
				continue
			}
			at[i+1] = max(at[i+1], at[i]-1)
			for _, s := range l {
				if at[s.to] < at[i] && (s.word == "" || f.Words[s.word] > 0) {
					at[s.to] = at[i]
				}
			}
		}
		if at[len(word)] > 0 {
			out = append(out, f)
		}
	}
	return out
}

// lookup reads files side by side and keeps the lines that match.
func (ix *Index) lookup(files []*x.File, match func(f *x.File, lines []string) []int) []found {
	out := make([]found, len(files))
	each(len(files), func(i int) {
		lines := ix.lines(files[i].Path)
		secret := keyFile(lines)
		out[i].file = files[i]
		at := match(files[i], lines)
		if l := files[i].Lang; len(at) > 0 && l != "doc" && l != "conf" { // where a sentence can begin with "use"
			in := importLines(lines)
			if used := slices.DeleteFunc(slices.Clone(at), func(k int) bool { return in[k] && !strings.ContainsAny(lines[k], "=;(") || imports(lines[k]) }); len(used) > 0 {
				at = used // the import says nothing that the use does not say
			}
		}
		for _, k := range at {
			s := "[not shown, the file holds a private key]"
			if !secret {
				s = cutLine(maskFor(files[i].Lang, lines, k))
			}
			out[i].lines = append(out[i].lines, mention{k + 1, inside(files[i], lines, k+1), s})
		}
	})
	return slices.DeleteFunc(out, func(f found) bool { return len(f.lines) == 0 })
}

// holder names the short constant that is set on a line.
func holder(f *x.File, line int) string {
	for _, s := range f.Syms {
		if s.Kind == "const" && s.Start <= line && line <= s.End && s.End-s.Start < 3 && len(text.Split(s.Name)) > 1 {
			return s.Name
		}
	}
	return ""
}

func holds(f found) bool {
	return slices.ContainsFunc(f.lines, func(m mention) bool { return holder(f.file, m.line) != "" })
}

// inside names the smallest symbol around a line. A comment belongs to the
// definition that follows it.
func inside(f *x.File, lines []string, line int) string {
	name, size, end := "", 1<<30, 1<<30
	for _, s := range f.Syms {
		if s.Start <= line && line <= s.End && s.End-s.Start < size {
			name, size, end = s.Name, s.End-s.Start, s.End
		}
	}
	at := line
	for at <= len(lines) && at < line+25 && comment(f.Lang, lines[at-1]) {
		at++
	}
	if at > line {
		for _, s := range f.Syms {
			if s.Start >= at && s.Start <= min(at+3, end) { // behind end it belongs to something else
				return s.Name
			}
		}
	}
	return name
}

// comment reports whether a line is a comment, or an attribute such as #[test].
func comment(lang, l string) bool {
	l = strings.TrimSpace(l)
	if strings.HasPrefix(l, "#") {
		switch lang {
		case "php", "blade", "py", "ruby", "rust", "shell", "elixir", "graphql", "conf":
			return true
		}
		return false // #define, #region, a private field
	}
	return strings.HasPrefix(l, "//") || strings.HasPrefix(l, "/*") || strings.HasPrefix(l, "*") && (len(l) == 1 || strings.IndexByte(" */\t", l[1]) >= 0) // not *count = 1
}

func cutLine(l string) string {
	l = strings.TrimSpace(l) // white space inside stays, as the line may be copied into an edit
	if len(l) > mentionChars {
		l = strings.ToValidUTF8(l[:mentionChars], "") + "..."
	}
	return l
}

// wholeWord returns the lines that contain the word on its own, in any case when fold is set.
func wholeWord(lines []string, word string, fold bool) []int {
	var out []int
	if fold {
		word = strings.ToLower(word)
	}
	for i, l := range lines {
		if fold {
			if !mayHold(l, word) {
				continue
			}
			l = strings.ToLower(l)
		}
		for from := 0; ; {
			k := strings.Index(l[from:], word)
			if k < 0 {
				break
			}
			a, b := from+k, from+k+len(word)
			if whole(l, a, b) {
				out = append(out, i)
				break
			}
			from = b
		}
	}
	return out
}

// mayHold reports whether a line can hold a lower-case word, whatever its own
// case. It saves the copy that ToLower makes of every line. At a byte outside of
// ASCII it says yes, so it never loses a line.
func mayHold(l, word string) bool {
	if word == "" {
		return true
	}
	for i := 0; i < len(l); i++ {
		c := l[i]
		if c >= 0x80 || (c == word[0] || c|0x20 == word[0]) && i+len(word) <= len(l) && strings.EqualFold(l[i:i+len(word)], word) {
			return true
		}
	}
	return false
}

// whole reports whether no name goes on at either end of s[a:b].
func whole(s string, a, b int) bool {
	before, _ := utf8.DecodeLastRuneInString(s[:a])
	after, _ := utf8.DecodeRuneInString(s[b:])
	return !wordChar(before) && !wordChar(after)
}

func wordChar(c rune) bool { return scan.WordChar(c) }

// imports reports whether a line only brings a name into a file.
func imports(l string) bool {
	return strings.HasPrefix(l, "import ") || strings.HasPrefix(l, "use ") || strings.HasPrefix(l, "from ")
}

// split separates code from tests and orders both by relevance.
func split(all []found, rank map[string]int) (code, tests []found) {
	for _, f := range all {
		if f.file.Test {
			tests = append(tests, f)
		} else {
			code = append(code, f)
		}
	}
	place := func(f found) int {
		if r, ok := rank[f.file.Path]; ok {
			return r
		}
		return 1 << 20
	}
	sort.SliceStable(code, func(i, j int) bool { return place(code[i]) < place(code[j]) })
	return code, tests
}

func count(l []found) int {
	n := 0
	for _, f := range l {
		n += len(f.lines)
	}
	return n
}

// print writes the lines file by file. When the space gets short, the remaining
// files are still named with their line numbers, so that no file is missing. It
// reports whether the number of every line of code is there.
func (p *page) print(code, tests []found) bool {
	rest, all := 0, true
	for _, f := range code {
		rest += text.Tokens(f.file.Path) + 8
	}
	for i, f := range code {
		short := text.Tokens(f.file.Path) + 8
		rest -= short
		var b strings.Builder
		b.WriteString(text.Mask(f.file.Path))
		last := ""
		for k, m := range f.lines {
			if k == mentionLines {
				fmt.Fprintf(&b, "\n  and %d more: %s", len(f.lines)-k, numbersOf(f.lines[k:]))
				all = all && len(f.lines)-k <= mentionNumbers
				break
			}
			b.WriteString(fmt.Sprintf("\n  %d ", m.line))
			if m.in != "" && m.in != last && !strings.Contains(m.text, m.in) {
				b.WriteString("[" + text.Mask(m.in) + "] ")
			}
			last = m.in
			b.WriteString(m.text)
		}
		if text.Tokens(b.String())+rest+40 > p.left || !p.put(b.String()) {
			all = all && len(f.lines) <= mentionNumbers
			if !p.line(f.file.Path + " " + numbersOf(f.lines)) {
				p.left += 12
				p.put(fmt.Sprintf("and %d more files", len(code)-i))
				all = false
				break
			}
		}
	}
	if len(tests) > 0 {
		var s []string
		for k, f := range tests {
			if k == 8 {
				s = append(s, fmt.Sprintf("%d more", len(tests)-k))
				break
			}
			s = append(s, fmt.Sprintf("%s (%d)", f.file.Path, len(f.lines)))
		}
		p.line("tests: " + strings.Join(s, ", "))
	}
	return all
}

func numbersOf(l []mention) string {
	var s []string
	for k, m := range l {
		if k == mentionNumbers {
			s = append(s, "...")
			break
		}
		s = append(s, fmt.Sprint(m.line))
	}
	return strings.Join(s, ",")
}

// places lists the documents or config files that name the word, with line numbers.
func (ix *Index) places(word string, files []*x.File, fold bool) string {
	var s []string
	for k, f := range ix.lookup(ix.spelled(word, files), func(_ *x.File, l []string) []int { return wholeWord(l, word, fold) }) {
		if k == 4 {
			s = append(s, "and more")
			break
		}
		s = append(s, f.file.Path+":"+numbersOf(f.lines))
	}
	return strings.Join(s, ", ")
}

// outside starts a search in the files that are not indexed, and returns a
// function that waits for it and says where else the word is.
func (ix *Index) outside(word string, fold bool) func() string {
	var files []string
	finished := false
	var wg sync.WaitGroup
	wg.Add(1)
	rest, partial := ix.rest(), ix.list.Partial // the search may outlive this call
	go func() {
		defer wg.Done()
		files, finished = ix.tree.Search(rest, word, fold)
	}()
	return func() string {
		wg.Wait()
		for i, f := range files {
			files[i] = text.Mask(f)
		}
		switch {
		case !finished || partial:
			return " Files that are not indexed, such as data and generated code, were not searched."
		case len(files) > 6:
			return fmt.Sprintf(" Also in %d files that are not indexed, such as %s.", len(files), strings.Join(files[:4], ", "))
		case len(files) > 0:
			return " Also in files that are not indexed: " + strings.Join(files, ", ") + "."
		}
		return ""
	}
}

// rest returns the files that are not indexed and may be named.
func (ix *Index) rest() []string {
	out := slices.Concat(ix.list.Loose, ix.list.Large)
	for _, f := range slices.Concat(ix.list.Project, ix.list.Files) {
		if ix.files[f.Path].doc == nil {
			out = append(out, f.Path)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// wordBlock lists every line that names a symbol or an option.
// With shown, the lists that hold an option are quoted in full, because a change
// has to be made in all of them. It reports whether anything was added, and
// whether that is every line.
func (ix *Index) wordBlock(p *page, word string, rank map[string]int, shown map[int][]part) (ok, whole bool) {
	fold := word == strings.ToLower(word)
	outside := ix.outside(word, fold)
	var files []*x.File
	if fold {
		files = ix.spelled(word, ix.G.Files)
	} else {
		for _, i := range ix.holding(word) {
			files = append(files, ix.G.Files[i])
		}
	}
	code, tests := split(ix.lookup(files, func(_ *x.File, l []string) []int { return wholeWord(l, word, fold) }), rank)
	docs, conf := ix.places(word, ix.docFiles, fold), ix.places(word, ix.confFiles, fold)
	if len(code) == 0 || len(code) > mentionFiles {
		return false, false
	}
	head := fmt.Sprintf("\n== every line with %q: %d in %d code files, %d in tests", word, count(code), len(code), count(tests))
	how := "whole word, imports left out"
	if fold {
		how += ", any case"
	}
	foot := fmt.Sprintf("searched: all %d indexed files, %s.", len(ix.G.Files)+len(ix.docFiles)+len(ix.confFiles), how) + outside()
	if docs != "" {
		docs = "documents: " + docs
	}
	if conf != "" {
		docs = strings.TrimPrefix(docs+"\nconfig files: "+conf, "\n")
	}
	lists := &page{left: p.left / 2}
	if shown != nil {
		ix.lists(lists, word, code, shown)
	}
	keep := text.Tokens(foot) + text.Tokens(docs) + text.Tokens(lists.b.String()) + 4
	need := keep + text.Tokens(head)
	for _, f := range code {
		need += text.Tokens(f.file.Path+numbersOf(f.lines)) + 2
	}
	if need > p.left {
		return false, false // a part of the lines would look like all of them
	}
	p.put(head)
	p.left -= keep
	whole = p.print(code, tests)
	p.left += keep
	if docs != "" {
		p.line(docs)
	}
	p.put(foot)
	if l := strings.TrimSuffix(lists.b.String(), "\n"); l != "" {
		p.put(l)
	}
	return true, whole
}

// lists quotes the lists that contain the word, up to three.
func (ix *Index) lists(p *page, word string, code []found, shown map[int][]part) {
	n := 0
	for _, c := range code {
		i := ix.G.ByPath[c.file.Path]
		for _, l := range c.file.Lists {
			if n == 3 || l.End-l.Start > listLines || !slices.Contains(l.Items, word) {
				continue
			}
			r := part{name: l.Name, from: l.Start, to: l.End}
			src := ix.source(c.file.Path)
			if l.End > len(src) || overlaps(shown[i], r) || p.excerpt(c.file, l.Name, src, l.Start, l.End, blockTokens) == 0 { // the file may have changed since it was indexed
				continue
			}
			shown[i] = append(shown[i], r)
			n++
		}
	}
}

// numberBlock lists the lines where a number stands close to the topic, and says
// which constants hold it and who reads them.
func (ix *Index) numberBlock(p *page, number string, q []string, rank map[string]int) bool {
	topic := map[string]bool{}
	for _, w := range q {
		if w != number {
			topic[w] = true
		}
	}
	if len(topic) == 0 {
		return false
	}
	twice := ix.setTwice(number, rank)
	near := func(f *x.File, lines []string) []int {
		var out []int
		for _, n := range f.Nums[number] {
			k := int(n) - 1
			if k >= len(lines) {
				continue
			}
			here, around := map[string]bool{}, map[string]bool{}
			for j := max(0, k-2); j <= k; j++ {
				text.EachWord(lines[j], func(w string) {
					if topic[w] {
						around[w] = true
						if j == k {
							here[w] = true
						}
					}
				})
			}
			if twice[holder(f, k+1)] || len(here) > 0 && (len(around) > 1 || len(topic) == 1 || holder(f, k+1) != "") {
				out = append(out, k)
			}
		}
		return out
	}
	pick := func(all []*x.File) []*x.File {
		var out []*x.File
		for _, f := range all {
			if len(f.Nums[number]) == 0 {
				continue
			}
			if slices.ContainsFunc(f.Nums[number], func(n int32) bool { return twice[holder(f, int(n))] }) {
				out = append(out, f)
				continue
			}
			for w := range topic {
				if f.Words[w] > 0 {
					out = append(out, f)
					break
				}
			}
		}
		return out
	}
	code, tests := split(ix.lookup(pick(ix.G.Files), near), rank)
	if len(code) == 0 || len(code) > mentionFiles {
		return false
	}
	sort.SliceStable(code, func(i, j int) bool { return holds(code[i]) && !holds(code[j]) }) // what sets the value comes first
	if !p.put(fmt.Sprintf("\n== lines with %s near the topic: %d in %d code files, %d in tests (other lines with it are left out)", number, count(code), len(code), count(tests))) {
		return false
	}
	// The constants that hold the number, and the files that only read them.
	var note []string
	set := map[string][]string{}
	var names []string
	for _, f := range code {
		for _, m := range f.lines {
			if n := holder(f.file, m.line); n != "" {
				if set[n] == nil {
					names = append(names, n)
				}
				set[n] = append(set[n], fmt.Sprintf("%s:%d", f.file.Path, m.line))
			}
		}
	}
	match := func(n string) int { // topic words in the name
		k := 0
		for _, w := range text.Split(n) {
			if topic[w] {
				k++
			}
		}
		return k
	}
	sort.SliceStable(names, func(i, j int) bool { // a value that is set twice is the one that gets forgotten
		if a, b := len(set[names[i]]), len(set[names[j]]); a != b {
			return a > b
		}
		return match(names[i]) > match(names[j])
	})
	for _, n := range names[:min(2, len(names))] {
		var files []*x.File
		for _, i := range ix.holding(n) {
			files = append(files, ix.G.Files[i])
		}
		c, t := split(ix.lookup(files, func(_ *x.File, l []string) []int { return wholeWord(l, n, false) }), rank)
		var readers, own []string
		for _, f := range c {
			if slices.ContainsFunc(set[n], func(s string) bool { return strings.HasPrefix(s, f.file.Path+":") }) {
				continue
			}
			k := slices.IndexFunc(f.file.Syms, func(y x.Symbol) bool { return y.Name == n })
			if k >= 0 && !slices.ContainsFunc(f.lines, func(m mention) bool {
				return m.line == f.file.Syms[k].Start && copies(m.text, n)
			}) {
				own = append(own, fmt.Sprintf("%s:%d", f.file.Path, f.file.Syms[k].Start))
			} else {
				readers = append(readers, f.file.Path)
			}
		}
		s := fmt.Sprintf("%s is set in %s", n, strings.Join(set[n], " and "))
		if len(set[n]) > 1 {
			s += " (separate values, check each)"
		}
		if len(readers)+len(t) > 0 {
			s += fmt.Sprintf(". %d code files and %d tests use the name", len(readers), len(t))
			if len(readers) > 0 {
				s += ": " + strings.Join(readers[:min(5, len(readers))], ", ")
				if len(readers) > 5 {
					s += ", ..."
				}
			}
		}
		if len(own) > 0 {
			s += ". The same name is defined separately in " + strings.Join(own[:min(3, len(own))], ", ")
			if len(own) > 3 {
				s += fmt.Sprintf(" and %d more", len(own)-3)
			}
		}
		note = append(note, s)
	}
	keep := 0
	for _, s := range note {
		keep += text.Tokens(s) + 1
	}
	docs := ix.lookup(pick(ix.docFiles), near)
	var d []string
	for k, f := range docs {
		if k == 4 {
			d = append(d, "and more")
			break
		}
		d = append(d, f.file.Path+":"+numbersOf(f.lines))
	}
	doc := ""
	if len(d) > 0 {
		doc = "documents: " + strings.Join(d, ", ")
		keep += text.Tokens(doc) + 1
	}
	keep = min(keep, p.left/2)
	p.left -= keep
	p.print(code, tests)
	p.left += keep
	for _, s := range note {
		p.line(s)
	}
	if doc != "" {
		p.line(doc)
	}
	return true
}

// setTwice returns the constants that hold the number in more than one file, one
// of them a good match for the topic. Their names often lack the words of the topic.
func (ix *Index) setTwice(number string, rank map[string]int) map[string]bool {
	files := map[string]int{}
	near := map[string]bool{}
	for _, f := range ix.G.Files {
		if f.Test {
			continue
		}
		last := ""
		for _, n := range f.Nums[number] {
			if h := holder(f, int(n)); h != "" && h != last {
				last = h
				files[h]++
				if r, ok := rank[f.Path]; ok && r < 8 {
					near[h] = true
				}
			}
		}
	}
	out := map[string]bool{}
	for h := range near {
		out[h] = files[h] > 1 && files[h] <= 4
	}
	return out
}

// copies reports whether a line such as LIMIT = other.LIMIT only takes over the
// value of the same name. LIMIT = env.LIMIT || 60 has a value of its own.
func copies(line, name string) bool {
	m := regexp.MustCompile(`[=:]\s*((?:[\w$\\]+(?:\.|::|->))*)` + regexp.QuoteMeta(name) + `\s*(?:[;,)}]|//|#|$)`).FindStringSubmatch(line)
	return m != nil && !strings.Contains(strings.ToLower(m[1]), "env")
}
