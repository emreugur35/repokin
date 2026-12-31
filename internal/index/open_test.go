package index

import (
	"strings"
	"testing"
)

// The fields of a long class belong to no function, and a table of contents
// names every topic without saying anything about it.
func TestLinesOutsideFunctions(t *testing.T) {
	r := repo{t, t.TempDir()}
	r.git("init", "-q")
	var b strings.Builder
	b.WriteString("package shop;\n\nimport shop.berth.Harbor;\n\npublic class Vessel {\n")
	b.WriteString("    @Column(length = 40)\n    private String berth;\n\n")
	for range 20 {
		b.WriteString("    public int other() {\n        return 1;\n    }\n\n")
	}
	b.WriteString("}\n")
	r.write("src/Vessel.java", b.String())
	r.write("cmd/berth.go", "package cmd\n\nimport (\n\t\"fmt\"\n\t\"example.com/berth\"\n)\n\nfunc Print() {\n\tfmt.Println(berth.All)\n}\n")
	r.write("docs/guide.md", "# Guide\n\n## Contents\n\n- [Berth](#berth)\n- [Berth length](#berth-length)\n- [Berth plan](#berth-plan)\n- [Berth depth](#berth-depth)\n- [Berth crane](#berth-crane)\n\n## Berth length\n\nA berth is 40 long.\n"+strings.Repeat("\n## Other\n\nNothing here says anything about the topic in question.\n", 150))
	ix, err := Open(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	s := find(t, ix, "berth length")
	wants(t, s, "src/Vessel.java  lines 5-7", "7     private String berth;", "A berth is 40 long.")
	if strings.Contains(s, "(#berth-plan)") {
		t.Errorf("the table of contents is quoted:\n%s", s)
	}
	if strings.Contains(s, "cmd/berth.go  lines") {
		t.Errorf("an import block is listed:\n%s", s)
	}
}
