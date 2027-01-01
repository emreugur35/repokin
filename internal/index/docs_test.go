package index

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// A document that names the files of the project is quoted in full. One for users
// costs a line and a short passage.
func TestTwoKindsOfDocuments(t *testing.T) {
	var b strings.Builder
	b.WriteString("# Tides\n\nWhat a tide is.\n")
	for i := range 30 {
		fmt.Fprintf(&b, "\n## Chapter %d\n\nA calm sea needs no more words than these.\n", i)
	}
	b.WriteString("\n## Ask for a tide {: #ask }\n\nRun `harbor tide --height 3`.\n")
	files := map[string]string{"docs/tides.md": b.String(), "port/tide.go": "package port\n\nfunc tideHeight() int { return 3 }\n",
		"port/sea.go": "package port\n\nfunc sea() {}\n", "port/ship.go": "package port\n\nfunc ship() {}\n"}
	s := find(t, project(t, files), "tide height")
	wants(t, s, "doc: docs/tides.md  Ask for a tide 125-127", "== docs/tides.md 125-127 Ask for a tide\n", "127 Run `harbor tide --height 3`.")
	if strings.Contains(s, "Chapter") {
		t.Errorf("more than the passage is quoted:\n%s", s)
	}
	files["docs/tides.md"] += "\nThe code is in port/tide.go, `port/sea.go` and ../port/ship.go.\n"
	s = find(t, project(t, files), "tide height")
	wants(t, s, "== docs/tides.md 1-130\n", "## Chapter 7")
}

// A change of an option has to be made in all of these, so they are named with their lines.
func TestDocumentsWithAnOption(t *testing.T) {
	ix := project(t, map[string]string{
		"README.md":               "# Harbor\n\nIt moves ships.\n\n## Options\n\n--berth-depth sets the depth of a berth.\n",
		"doc/harbor.1":            ".TH HARBOR 1\n.SH NAME\nharbor \\- moves ships\n.SH OPTIONS\n.TP\n.B \\-\\-tide\nHeight of the tide.\n.TP\n.BI \"\\-\\-berth\\-depth \" metres\nDepth of a berth.\n.TP\n.B \\-\\-wind\nWind.\n",
		"docs/usage.rst":          "Usage\n=====\n\nCall it.\n\nBerth depth\n-----------\n\nThe depth of a berth is in metres.\n\nWind\n----\n\nIn knots.\n",
		".github/CONTRIBUTING.md": "# Berth depth\n\nThe berth depth option is popular.\n",
		"logs/harbor.log.1":       "berth depth 12\n",
		"cli.go":                  "package main\n\nvar berthDepth = option(\"berth-depth\")\n\nfunc dredge() int { return berthDepth }\n",
		"tide.go":                 "package main\n\nfunc tide() {}\n",
	})
	s := find(t, ix, "--berth-depth", "centimetres")
	wants(t, s, "doc: README.md  Options 5-7", "doc: doc/harbor.1  --berth-depth metres 8-10", "doc: docs/usage.rst  Berth depth 6-9")
	if strings.Contains(s, "CONTRIBUTING") || strings.Contains(s, "log.1") {
		t.Errorf("%s", s)
	}
	if s := find(t, ix, "tide gauge dredge pilot buoy"); strings.Contains(s, "README") {
		t.Errorf("a document without the topic is listed:\n%s", s)
	}
}

func TestTitle(t *testing.T) {
	for in, want := range map[string]string{
		"`EMAIL_HOST` {: #EMAIL_HOST }":      "EMAIL_HOST",
		"<a id=\"r8\"></a> Android  - R8":    "Android - R8",
		"See [the guide](https://a.example)": "See the guide",
		"A " + strings.Repeat("long ", 20):   "A long long long long long long long long long lon...",
		"password: hunter2hunter2":           "password: [masked]",
	} {
		if got := title(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	at := time.Now()
	title(strings.Repeat("[`<{:", 80_000))
	if d := time.Since(at); d > time.Second {
		t.Errorf("a long heading took %v", d)
	}
}

// The list spends its space on the first files. The weaker ones get one place each.
func TestListGetsShorter(t *testing.T) {
	files := map[string]string{}
	for i := range 30 {
		var b strings.Builder
		fmt.Fprintf(&b, "package port%02d\n\n", i)
		for k := range 6 {
			fmt.Fprintf(&b, "func anchor%c() {\n\tanchor()\n\tchain()\n}\n\n", 'A'+k)
		}
		files[fmt.Sprintf("port%02d/a%02d.go", i, i)] = b.String()
	}
	s := find(t, project(t, files), "anchor chain")
	wants(t, s, "port00/a00.go  anchorA 3-6, anchorB 8-11, anchorC 13-16, anchorD 18-21, anchorE 23-26\n",
		"port06/a06.go  anchorA 3-6, anchorB 8-11, anchorC 13-16\n", "port10/a10.go  anchorA 3-6\n", "weaker matches: port20/a20.go:3-6 ", " port29/a29.go\n")
}
