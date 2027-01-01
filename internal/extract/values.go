package extract

import (
	"regexp"
	"strings"
)

// List is a named group of string values, such as the options of a setting.
type List struct {
	Name       string
	Start, End int
	Items      []string // lower case, without repeats
}

var listItem = regexp.MustCompile("['\"`]([A-Za-z][\\w.\\-]{1,40})['\"`]")

// values collects the lists and the numbers of a file. Both appear in several
// places of a project without any import between them.
func values(f *File, src string) {
	if f.Lang == "doc" || f.Lang == "css" || f.Lang == "template" {
		f.Nums = numbers(src)
		return
	}
	var lines []string
	for _, s := range f.Syms {
		if s.End-s.Start > 80 || s.Kind == "func" {
			continue
		}
		if lines == nil {
			lines = strings.Split(src, "\n")
		}
		if s.Kind == "class" && !strings.Contains(lines[s.Start-1], "enum ") {
			continue
		}
		seen := map[string]bool{}
		var items []string
		for _, l := range lines[s.Start-1 : min(s.End, len(lines))] {
			if strings.IndexByte(l, '\'') < 0 && strings.IndexByte(l, '"') < 0 && strings.IndexByte(l, '`') < 0 {
				continue
			}
			for _, m := range listItem.FindAllStringSubmatch(l, 60) {
				if v := strings.ToLower(m[1]); !seen[v] {
					seen[v] = true
					items = append(items, v)
				}
			}
		}
		if len(items) >= 3 && len(items) <= 60 {
			f.Lists = append(f.Lists, List{s.Name, s.Start, s.End, items})
		}
	}
	f.Nums = numbers(src)
}

var numberWords = map[string]string{"two": "2", "three": "3", "four": "4", "five": "5", "six": "6", "seven": "7", "eight": "8", "nine": "9", "ten": "10"}

// numbers records the lines of whole numbers that stand on their own. Versions,
// decimals, percentages, times and parts of names are left out.
func numbers(src string) map[string][]int32 {
	var out map[string][]int32
	line := int32(1)
	add := func(n string) {
		if out == nil {
			out = map[string][]int32{}
		}
		if l := out[n]; len(l) < 40 && (len(l) == 0 || l[len(l)-1] != line) {
			out[n] = append(l, line)
		}
	}
	for i := 0; i < len(src); i++ {
		c := src[i]
		if c == '\n' {
			line++
			continue
		}
		if !word(c) {
			continue
		}
		a := i
		for i++; i < len(src) && word(src[i]); i++ {
		}
		w := src[a:i]
		i--
		if c < '0' || c > '9' {
			if len(w) >= 3 && len(w) <= 5 && strings.IndexByte("tfsenTFSEN", c) >= 0 {
				var low [5]byte
				for k := range len(w) {
					low[k] = w[k] | 0x20
				}
				if n := numberWords[string(low[:len(w)])]; n != "" {
					add(n)
				}
			}
			continue
		}
		if strings.Trim(w, "0123456789") != "" {
			continue
		}
		if len(w) > 6 || len(w) > 1 && w[0] == '0' {
			continue
		}
		if a > 0 && strings.IndexByte(".#:%$,", src[a-1]) >= 0 && (src[a-1] != ':' && src[a-1] != ',' || a > 1 && src[a-2] >= '0' && src[a-2] <= '9') {
			continue
		}
		if e := a + len(w); e+1 < len(src) && (src[e] == '%' || (src[e] == '.' || src[e] == ':' || src[e] == ',') && src[e+1] >= '0' && src[e+1] <= '9') {
			continue
		}
		add(w)
	}
	return out
}
