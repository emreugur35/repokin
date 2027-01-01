package index

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// These cases once crashed the program, slowed every call down or gave answers
// that changed from run to run.

func TestShortComponentPath(t *testing.T) {
	r := repo{t, t.TempDir()}
	r.git("init", "-q")
	r.write("x.php", "<?php\nnamespace App\\View\\Components;\nclass Card\n{\n    public function render() {}\n}\n")
	r.write("page.blade.php", "<x-card />\n")
	if _, err := Open(r.dir); err != nil {
		t.Fatal(err)
	}
}

func TestEmptyAndBinaryFilesAreReadOnce(t *testing.T) {
	r, ix := harbor(t)
	r.write("app/__init__.py", "")
	r.write("app/data.php", "\x00\x01\x02")
	if n, err := ix.Refresh(); err != nil || n == 0 {
		t.Fatalf("%d new files, %v", n, err)
	}
	if n, err := ix.Refresh(); err != nil || n != 0 {
		t.Errorf("%d files are read again although nothing changed, %v", n, err)
	}
}

func TestSameAnswerEveryTime(t *testing.T) {
	r := repo{t, t.TempDir()}
	r.git("init", "-q")
	for i := range 12 {
		r.write(fmt.Sprintf("app/Views/Card%d.php", i), fmt.Sprintf("<?php\nnamespace App\\Views;\nclass Card%d\n{\n    public const LIMIT = 12;\n    public function cardLimit() { return view('cards.card%d'); }\n}\n", i, i))
		r.write(fmt.Sprintf("resources/views/cards/card%d.blade.php", i), "<div class=\"card limit\">12</div>\n")
	}
	r.write("routes/web.php", "<?php\nuse App\\Views\\Card1;\nRoute::get('/cards', [Card1::class, 'cardLimit']);\n")
	first := ""
	for range 8 {
		ix, err := Open(r.dir)
		if err != nil {
			t.Fatal(err)
		}
		s := find(t, ix, "card limit", "12")
		o, err := ix.Related("app/Views/Card1.php", "", 0)
		if err != nil {
			t.Fatal(err)
		}
		if first == "" {
			first = s + o
		} else if s+o != first {
			t.Fatalf("two answers differ:\n%s\n---\n%s", first, s+o)
		}
	}
}

// Inner functions of a component are found with four spaces as with two.
func TestInnerFunctions(t *testing.T) {
	for _, in := range []string{"  ", "    ", "\t"} {
		src := strings.ReplaceAll("export default function Page() {\n~const save = async () => {\n~~send();\n~};\n~function close() {\n~~hide();\n~}\n~return <p>x</p>;\n}\n", "~", in)
		r := repo{t, t.TempDir()}
		r.git("init", "-q")
		r.write("src/Page.tsx", src)
		ix, err := Open(r.dir)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ix.Refresh(); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, s := range ix.files["src/Page.tsx"].doc.Syms {
			got = append(got, fmt.Sprintf("%s %d-%d", s.Name, s.Start, s.End))
		}
		if s := strings.Join(got, ", "); !strings.Contains(s, "save 2-4") || !strings.Contains(s, "close 5-7") {
			t.Errorf("indent %q: %s", in, s)
		}
	}
}

func TestDocumentOutline(t *testing.T) {
	r, ix := harbor(t)
	r.write("docs/setup.md", "# Setup\n\n```sh\n# not a heading\nmake\n```\n\n## Mail server\n\nText.\n")
	s, err := ix.Outline("docs/setup.md", 0)
	if err != nil {
		t.Fatal(err)
	}
	wants(t, s, "Setup", "8", "Mail server")
	if strings.Contains(s, "not a heading") {
		t.Errorf("a comment in a code block is a heading:\n%s", s)
	}
}

func TestOnlyCommonWords(t *testing.T) {
	_, ix := harbor(t)
	s := find(t, ix, "the of and")
	if strings.Contains(s, "== ") || len(s) > 600 {
		t.Errorf("an answer without a search word:\n%s", s)
	}
}

// An answer must not look complete when a file was too large to be read.
func TestAnswersNameWhatIsNotIndexed(t *testing.T) {
	r := repo{t, t.TempDir()}
	r.git("init", "-q")
	r.write("a.go", "package a\n\nfunc InvoiceTotal() int { return 1 }\n")
	r.write("b.go", "package a\n\nfunc b() int { return InvoiceTotal() }\n")
	ix, err := Open(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	all := func() []string {
		out := []string{find(t, ix, "InvoiceTotal"), find(t, ix, "nothing_like_this")}
		for _, symbol := range []string{"", "InvoiceTotal"} {
			s, err := ix.Related("a.go", symbol, 0)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		return out
	}
	for _, s := range all() {
		if strings.Contains(s, "Not indexed") {
			t.Errorf("%s", s)
		}
	}
	r.write("big.go", "package a\n"+strings.Repeat("// text\n", 60_000)+"var x = InvoiceTotal()\n")
	for _, s := range all() {
		if !strings.Contains(s, "Not indexed: big.go (above 400 kB)") && !strings.Contains(s, "Also in files that are not indexed: big.go.") {
			t.Errorf("%s", s)
		}
	}
}

func TestUsageNamesEveryPlace(t *testing.T) {
	ix := project(t, map[string]string{
		"src/discount.py":         "def apply_discount(x):\n    return x\n",
		"src/checkout.py":         "def pay(x):\n    return apply_discount(x,  2)\n",
		"src/orders.generated.py": "apply_discount(1)\n",
		"rules.yaml":              "call: apply_discount\n",
		"src/signer.py":           "KEY = '''-----BEGIN PRIVATE KEY-----\nMIIabc\n'''\napply_discount('MIIabc')\n",
	})
	s, err := ix.Related("src/discount.py", "apply_discount", 0)
	if err != nil {
		t.Fatal(err)
	}
	wants(t, s, "3 lines in 3 code files", "2 [pay] return apply_discount(x,  2)", "4 [not shown, the file holds a private key]", "config files: rules.yaml:1\n", "Also in files that are not indexed: src/orders.generated.py.")
	if strings.Contains(s, "MII") {
		t.Errorf("%s", s)
	}
}

// Documents and settings use a plain word in its ordinary sense, and a sentence can begin with "use".
func TestPlacesOutsideCode(t *testing.T) {
	ix := project(t, map[string]string{
		"src/cart.py":  "def run(x):\n    return x\n\ndef run_checkout(x):\n    return run(x)\n",
		"ci.yml":       "steps:\n  - run: run_checkout\n",
		"docs/cart.md": "# Cart\n\nuse run_checkout at the end.\n\nThen run_checkout sends a mail.\n",
	})
	for name, no := range map[string]string{"run": "config files", "run_checkout": "nothing"} {
		s, err := ix.Related("src/cart.py", name, 0)
		if err != nil || strings.Contains(s, no) {
			t.Errorf("%v %s", err, s)
		}
		if name == "run_checkout" {
			wants(t, s, "config files: ci.yml:2", "documents: docs/cart.md:3,5")
		}
	}
}

// A pattern for secrets may need the end of a value, so a long line is masked before it is cut.
func TestLongLineIsMaskedFirst(t *testing.T) {
	ix := project(t, map[string]string{"settings.php": "<?php\nfunction shop_database() {\n    return ['name' => '" + strings.Repeat("shop ", 52) + "', 'dsn' => 'mysql://shop:hunter2hunter2@db/x'];\n}\n"})
	if s := find(t, ix, "shop database"); strings.Contains(s, "hunter2") || !strings.Contains(s, "[cut]") {
		t.Errorf("%s", s)
	}
}

func TestAliasFolderThatComesLater(t *testing.T) {
	r := repo{t, t.TempDir()}
	r.git("init", "-q")
	r.write("package.json", "{}\n")
	ix, err := Open(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ix.Refresh(); err != nil {
		t.Fatal(err)
	}
	r.write("src/lib/price.ts", "export function price() {}\n")
	r.write("src/pages/cart.ts", "import { price } from '@/lib/price'\nprice()\n")
	s, err := ix.Related("src/lib/price.ts", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	wants(t, s, "src/pages/cart.ts")
}

// An editor can shorten a file while an answer is written.
func TestFileShrinksDuringAnAnswer(t *testing.T) {
	r := repo{t, t.TempDir()}
	r.git("init", "-q")
	pad := strings.Repeat("\n", 40)
	r.write("a.py", "def ship_order(x):\n    return check_order(x) + ORDER_LIMIT + 'express'\n"+pad+"def check_order(x):\n    return x\n\nORDER_LIMIT = 5\nORDER_KINDS = [\n    'express',\n    'pickup',\n]\n")
	r.write("b.ts", pad+"export const KINDS = [\n  'express',\n  'pickup',\n]\n")
	ix, err := Open(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	wants(t, find(t, ix, "ship order", "express"), "ORDER_LIMIT = 5", "'pickup'")
	r.write("a.py", "def ship_order(x):\n    return check_order(x) + ORDER_LIMIT + 'express'\n")
	r.write("b.ts", "'express'\n")
	ix.texts.file = nil
	ix.find([]string{"ship order", "express"}, 0) // must not crash
}

// A short name can lead to a file that git knows but that holds no readable text.
func TestLookupOfUnreadableFile(t *testing.T) {
	ix := project(t, map[string]string{"src/Shop/Checkout.cs": "class\x00Checkout\x00", "src/a.cs": "class A {}\n"})
	for _, p := range []string{"Checkout.cs", "Checkout", "src/Shop/Checkout.cs"} {
		if f, err := ix.Lookup(p); err == nil {
			t.Errorf("%s: %v", p, f)
		}
	}
}

// The block says that a grep gives the same lines, so it must find every way to
// write the word, also next to the punctuation of a text editor.
func TestEveryLineInAnySpelling(t *testing.T) {
	ix := project(t, map[string]string{
		"src/options.ts": "export const FIELDS = ['weathercode', 'windspeed', 'daylight']\n",
		"src/map.ts":     "export const LAYERS = ['weathercode', 'windspeed', 'daylight']\n",
		"src/view.ts":    "export function show(w: Weather) {\n  return w.weatherCode + 1\n}\n",
		"src/other.ts":   "// the weather code is here\nexport const code = 1\n",
		"src/note.ts":    "// see \u201cweathercode\u201d and loadPost\u2026\nexport const note = 1\n",
		"src/post.ts":    "export function loadPost() {\n  return 1\n}\n",
	})
	s, err := ix.FindContext([]string{"weatherCode"}, 4500)
	if err != nil || !strings.Contains(s, `every line with "weathercode": 4 in 4 code files`) || !strings.Contains(s, "return w.weatherCode + 1") {
		t.Errorf("%v\n%s", err, s)
	}
	s, err = ix.Related("src/post.ts", "loadPost", 2000)
	if err != nil || !strings.Contains(s, "2 lines in 2 code files") {
		t.Errorf("%v\n%s", err, s)
	}
	for word, want := range map[string]int{"weathercode": 5, "getxcoord": 0, "windspeed": 2} {
		if n := len(ix.spelled(word, ix.G.Files)); n != want {
			t.Errorf("%s: %d files", word, n)
		}
	}
}

func TestHeadingsAreMasked(t *testing.T) {
	ix := project(t, map[string]string{"docs/guide.md": "# Guide\n\nIntro.\n\n## Deploy login password: hunter2-prod-9931 \U000e0041\n\n" + strings.Repeat("The deploy pipeline needs a login.\n", 200), "a.go": "package a\n"})
	s, err := ix.FindContext([]string{"deploy pipeline login"}, 4500)
	if err != nil || strings.Contains(s, "hunter2") || strings.Contains(s, "\U000e0041") || !strings.Contains(s, "[masked]") {
		t.Errorf("%v\n%s", err, s)
	}
}

// A project can be cloned again at the same path while the server runs.
func TestReplacedFolder(t *testing.T) {
	ix := project(t, map[string]string{"src/a.py": "def order_total(x):\n    return x + 1\n"})
	if s, _ := ix.FindContext([]string{"order_total"}, 2000); !strings.Contains(s, "return x + 1") {
		t.Fatal(s)
	}
	if err := os.Rename(ix.Root, ix.Root+".bak"); err != nil {
		t.Skip(err)
	}
	r := repo{t, ix.Root}
	if err := os.Mkdir(r.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	r.git("init", "-q", "-b", "main")
	r.write("src/a.py", "def order_total(x):\n    return x + 777\n")
	if s, _ := ix.FindContext([]string{"order_total"}, 2000); !strings.Contains(s, "return x + 777") {
		t.Errorf("%s", s)
	}
}

func TestPathThroughLink(t *testing.T) {
	ix := project(t, map[string]string{"src/a.py": "def order_total(x):\n    return x + 1\n"})
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(ix.Root, link); err != nil {
		t.Skip(err)
	}
	if f, err := ix.Lookup(filepath.Join(link, "src", "a.py")); err != nil || f.Path != "src/a.py" {
		t.Errorf("%v", err)
	}
}

// Overloads with comments between them stay apart in the index, but the outline names them once.
func TestOutlineOfOverloads(t *testing.T) {
	r := repo{t, t.TempDir()}
	r.git("init", "-q")
	r.write("monitor.swift", "class Monitor {\n    init() {\n    }\n\n    /// One.\n    /// More.\n    func event(_ a: Int) {\n        b()\n    }\n\n    /// Two.\n    /// More.\n    func event(_ a: String) {\n        b()\n    }\n\n    func stop() {\n        b()\n    }\n}\n")
	ix, err := Open(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ix.Outline("monitor.swift", 0)
	if err != nil || !strings.Contains(s, " event (2 times)\n") || strings.Count(s, "event") != 1 || !strings.Contains(s, " stop\n") {
		t.Errorf("%v\n%s", err, s)
	}
}

// A function that the question names is the first range of its file, even when
// other functions hold more of the other words.
func TestNamedFunctionComesFirst(t *testing.T) {
	var b strings.Builder
	b.WriteString("package near\n\n")
	for _, n := range []string{"nearFixed", "fixedNear", "nearWord", "wordNear", "fixedWord", "wordFixed"} {
		b.WriteString("func " + n + "() {\n\tnear := fixed(word, near)\n\tnear.fixed(word)\n}\n\n")
	}
	b.WriteString("func onLines() int {\n\treturn 1\n}\n")
	ix := project(t, map[string]string{"near.go": b.String(), "b.go": "package near\n\nfunc other() {}\n"})
	for _, k := range []string{"onLines", "near.onLines()", "how onLines works"} {
		wants(t, find(t, ix, "near fixed word", k), "near.go  onLines 33-35, ", "== near.go 33-35 onLines")
	}
}

// WEBHOOKS.md in the root is a document like those in docs/, but CHANGELOG is not.
func TestDocumentsInTheRoot(t *testing.T) {
	body := "\n\nEvery webhook has a signature header. The receiver must verify the signature.\n"
	ix := project(t, map[string]string{"WEBHOOKS.md": "# Webhook events" + body, "README.md": "# Shop\n\nIt has a webhook.\n",
		"CHANGELOG.md": "# Webhook signature" + body, "hook.go": "package hook\n\nfunc verifySignature(webhook string) bool {\n\treturn webhook != \"\"\n}\n",
		"port.go": "package hook\n\nfunc loadHarbor(tide, crane, berth string) {}\n"})
	s := find(t, ix, "webhook signature", "verify")
	wants(t, s, "doc: WEBHOOKS.md", "== WEBHOOKS.md 1-")
	if strings.Contains(s, "CHANGELOG") {
		t.Errorf("%s", s)
	}
	if s := find(t, ix, "harbor tide crane berth webhook"); strings.Contains(s, "WEBHOOKS.md") { // one word of five
		t.Errorf("%s", s)
	}
	for p, want := range map[string]bool{"README.md": false, "AGENTS.md": true, "CHANGELOG.de.md": true, "HISTORY.rst": true, ".github/CONTRIBUTING.md": true, "CODE_OF_CONDUCT.md": true, "ARCHITECTURE.md": false, "API_CHANGES.md": false, "SECURITY_MODEL_V2.md": false, "RELEASE-NOTES.md": true, "RELEASE-CHECKLIST.md": false, "docs/security.md": false} {
		if dull.MatchString(p) != want {
			t.Errorf("%s: %v", p, !want)
		}
	}
}
