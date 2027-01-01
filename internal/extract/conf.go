package extract

import (
	"path"
	"regexp"
	"strings"
)

// Files that are no program code but hold the answer to many questions: build
// files, settings, workflows, translations. Their language is "conf".
var (
	confNames = wordSet("Makefile|GNUmakefile|Dockerfile|Containerfile|Earthfile|Vagrantfile|Jenkinsfile|Procfile|Justfile|justfile|Rakefile|Gemfile|Podfile|Brewfile|Fastfile|Appfile|Caddyfile|Tiltfile|CMakeLists.txt|PublicAPI.Shipped.txt|PublicAPI.Unshipped.txt")
	confExt   = wordSet(".yml|.yaml|.toml|.ini|.cfg|.conf|.properties|.gradle|.cmake|.mk|.tf|.hcl|.nix|.json|.jsonc|.json5|.xml|.csproj|.fsproj|.vbproj|.props|.targets|.config|.plist|.entitlements|.pro|.gemspec|.podspec|.iss|.neon|.prisma|.arb|.sql")
)

// envSample matches .env.example and its relatives. A file called .env holds real values.
var envSample = regexp.MustCompile(`(?i)^(?:[\w\-]*\.)?env\.(?:example|sample|dist|template|tpl)$`)

// EnvSample reports whether a file shows which variables exist without real values.
func EnvSample(p string) bool { return envSample.MatchString(path.Base(p)) }

// script matches programs and shell completions without an extension.
var script = regexp.MustCompile(`(?:^|/)(?:bin|exe|scripts?|completions?)/[\w\-]+$`)

// confLang is Lang for names that the extension does not explain.
func confLang(p string) string {
	b := path.Base(p)
	switch {
	case confExt[strings.ToLower(path.Ext(p))], confNames[b], EnvSample(p), strings.HasPrefix(b, "Dockerfile.") && !strings.HasSuffix(b, "ignore"), strings.HasPrefix(b, "requirements") && strings.HasSuffix(b, ".txt"):
		return "conf"
	case strings.HasSuffix(b, ".txt") && docFolder.MatchString(p):
		return "doc"
	case script.MatchString(p):
		return "script"
	}
	return ""
}

// docFolder is where a .txt file is a document.
var docFolder = regexp.MustCompile(`(?:^|/)(?:docs?|documentation)/`)

var (
	shebang  = regexp.MustCompile(`^#!\s*\S*/(?:env\s+(?:-\S+\s+)*)?([a-z]+)`)
	programs = map[string]string{"sh": "shell", "bash": "shell", "zsh": "shell", "dash": "shell", "ksh": "shell", "php": "php", "python": "py", "ruby": "ruby", "node": "js", "lua": "lua"}
)

// scriptLang tells the language of a program without an extension from its first line.
func scriptLang(src string) string {
	if strings.HasPrefix(src, "#compdef") {
		return "shell"
	}
	if m := shebang.FindStringSubmatch(src[:min(len(src), 200)]); m != nil {
		return programs[m[1]]
	}
	return ""
}

var (
	madeBy = regexp.MustCompile(`(?i)do not (?:edit|modify)|@generated|(?:auto|automatically)[- ]?generated|this file (?:is|was) generated`)
	sbom   = regexp.MustCompile(`"(?:bomFormat|spdxVersion|@context)"`)
)

var (
	kindSecret = regexp.MustCompile(`(?:^|[\s{,])["']?kind["']?\s*:\s*["']?Secret["']?\s*(?:[,}#].*)?$`)
	dataOf     = regexp.MustCompile(`(?:^|[\s{,])["']?(?:data|stringData)["']?\s*:`)
)

// manifest reports whether a file holds a Secret of Kubernetes with its data, also inside of a list.
func manifest(src string) bool {
	if !strings.Contains(src, "Secret") || !strings.Contains(src, "ata") {
		return false
	}
	kind, data := false, false
	for l := range strings.Lines(src) {
		l = strings.TrimRight(l, "\r\n")
		kind = kind || strings.Contains(l, "Secret") && kindSecret.MatchString(l)
		data = data || strings.Contains(l, "ata") && dataOf.MatchString(l)
	}
	return kind && data
}

// maxConf is the size from which a settings file is data.
const maxConf = 130_000

// Data reports whether a file of the language "conf" holds data, secrets or the
// output of a program instead of something that a person wrote.
func Data(p, src string) bool {
	head := src[:min(len(src), 600)]
	if len(src) > maxConf && !strings.HasSuffix(p, ".yml") && !strings.HasSuffix(p, ".yaml") || madeBy.MatchString(head) || len(src) > 2000 && len(src)/(strings.Count(src, "\n")+1) > 160 {
		return true
	}
	if manifest(src) {
		return true
	}
	switch strings.ToLower(path.Ext(p)) {
	case ".json", ".jsonc", ".json5", ".arb":
		return !strings.HasPrefix(strings.TrimSpace(stripComments(head)), "{") || sbom.MatchString(head)
	case ".yml", ".yaml":
		return strings.Contains(src, "\nsops:")
	case ".sql":
		return rows(src)
	}
	return false
}

// stripComments removes the comments at the start of a file.
func stripComments(s string) string {
	for {
		s = strings.TrimSpace(s)
		if !strings.HasPrefix(s, "//") {
			return s
		}
		_, s, _ = strings.Cut(s, "\n")
	}
}

// rows reports whether SQL holds the rows of a table.
func rows(src string) bool {
	for _, l := range strings.Split(strings.ToLower(src), "\n") {
		l = strings.TrimSpace(l)
		if strings.Contains(l, "schema_migrations") { // the versions at the end of every structure.sql
			continue
		}
		if strings.HasPrefix(l, "copy ") && strings.Contains(l, "from stdin") || (strings.HasPrefix(l+" ", "insert into ") || strings.HasPrefix(l+" ", "replace into ")) && !strings.Contains(l, "$1") && !strings.Contains(l, "select") {
			return true
		}
	}
	return false
}
