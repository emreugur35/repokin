package index

import (
	"fmt"
	"strings"
	"testing"
)

// filler is code that no question in these tests asks for.
func filler(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "\tstep%d()\n", i)
	}
	return b.String()
}

func TestStretchOfLongFunction(t *testing.T) {
	ix := project(t, map[string]string{
		"harbor.go": "package harbor\n\n// Run opens the harbor.\nfunc Run() {\n" + filler(100) +
			"\tif crane.Load > maxCraneLoad {\n\t\tcrane.Stop()\n\t}\n" + filler(100) +
			"\tcrane.Lift(1)\n\tcrane.load(2)\n" + filler(20) + "}\n",
	})
	s := find(t, ix, "crane", "load")
	wants(t, s, "harbor.go  Run 103-108, 206-211 (inside 3-230)", // it starts with the comment
		"== harbor.go 103-108 Run (inside 3-230)\n103 ", "105 \tif crane.Load > maxCraneLoad {",
		"== harbor.go 206-211 Run (inside 3-230)\n206 ")
	if strings.Contains(s, "step50()") {
		t.Errorf("lines without a search word are quoted:\n%s", s)
	}
}

func TestNamedFunctionIsNotCutIntoStretches(t *testing.T) {
	ix := project(t, map[string]string{"harbor.go": "package harbor\n\nfunc OpenHarbor() {\n" + filler(40) + "\tgate()\n" + filler(40) + "}\n"})
	wants(t, find(t, ix, "OpenHarbor", "gate"), "harbor.go  OpenHarbor 3-85", "== harbor.go 3-85 OpenHarbor\n")
}

// A comment is a part of the function below it, for the search and for the reader.
func TestCommentBelongsToFunction(t *testing.T) {
	ix := project(t, map[string]string{"a.go": "package a\n\nfunc other() {\n\tx()\n\ty()\n}\n\n// park waits until the mooring is free.\n// It gives up after a while.\nfunc park() {\n\twait()\n\tdone()\n}\n"})
	s := find(t, ix, "mooring", "free")
	wants(t, s, "a.go  park 10-13", "== a.go 8-13 park\n8 // park waits")
	if strings.Contains(s, "lines 8-9") {
		t.Errorf("the comment is listed on its own:\n%s", s)
	}
}

func TestTableOutsideFunctions(t *testing.T) {
	var b strings.Builder
	b.WriteString("package mime\n\nvar types = map[string]string{\n")
	for i := range 300 {
		if i == 200 {
			b.WriteString("\t\"woff2\": \"font/woff2\",\n")
		}
		fmt.Fprintf(&b, "\t\"x%d\": \"type/x%d\",\n", i, i)
	}
	b.WriteString("}\n\nfunc Of(n string) string {\n\treturn types[n]\n}\n")
	ix := project(t, map[string]string{"mime.go": b.String()})
	s := find(t, ix, "woff2", "font", "type")
	i := strings.Index(s, "\n== mime.go")
	if i < 0 || !strings.Contains(s[i:], "204 \t\"woff2\": \"font/woff2\",") || strings.Contains(s[i:], "\"x20\"") {
		t.Errorf("the row is not in the quote:\n%s", s)
	}
}

// The same word in every function of the listed files says nothing about them.
func TestRareWordsDecide(t *testing.T) {
	var b strings.Builder
	b.WriteString("package order\n")
	for i := range 30 {
		fmt.Fprintf(&b, "\nfunc order%c() {\n\torder.Save()\n\torder.Send()\n\torder.Log()\n}\n", 'A'+i%26)
	}
	b.WriteString("\nfunc later() {\n\tif expired {\n\t\torder.Drop()\n\t}\n}\n")
	ix := project(t, map[string]string{"order.go": b.String()})
	wants(t, find(t, ix, "order", "expired"), "order.go  later 183-187")
}

// Parts come from several files, file by file and in the order of their lines.
func TestQuotesFromSeveralFiles(t *testing.T) {
	files := map[string]string{}
	for i := range 6 {
		files[fmt.Sprintf("pier%d.go", i)] = "package pier\n\nfunc dockShip() {\n\tship.Dock()\n" + filler(8) + "}\n\nfunc unused() {\n" + filler(8) + "}\n\nfunc leaveDock() {\n\tship.Leave()\n" + filler(8) + "}\n"
	}
	ix := project(t, files)
	s := find(t, ix, "ship", "dock")
	seen, last, line, n := map[string]bool{}, "", 0, 0
	for _, l := range strings.Split(s, "\n") {
		m := head.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		n++
		var at int
		fmt.Sscan(m[2], &at)
		if m[1] == last && at <= line || m[1] != last && seen[m[1]] {
			t.Errorf("%s %d comes after %s %d", m[1], at, last, line)
		}
		last, line, seen[m[1]] = m[1], at, true
	}
	if len(seen) < 5 || n <= len(seen) {
		t.Errorf("%d quotes of %d files:\n%s", n, len(seen), s)
	}
}

func TestLabels(t *testing.T) {
	got := labels([]part{{name: "Open", at: "3-9"}, {at: "40-50"}, {name: "Run", at: "70-80", in: "60-190"}, {name: "Open", at: "12-20"}, {at: "31"}, {name: "Run", at: "150-160", in: "60-190"}})
	if want := "Open 3-9, 12-20, lines 40-50, 31, Run 70-80, 150-160 (inside 60-190)"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := labels([]part{{at: "31"}}); got != "line 31" {
		t.Errorf("got %s", got)
	}
}

// The line below a quote names other functions of the file, not its own overloads.
func TestOverloadsAreNotHelpers(t *testing.T) {
	ix := project(t, map[string]string{"Pier.java": "class Pier {\n  void dockShip(int a) {\n    checkDepth(a);\n    dockShip(a, 0);\n  }\n\n  void checkDepth(int a) {\n    sonar(a);\n    sonar(a);\n  }\n\n  void dockShip(int a, int b) {\n    lower(a);\n    lower(b);\n  }\n}\n"})
	s := find(t, ix, "ship", "dock")
	wants(t, s, "dockShip 2-5, 12-15", "used above, same file: 7-10 checkDepth\n")
	if strings.Contains(s, "| 12-15 dockShip") {
		t.Errorf("an overload is named as a helper:\n%s", s)
	}
}

func TestAlike(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"rotate", "rotation", true},
		{"deserialize", "deserialization", true},
		{"auth", "authentication", true},
		{"valid", "validate", true},
		{"config", "configuration", true},
		{"set", "setting", false},
		{"reader", "header", false},
		{"internal", "interval", false},
		{"", "order", false},
	} {
		if alike(c.a, c.b) != c.want || alike(c.b, c.a) != c.want {
			t.Errorf("%s and %s: want %v", c.a, c.b, c.want)
		}
	}
}

// Generated code can nest long functions without end. The answer must still come.
func TestManyNestedFunctions(t *testing.T) {
	var b strings.Builder
	for i := range 3000 {
		fmt.Fprintf(&b, "function openGate%d() {\n  gate.open(%d)\n", i, i)
	}
	b.WriteString(strings.Repeat("}\n", 3000))
	ix := project(t, map[string]string{"nested.js": b.String()})
	wants(t, find(t, ix, "gate", "open"), "nested.js  ")
}
