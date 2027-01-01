package text

import (
	"regexp"
	"strings"
)

// Settings give values in more ways than code and documents: without quotes, as the
// text of an element, and on another line than the name.
var (
	setting = regexp.MustCompile(`(?im)^([^\w\n]*(?:(?:export|env|arg)\s+)?[\w.\-]*(?:pass|pwd|secret|token|credential|salt|dsn|(?:api|private|access|auth|app|account|encryption|signing|master|license|storage|jwt|hmac)[_.\-]?key|(?-i:[A-Z0-9]_KEY))[\w.\-]*["']?\s*[:=]\s*["']?)([^\s"'${}<>%]{8,})`)
	// A password can be shorter than that.
	short = regexp.MustCompile(`(?im)^([^\w\n]*(?:(?:export|env|arg)\s+)?(?:[\w.\-]*(?:password|passwd|pwd|[_.\-]pass)|pass)["']?\s*[:=]\s*["']?)([^\s"'${}<>%*\[]{4,7})(?:["',;\s]|$)`)
	// <password>x</password>, key="password" value="x", "name": "password", "value": "x" and <key>password</key><string>x</string>.
	element   = regexp.MustCompile(`(?i)(<[\w.:\-]*(?:pass(?:word|phrase)?|pwd|secret|token|key|credential)(?:\s[^<>]*)?>\s*(?:<!\[CDATA\[)?)([^<>${}\s]{6,})`)
	attribute = regexp.MustCompile(`(?i)((?:key|name)["']?\s*[:=]\s*["']?[\w.:\-]*(?:pass(?:word)?|pwd|secret|token|key)["']?(?:\s+(?:\w+="[^"]*"\s*)*(?:value="|>)|>|\s*,\s*["']?value["']?\s*:\s*["']?))([^"'<${}\s][^"'<${}]{5,})`)
	entry     = regexp.MustCompile(`(?i)(<key>[\w.:\-]*(?:pass(?:word)?|pwd|secret|token|key)</key>\s*<string>)([^<${}]{6,})`)
	machine   = regexp.MustCompile(`(?i)((?:validation|decryption)Key=")[0-9a-f]{32,}`)
	// CREATE USER x IDENTIFIED BY 'x', and ENV DB_PASSWORD x of a Dockerfile.
	login = regexp.MustCompile(`(?i)(\b(?:identified by|password)\s*=?\s*N?'|^\s*ENV\s+\w*(?:PASS|PASSWORD|SECRET|TOKEN|KEY)\s+)([^\s'"$]{4,})`)
	// Password=x; in a connection string, where the rest may be seen.
	connect = regexp.MustCompile(`(?i)(\b(?:password|pwd)\s*=\s*)[^;"'$\[\s{<%(][^;"'$\[]{2,};`)

	pass    = regexp.MustCompile(`(?i)pass(?:word|phrase)`)
	version = regexp.MustCompile(`^[~^<>=v]*\d+(?:\.[\dx*]+)+(?:[.\-+][a-zA-Z]+[\w.\-]*)?[,;]?$`)
	about   = regexp.MustCompile(`(?i)(?:[_.\-](?:file|path|dir|ttl|url|uri|timeout|version|expiry|expires|expiration|lifetime|length|algorithm|type)|version)["']?\s*[:=]\s*["']?$`)
	plainly = regexp.MustCompile(`(?i)^(?:true|false|null|none|nil|yes|string|text|object|required|optional|allow|deny|never|always|empty|inherit|write|read|error)[,;)]*$`)
)

// MaskConf is Mask for settings.
func MaskConf(s string) string {
	if at := strings.IndexByte(s, ';'); at > 0 {
		s = connect.ReplaceAllString(s, "${1}[masked];")
	}
	if s = Mask(s); speaks(s) < 0 {
		return s
	}
	s = login.ReplaceAllString(s, "${1}[masked]")
	if strings.Contains(s, "<") || strings.Contains(s, ",") || strings.Contains(s, "value") {
		s = machine.ReplaceAllString(s, "${1}[masked]")
		for _, r := range [...]*regexp.Regexp{element, attribute, entry} {
			s = keepWords(r, s)
		}
	}
	return keepWords(short, keepWords(setting, s))
}

// keepWords hides the values that a pattern finds unless they are made of plain words, as
// in "cache-key: modules", or say something about a credential, as in TOKEN_TTL.
func keepWords(r *regexp.Regexp, s string) string {
	return r.ReplaceAllStringFunc(s, func(m string) string {
		g := r.FindStringSubmatch(m)
		hide := strings.ContainsAny(g[2], "0123456789") || pass.MatchString(g[1])
		if r == short {
			hide = !plainly.MatchString(g[2])
		}
		if !hide || version.MatchString(g[2]) || about.MatchString(g[1]) {
			return m
		}
		return g[1] + "[masked]" + m[len(g[1])+len(g[2]):]
	})
}

var (
	sets = regexp.MustCompile(`^[\s\-{]*(?:export\s+)?["']?[\w.\-]+["']?\s*[:=]`)
	// The two halves of a pair such as "name: x" and "value: y", on lines of their own.
	half  = regexp.MustCompile(`(?i)^[\s\-{]*["']?(?:name|key)["']?\s*[:=]\s*["']?([\w.\-]+)["']?\s*,?\s*$|^\s*<(?:key|name)>([\w.\-]+)</(?:key|name)>\s*$|^\s*<\w+\s+(?:key|name)="([\w.\-]+)">\s*$`)
	other = regexp.MustCompile(`(?i)^[\s\-{]*["']?(?:value|plain(?:text)?)["']?\s*[:=]\s*["']?|^\s*<(?:string|value)>`)
	// A name whose value is on the lines below: a list, a block, or a line that goes on.
	opens = regexp.MustCompile(`^[\s\-{]*["']?([\w.\-]+)["']?\s*[:=]\s*(?:[|>][+\-\d]*|"""|'''|\\|[\[{(]+)?\s*$|^\s*<([\w.:\-]+)(?:\s[^<>]*)?>\s*$|^\s*variable\s+"?([\w\-]+)"?\s*\{\s*$`)
	list  = regexp.MustCompile(`^[\s\-{]*["']?([\w.\-]+)["']?\s*[:=]\s*\[`)
	item  = regexp.MustCompile(`[^\s"',\[\]{}()<>$%]{6,}`)
	own   = regexp.MustCompile(`(?i)^[\s\-{]*["']?(key|value|default|plain(?:text)?)["']?\s*[:=]\s*["']?`)
)

// farLines is how far above a value its name is looked for, and wide the length of a
// line from which it holds data.
const farLines, wide = 40, 1000

// MaskLine is MaskConf for line i of a file, which may have been cut. It hides a value also
// when its name stands on another line.
func MaskLine(line string, lines []string, i int) string {
	if m := list.FindStringSubmatchIndex(line); m != nil {
		line = line[:m[1]] + hideItems(line[m[2]:m[3]], line[m[1]:])
	}
	out := MaskConf(line)
	if out != line || !strings.ContainsAny(line, "0123456789") && !strings.ContainsAny(line, "\"'>") {
		return out
	}
	if m := other.FindStringIndex(line); m != nil {
		for _, k := range [...]int{i - 1, i + 1} {
			if k < 0 || k >= len(lines) || len(lines[k]) > wide {
				continue
			}
			if n := half.FindStringSubmatch(lines[k]); n != nil {
				return line[:m[1]] + hideValue(n[1]+n[2]+n[3], line[m[1]:])
			}
		}
	}
	m := own.FindStringSubmatchIndex(line)
	if m == nil && sets.MatchString(line) {
		return out
	}
	above := nameAbove(line, lines, i)
	switch {
	case above == "":
		return out
	case m != nil: // "jwt": { "key": x }
		if n := line[m[2]:m[3]]; strings.EqualFold(n, "key") {
			above += "_" + n
		}
		return line[:m[1]] + hideValue(above, line[m[1]:])
	}
	return hideItems(above, line)
}

// hideValue hides the value at the start of a text when the name makes it a credential.
func hideValue(name, s string) string {
	end := strings.IndexAny(s, "\"'<")
	if end < 0 {
		end = len(strings.TrimRight(s, " \t,}"))
	}
	if v := s[:end]; v == "" || strings.ContainsAny(v, "${}") || !strings.Contains(MaskConf(name+"="+v), "[masked]") {
		return s
	}
	return "[masked]" + s[end:]
}

// hideItems does the same for the values of a list. A list of secrets often holds only
// their names, so a value must look like one.
func hideItems(name, s string) string {
	return item.ReplaceAllStringFunc(s, func(v string) string {
		drawn := mixed(v) || len(v) >= 8 && strings.ContainsAny(v, "0123456789") && !strings.ContainsAny(v, "_-./:@")
		if (drawn || pass.MatchString(name)) && strings.Contains(MaskConf(name+"="+v), "[masked]") {
			return "[masked]"
		}
		return v
	})
}

// nameAbove returns the name under which a line stands, or "".
func nameAbove(line string, lines []string, i int) string {
	depth := func(s string) int { return len(s) - len(strings.TrimLeft(s, " \t")) }
	d, dash := depth(line), strings.HasPrefix(strings.TrimSpace(line), "- ")
	for k := i - 1; k >= 0 && k > i-farLines; k-- {
		l := strings.TrimSpace(lines[k])
		if l == "" || len(l) > wide {
			continue
		}
		if k < i-1 && depth(lines[k]) >= d && !(dash && depth(lines[k]) == d && !strings.HasPrefix(l, "- ")) {
			continue
		}
		if m := opens.FindStringSubmatch(lines[k]); m != nil {
			return m[1] + m[2] + m[3]
		}
		if k < i-1 || depth(lines[k]) < d {
			return ""
		}
	}
	return ""
}
