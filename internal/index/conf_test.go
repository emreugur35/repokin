package index

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"repokin/internal/scan"
)

const workflow = `name: Release
on:
  release:
    types: [published]
jobs:
  publish:
    runs-on: ubuntu-latest
    permissions:
      contents: read
      id-token: write
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-node@v4
        with:
          node-version: 22
          cache: npm
      - run: npm ci
      - run: npm run build
      # Nobody may publish a tag by hand.
      - name: Verify tag
        run: |
          if [ "$TAG" != "$COMPUTED" ]; then
            echo "the tag does not match the computed version"
            exit 1
          fi
      - name: Upload package
        run: make upload
        env:
          REGISTRY_TOKEN: hunter2hunter2
      - name: Attach notes
        uses: softprops/action-gh-release@v2
        with:
          body_path: NOTES.md
          draft: false
          prerelease: false
          files: dist/*.tgz
  notify:
    runs-on: ubuntu-latest
    steps:
      - run: ./scripts/mail.sh
`

func confShop(t *testing.T) *Index {
	files := map[string]string{
		".github/workflows/release.yml": workflow,
		"package.json":                  "{\n  \"name\": \"shop\",\n  \"scripts\": {\n    \"build\": \"vite build\"\n  },\n  \"engines\": {\n    \"node\": \">= 18\"\n  }\n}\n",
		"package-lock.json":             "{\n  \"name\": \"shop\",\n  \"engines\": {}\n}\n",
		"Makefile":                      "VERSION := 1\n\nupload: build\n\t./scripts/upload.sh dist/*.tgz\n\nbuild:\n\tnpm run build\n",
		"docker/.env.example":           "# Mail\nMAIL_HOST=localhost\nMAIL_TIMEOUT=30\nMAIL_PASSWORD=hunter2hunter2\nSTRIPE_KEY=abcdef123456\n",
		".env":                          "MAIL_HOST=real.example.com\n",
		"src/mail.ts":                   "export function sendMail(host: string) {\n  const transport = connect(host)\n  transport.send()\n  return transport\n}\n",
		"src/order.ts":                  "import { sendMail } from './mail'\n\nexport function placeOrder(cart: Cart) {\n  sendMail('localhost')\n  return cart.total\n}\n",
		"tests/fixtures/mail.yml":       "mail: fixture\n",
	}
	for _, l := range []string{"de", "en", "fr", "tr", "pt-BR"} {
		files["lang/"+l+"/cart.json"] = "{\n  \"cart\": {\n    \"empty\": \"The basket holds nothing yet (" + l + ")\"\n  }\n}\n"
	}
	for i := range 20 {
		files[fmt.Sprintf("bench/run%d.json", i)] = "{\n  \"upload\": 1\n}\n"
	}
	return project(t, files)
}

func TestConfigFilesAnswer(t *testing.T) {
	ix, again := confShop(t), confShop(t)
	for _, c := range []struct {
		ask  []string
		want []string
	}{
		{[]string{"tag does not match the computed version"}, []string{"config: .github/workflows/release.yml  Verify tag 19-25", "== .github/workflows/release.yml 19-25 Verify tag\n19       # Nobody may publish a tag by hand.\n"}},
		{[]string{"engines", "node version", "package.json"}, []string{"== package.json 1-9", "7     \"node\": \">= 18\""}},
		{[]string{"upload target", "Makefile"}, []string{"== Makefile 1-7", "3 upload: build"}},
		{[]string{"mail timeout"}, []string{"== docker/.env.example 1-5", "MAIL_TIMEOUT=30", "MAIL_PASSWORD=[masked]", "STRIPE_KEY=[masked]"}},
		{[]string{"basket holds nothing"}, []string{"config: lang/en/cart.json  cart 1-5  (one of 5 languages)", "== lang/en/cart.json 1-5"}},
		{[]string{"registry token upload package"}, []string{"REGISTRY_TOKEN: [masked]"}},
	} {
		s := find(t, ix, c.ask...)
		wants(t, s, c.want...)
		if find(t, again, c.ask...) != s {
			t.Errorf("%v: another answer the second time", c.ask)
		}
		for _, no := range []string{"hunter2", "abcdef123456", "real.example.com", "package-lock", "fixture", "bench/", "lang/de", "pt-BR"} {
			if strings.Contains(s, no) {
				t.Errorf("%v: %q in\n%s", c.ask, no, s)
			}
		}
	}
	if s := find(t, ix, "placeOrder", "sendMail", "transport"); strings.Contains(s, "== docker") || strings.Contains(s, "== package.json") || !strings.Contains(s, "== src/order.ts") {
		t.Errorf("a question about code got settings:\n%s", s)
	}
}

// A short file is quoted whole, but not its licence.
func TestLicenceIsNotQuoted(t *testing.T) {
	ix := project(t, map[string]string{"a.go": "package a\n", "res/values/strings.xml": "<?xml version=\"1.0\"?>\n<!--\n  Copyright of nobody\n-->\n<resources>\n  <string name=\"basket_empty\">Your basket is empty</string>\n</resources>\n"})
	s := find(t, ix, "basket is empty")
	wants(t, s, "== res/values/strings.xml 5-7 resources", "6   <string name=")
	if strings.Contains(s, "Copyright") {
		t.Errorf("%s", s)
	}
}

// What the answers say about the search has to hold for the config files too.
func TestConfigFilesInStatements(t *testing.T) {
	r, ix := harbor(t)
	r.write("config/ports.yml", "open:\n  - suez\n  - corinth\n")
	s := find(t, ix, "Corinth", "guest", "login")
	wants(t, s, "documents: docs/passages.md:3\nconfig files: config/ports.yml:3\n", "searched: all 9 indexed files", "not indexed: public/llms.txt")
	s, err := ix.Outline("config/ports.yml", 0)
	if err != nil {
		t.Fatal(err)
	}
	wants(t, s, "1-3 open")
	if _, err := ix.Related("config/ports.yml", "", 0); err == nil || !strings.Contains(err.Error(), "is a config file") {
		t.Error(err)
	}
}

func TestBlocks(t *testing.T) {
	for _, c := range []struct{ file, src, want string }{
		{"a.yml", "jobs:\n  steps:\n  - name: a\n    run: b\n\n  - name: c\nend: 1\n", "1-6 2-6 3-4 4-4 6-6 7-7"},
		{"b.yml", "on:\n  # one\n  - a\n  # two\n  - b\n", "1-5 2-2 3-3 4-4 5-5"},
		{"a.json", "{\n  \"a\": {\n    \"b\": 1\n  },\n  \"c\": [\n    2\n  ]\n}\n", "1-8 2-4 3-3 5-7 6-6"},
		{"pom.xml", "<project>\n  <plugin>\n    <id>x</id>\n  </plugin>\n</project>\n", "1-5 2-4 3-3"},
		{"a.toml", "[package]\nname = 1\n\n[lib]\npath = 2\n", "1-2 2-2 4-5 5-5"},
		{"Makefile", "all: a\n\tgo build\n\ntest:\n\tgo test\n", "1-2 2-2 4-5 5-5"},
		{"Dockerfile", "FROM a AS x\nRUN b\nFROM c\nRUN d\n", "1-2 2-2 3-4 4-4"},
		{"CMakeLists.txt", "if (A)\n  set(B 1)\nelse ()\n  set(B 2)\nendif ()\nset(C 1)\n", "1-5 2-2 4-4 6-6"},
		{"schema.sql", "CREATE TABLE a (\n  id int\n);\nCREATE TABLE b (\n  id int\n);\n", "1-3 2-2 4-6 5-5"},
	} {
		var got []string
		for _, b := range blocks(c.file, strings.Split(c.src, "\n")) {
			got = append(got, fmt.Sprintf("%d-%d", b.from+1, b.to+1))
		}
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("%s: %s, want %s", c.file, s, c.want)
		}
	}
}

func TestTitles(t *testing.T) {
	for src, want := range map[string]string{
		"  - name: \"Build it\"": "Build it", "{\n  \"scripts\": {": "scripts", "<id>shop</id>": "id shop", "# Mail\nHOST=a": "HOST=a", "# Mail\n#": "Mail", "}\n": "", "\"\"\n[]\n.\n- \n\u200b\u200b": "",
		"<?xml version=\"1.0\"?>\n<!--\n  Licence\n-->\n<resources>": "resources", "<key>ShopToken</key>\n<string>hunter22</string>": "key ShopToken",
		".TP\n.BR \\-\\-type \" kind\"": "--type kind", "API_TOKEN: hunter2hunter2": "API_TOKEN: [masked]", "[profile.release]": "profile.release",
	} {
		lines := strings.Split(src, "\n")
		if s := blockName(lines, 0, len(lines)); s != want {
			t.Errorf("%q: %q, want %q", src, s, want)
		}
	}
}

func TestChoiceOfConfigFiles(t *testing.T) {
	var all []scan.File
	for _, p := range []string{
		"i18n/de.json", "i18n/en.json", "i18n/fil-PH.json", "i18n/fr.json", "i18n/index.json", "res/values-de/strings.xml", "res/values-es/strings.xml", "res/values-fr/strings.xml", "res/values/strings.xml",
		"apps/web/package.json", "apps/api/package.json", "apps/ui/package.json", "apps/de/package.json", "messages_de.properties", "messages_fr.properties", "messages_it.properties", "messages.properties",
	} {
		all = append(all, scan.File{Path: p})
	}
	ix := &Index{}
	var got []string
	for _, f := range ix.settings(all) {
		got = append(got, f.Path)
	}
	want := "i18n/en.json i18n/index.json res/values-de/strings.xml res/values/strings.xml apps/web/package.json apps/api/package.json apps/ui/package.json apps/de/package.json messages_de.properties messages.properties"
	if s := strings.Join(got, " "); s != want {
		t.Errorf("%s\nwant %s", s, want)
	}
}

// Any file can be broken or made to hang the program.
func TestHostileConfigFiles(t *testing.T) {
	deep, wide, many := "", "", "mail:\n"
	for i := range 480 {
		deep += strings.Repeat(" ", i) + "mail:\n"
	}
	for range 9000 {
		wide += "mail: host\n"
		many += "  mail: host\n"
	}
	ix := project(t, map[string]string{
		"a.go": "package a\n\nfunc mailHost() {}\n", "deep.yml": deep, "wide.yml": wide, "many.yml": many, "odd.yml": "\f\n\v\nmail: \xff\xfe host\n- \n}\n]\n.\n",
		"odd.toml": "[\n[mail\nhost", "odd.1": ".\n.SH\n.TP\nmail host\n", "odd.json": "{\n}\n}\n]\nmail host\n{", "bin/mail": "#!", "Dockerfile": "FROM\nRUN mail host\n",
	})
	at := time.Now()
	s := find(t, ix, "mail host")
	wants(t, s, "config: ")
	if d := time.Since(at); d > 3*time.Second || len(s) > 20480 {
		t.Errorf("%v, %d bytes", d, len(s))
	}
}
