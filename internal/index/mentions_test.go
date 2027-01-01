package index

import (
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

// harbor has the same options in two languages and one number in two files.
func harbor(t *testing.T) (repo, *Index) {
	t.Helper()
	r := repo{t, t.TempDir()}
	r.git("init", "-q", "-b", "main")
	r.write("app/Support/Passages.php", "<?php\nnamespace App\\Support;\nclass Passages\n{\n    public const LOGIN_ONLY = [\n        'suez', 'panama', 'corinth',\n        'dover',\n    ];\n    /**\n     * Whether a guest may use corinth.\n     */\n    public function allowed(): bool\n    {\n        return true;\n    }\n}\n")
	r.write("resources/js/Lib/passages.ts", "export const PASSAGES = [\n  { key: 'suez' },\n  { key: 'panama' },\n  { key: 'corinth' },\n  { key: 'dover' },\n];\n")
	r.write("resources/js/Pages/Map.tsx", "import { PASSAGES } from '@/Lib/passages';\nexport default function Map() {\n  return <p>Sign in to use Corinth</p>;\n}\n")
	r.write("app/Models/User.php", "<?php\nnamespace App\\Models;\nclass User\n{\n    /** Free trial. */\n    public const PREVIEW_LIMIT = 5;\n    public function trialLeft() { return self::PREVIEW_LIMIT; }\n}\n")
	r.write("resources/js/Lib/limits.ts", "export const PREVIEW_LIMIT = 5;\n")
	r.write("resources/js/Lib/copy.ts", "export const text = 'The trial has 5 routes';\nexport const retry = 5;\n")
	r.write("config/unrelated.php", "<?php\nreturn ['port' => 5];\n")
	r.write("public/llms.txt", "Corinth is open.\n")
	r.write("docs/passages.md", "# Passages\n\nCorinth needs a login.\n")
	r.git("add", "-A")
	r.git("commit", "-qm", "one")
	ix, err := Open(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	return r, ix
}

func wants(t *testing.T, s string, words ...string) {
	t.Helper()
	for _, w := range words {
		if !strings.Contains(s, w) {
			t.Errorf("missing %q in\n%s", w, s)
		}
	}
}

func TestOptionInSeveralFiles(t *testing.T) {
	_, ix := harbor(t)
	s := find(t, ix, "Corinth", "guest", "login")
	wants(t, s, `every line with "corinth": 4 in 3 code files`,
		"6 [LOGIN_ONLY] 'suez', 'panama', 'corinth',",
		"10 [allowed] * Whether a guest may use corinth.", // the comment belongs to the function below
		"3 [Map] return <p>Sign in to use Corinth</p>;",
		"== app/Support/Passages.php 5-8 LOGIN_ONLY", // the whole list
		"== resources/js/Lib/passages.ts 1-6 PASSAGES",
		"docs/passages.md:3", "not indexed: public/llms.txt", "a grep over the indexed code gives the same lines, apart from imports")
	if strings.Count(s, "LOGIN_ONLY = [") != 1 {
		t.Errorf("the list is quoted twice:\n%s", s)
	}
}

func TestNumberInSeveralFiles(t *testing.T) {
	_, ix := harbor(t)
	s := find(t, ix, "free trial", "5 routes")
	wants(t, s, "lines with 5 near the topic", "PREVIEW_LIMIT is set in app/Models/User.php:6 and resources/js/Lib/limits.ts:1 (separate values, check each)", "1 export const text = 'The trial has 5 routes';")
	if strings.Contains(s, "gives the same lines") {
		t.Errorf("a grep for a number gives more lines than the answer:\n%s", s)
	}
	if strings.Contains(s, "'port' => 5") || strings.Contains(s, "retry = 5") {
		t.Errorf("a number of another topic is listed:\n%s", s)
	}
}

func TestNoBlockForPlainTopics(t *testing.T) {
	_, ix := harbor(t)
	for _, k := range []string{"user model", "map page", "sign in"} {
		if s := find(t, ix, k); strings.Contains(s, "every line with") || strings.Contains(s, "near the topic") {
			t.Errorf("%s:\n%s", k, s)
		}
	}
}

func TestUsageShowsText(t *testing.T) {
	_, ix := harbor(t)
	s, err := ix.Related("app/Models/User.php", "PREVIEW_LIMIT", 0)
	if err != nil {
		t.Fatal(err)
	}
	wants(t, s, "6 public const PREVIEW_LIMIT = 5;", "7 public function trialLeft() { return self::PREVIEW_LIMIT; }", "Files without a link to User come last (1)", "grep over them gives the same lines")
}

// VS Code moves an answer above 20,480 bytes to a file and shows only its start.
func TestAnswerFitsTheEditor(t *testing.T) {
	r, ix := harbor(t)
	var doc strings.Builder
	doc.WriteString("# Harbor\n\n")
	for i := range 400 {
		fmt.Fprintf(&doc, "## Part %d\n\nThe harbor plan of berth %d is long and has many words about corinth.\n\n", i, i)
		r.write(fmt.Sprintf("app/Harbor/Berth%d.php", i), fmt.Sprintf("<?php\nnamespace App\\Harbor;\nclass Berth%d\n{\n    public function harborPlan()\n    {\n%s    }\n}\n", i, strings.Repeat("        $berth = 'corinth harbor plan with some more text';\n", 60)))
	}
	r.write("docs/harbor.md", doc.String())
	for _, k := range [][]string{{"harbor", "plan"}, {"corinth"}, {"harborPlan"}, {"berth", "5"}} {
		for _, b := range []int{0, 5800, 1 << 20} {
			s, err := ix.FindContext(k, b)
			if err != nil || len(s) > 20480 {
				t.Errorf("%v with budget %d: %d bytes %v", k, b, len(s), err)
			}
		}
	}
	for _, sym := range []string{"", "harborPlan"} {
		if s, err := ix.Related("app/Harbor/Berth1.php", sym, 1<<20); err != nil || len(s) > 20480 {
			t.Errorf("related %q: %d bytes %v", sym, len(s), err)
		}
	}
}

// A long table is shown around the row in question, not from its start.
func TestLongSection(t *testing.T) {
	r, ix := harbor(t)
	var doc strings.Builder
	doc.WriteString("# Mails\n\nAll mails.\n\n## Types\n\n| type | when |\n| --- | --- |\n")
	for i := range 120 {
		if i == 90 {
			doc.WriteString("| reminder for an open basket | after three days |\n")
		}
		fmt.Fprintf(&doc, "| mail%d | on some day after something else happened |\n", i)
	}
	r.write("docs/mails.md", doc.String()+"\n## Other\n\nNothing.\n")
	wants(t, find(t, ix, "basket reminder mails"), "doc: docs/mails.md  Types 98-101", "\n99 | reminder for an open basket | after three days |\n")
	r.write("docs/mails.md", doc.String()+"\n## Other\n\nSee app/Models/User.php, resources/js/Lib/copy.ts and resources/js/Lib/limits.ts.\n")
	wants(t, find(t, ix, "basket reminder mails"), "| reminder for an open basket | after three days |", "== docs/mails.md 1-3\n", "other sections: ")
}

func TestFold(t *testing.T) {
	got := fold([]string{"a/B.php", "a/C.php", "a/d.ts", "main.go", "v/x.blade.php", "v/y.blade.php"})
	if want := "a/{B,C}.php a/d.ts main.go v/{x,y}.blade.php"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestReplay(t *testing.T) {
	r, ix := harbor(t)
	for i := range 6 {
		r.write("app/Support/Passages.php", fmt.Sprintf("<?php\nnamespace App\\Support;\nclass Passages { const A = %d; }\n", i))
		r.write("resources/js/Lib/passages.ts", fmt.Sprintf("export const PASSAGES = %d;\n", i))
		r.git("commit", "-qam", "open the passages for guests")
	}
	c, err := ix.Replay(3)
	if err != nil || len(c) != 3 || len(c[0].Must) != 2 {
		t.Fatalf("%v %+v", err, c)
	}
	if len(ix.commits) > 4 {
		t.Errorf("%d commits are still known", len(ix.commits))
	}
}

func TestPlainFolder(t *testing.T) {
	r := repo{t, t.TempDir()}
	r.write("shop/order.py", "class Order:\n    def total(self):\n        return 1\n")
	r.write("shop/web.py", "from shop.order import Order\n\ndef show():\n    return Order().total()\n")
	ix, err := Open(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	wants(t, find(t, ix, "order total"), "shop/order.py  Order 1-3, total 2-3")
	s, err := ix.Related("shop/order.py", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	wants(t, s, "shop/web.py")
	r.write("shop/refund.py", "def refund_order():\n    pass\n")
	wants(t, find(t, ix, "refund"), "shop/refund.py")
}

// The values and helpers that a quoted function uses are named with their place.
func TestHelpers(t *testing.T) {
	r, ix := harbor(t)
	r.write("app/Mail/Basket.php", "<?php\nnamespace App\\Mail;\nclass Basket\n{\n    public const DELAY_MINUTES = 15;\n\n    public function remindBasket()\n    {\n        $a = self::DELAY_MINUTES;\n        $b = $this->nextStage();\n        return $a;\n    }\n\n    private function nextStage()\n    {\n        return 1;\n    }\n}\n")
	wants(t, find(t, ix, "remind basket"), "== app/Mail/Basket.php 7-12 remindBasket", "used above, same file: 5 public const DELAY_MINUTES = 15; | 14-17 nextStage")
}

// A file that sets a constant of the same name does not follow the first one.
func TestSameConstantWithItsOwnValue(t *testing.T) {
	r := repo{t, t.TempDir()}
	r.git("init", "-q")
	r.write("http/client.py", "REQUEST_TIMEOUT = 30\n\n\ndef fetch(url):\n    return get(url, timeout=REQUEST_TIMEOUT)\n")
	r.write("http/retry.py", "from http.client import REQUEST_TIMEOUT\n\n\ndef wait():\n    return REQUEST_TIMEOUT * 2\n")
	r.write("db/pool.py", "REQUEST_TIMEOUT = 5\n\n\ndef connect(url):\n    return open(url, timeout=REQUEST_TIMEOUT)\n")
	ix, err := Open(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	wants(t, find(t, ix, "request timeout", "30"), "REQUEST_TIMEOUT is set in http/client.py:1. 1 code files and 0 tests use the name: http/retry.py. The same name is defined separately in db/pool.py:1")
	r.write("db/pool.py", "from http import client\n\nREQUEST_TIMEOUT = client.REQUEST_TIMEOUT\n")
	r.write("jobs/run.py", "import os\n\nREQUEST_TIMEOUT = int(os.environ.get(\"REQUEST_TIMEOUT\", \"40\"))\n")
	r.write("web/api.ts", "export const REQUEST_TIMEOUT = Number(process.env.REQUEST_TIMEOUT) || 60\n")
	wants(t, find(t, ix, "request timeout", "30"), "2 code files and 0 tests use the name: ", "defined separately in web/api.ts:1, jobs/run.py:3")
	for s, want := range map[string]bool{
		"LIMIT = other.LIMIT": true, "public const LIMIT = Base::LIMIT;": true, "  LIMIT: config.LIMIT,": true, "LIMIT: int = a.b.LIMIT  # same": true, "const LIMIT = LIMIT_MAX": false,
		"LIMIT = 5 # LIMIT": false, "LIMIT = process.env.LIMIT": false, "LIMIT = env.LIMIT || 60": false, "LIMIT = \"LIMIT\"": false, "LIMIT = other.LIMIT * 2": false,
	} {
		if copies(s, "LIMIT") != want {
			t.Errorf("%s: %v", s, !want)
		}
	}
}

// The line numbers next to a user must show where it uses the file, and not
// where a variable or a comment has the same word.
func TestLinesNextToUsers(t *testing.T) {
	ix := project(t, map[string]string{
		"go.mod":            "module shop\n\ngo 1.24\n",
		"web/server.go":     "package web\n\ntype Server struct{}\n\nfunc (s *Server) Listen() {}\n\nfunc helper() {}\n",
		"web/app.go":        "package web\n\n// run starts the server.\nfunc run() {\n\tserver := 1\n\t_ = server\n\ts := Server{}\n\ts.Listen()\n}\n",
		"lib/order.py":      "class Order:\n    def total(self):\n        return 1\n\n\ndef load_order(key):\n    return Order()\n",
		"lib/page.py":       "from lib.order import (\n    load_order,\n)\n\n\ndef page(order):\n    # load_order is slow\n    return load_order(order)\n",
		"js/price.ts":       "export function formatPrice(n: number) {\n  return n\n}\nexport function save() {\n  return 1\n}\n",
		"js/cart.ts":        "import { formatPrice } from './price'\n\nfunction save() {\n  return formatPrice(1)\n}\nsave()\n",
		"include/buffer.h":  "#ifndef BUFFER_H\nstruct ring_buffer {\n  int n;\n};\n#endif\n",
		"include/stream.cc": "#include \"buffer.h\"\n// the buffer is small\nint buffer = 1;\nring_buffer b;\n",
	})
	for file, want := range map[string]string{"web/server.go": "  web/app.go:7\n", "lib/order.py": "  lib/page.py:8\n", "js/price.ts": "  js/cart.ts:4\n", "include/buffer.h": "  include/stream.cc:4  includes\n"} {
		s, err := ix.Related(file, "", 0)
		if err != nil || !strings.Contains(s, want) {
			t.Errorf("%s: missing %q %v\n%s", file, want, err, s)
		}
	}
}

// "uses f :12" names a line that uses f of the other file: not the own function
// with that name, not a comment, and not the same name twice.
func TestUsesOfAnotherFile(t *testing.T) {
	ix := project(t, map[string]string{
		"lib/refund.py": "def refund_order(x):\n    return x\n\n\ndef refund_invoice(x):\n    return x\n",
		"lib/shop.py":   "from lib.refund import refund_invoice\n\n\ndef refund_order(x):\n    # like refund_invoice\n    return refund_invoice(x)\n",
	})
	s := find(t, ix, "refund", "order", "invoice")
	wants(t, s, "uses refund_invoice :6")
	if strings.Contains(s, "uses refund_order") || strings.Contains(s, ":5") {
		t.Errorf("%s", s)
	}
}

// A quoted part that is not the whole function says so, and the line below it
// names only what the quoted lines use.
func TestPartOfALongFunction(t *testing.T) {
	pad := strings.Repeat("    step(1)\n", 70)
	long := "def settle_invoice(x):\n" + pad + "    invoice = round_invoice(x)\n    # not skip_invoice\n    settle(invoice)\n" + pad + "    return close_invoice(x)\n"
	ix := project(t, map[string]string{"a.py": "def round_invoice(x):\n    return x\n\n\ndef close_invoice(x):\n    return x\n\n\ndef skip_invoice(x):\n    return x\n\n\n" + long, "b.py": "import a\n"})
	s := find(t, ix, "settle invoice")
	wants(t, s, "settle_invoice (inside 13-157)\n", "used above, same file: 1-2 round_invoice\n")
}

// Overloads are named once, and the quoted function is not its own helper.
func TestHelpersWithOneName(t *testing.T) {
	pad := strings.Repeat("    int other = 1;\n", 60)
	ix := project(t, map[string]string{"src/Price.java": "class Price {\n    int roundUp(int a) {\n        return a;\n    }\n\n    int other() {\n        return 1;\n    }\n\n    int roundUp(long a) {\n        return 2;\n    }\n\n    int finalPrice(int a) {\n        return roundUp(a);\n    }\n\n    int more() {\n        return 1;\n    }\n\n    int finalPrice(long a) {\n        return 3;\n    }\n" + pad + "}\n", "src/B.java": "class B {}\n"})
	wants(t, find(t, ix, "final price"), "used above, same file: 2-4,10-12 roundUp\n")
}

// Only a whole list may say that a grep gives the same lines.
func TestCutListMakesNoClaim(t *testing.T) {
	use := "def run():\n" + strings.Repeat("    ship_order(1)\n", 40)
	ix := project(t, map[string]string{"a.py": "def ship_order(x):\n    return x\n", "b.py": "from a import ship_order\n\n\n" + use, "docs/a.md": "# A\n\nSee ship_order.\nSHIP_ORDER is another name.\n"})
	s, err := ix.Related("a.py", "ship_order", 0)
	if err != nil || strings.Contains(s, "the same lines") {
		t.Errorf("%v\n%s", err, s)
	}
	wants(t, s, "41 lines in 2 code files", "The list above is cut and leaves out imports; a grep gives the rest.", "documents: docs/a.md:3\n")
	if s := find(t, ix, "ship_order"); strings.Contains(s, "the same lines") || !strings.Contains(s, "41 in 2 code files") {
		t.Errorf("%s", s)
	}
}

// The name in front of a line is the function that the line is in.
func TestNameAroundALine(t *testing.T) {
	ix := project(t, map[string]string{
		"a.c":      "#include \"b.h\"\nint first(int *ring_size) {\n  *ring_size = 1;\n}\nint second(void) {\n  return 2;\n}\n#ifdef ring_size\nint third(void) {\n  return 3;\n}\n#endif\n",
		"a.py":     "def ring_size():\n    return 1\n\n\ndef first():\n    # ring_size is not used\n    step()\n\n\ndef second():\n    return 2\n\n\n# ring_size comes first\ndef third():\n    return 3\n",
		"src/a.ts": "import {\n  ring_size,\n} from './b'\n\nexport const double = ring_size * 2\n",
		"src/b.ts": "export const ring_size = 2\n",
	})
	s, err := ix.Related("a.py", "ring_size", 0)
	if err != nil {
		t.Fatal(err)
	}
	wants(t, s, "  3 *ring_size = 1;", "  8 #ifdef ring_size", "  6 [first] # ring_size is not used", "  14 [third] # ring_size comes first", "src/a.ts\n  5 export const double")
	if strings.Contains(s, "src/a.ts\n  2") {
		t.Errorf("an import is listed:\n%s", s)
	}
}

// Places that are not listed are counted.
func TestManyOwnValues(t *testing.T) {
	files := map[string]string{"a.py": "RETRY_STEP_SIZE = 7\n"}
	for i := range 5 {
		files[fmt.Sprintf("b%d.py", i)] = fmt.Sprintf("RETRY_STEP_SIZE = %d\n", 20+i)
	}
	wants(t, find(t, project(t, files), "retry step", "7"), "RETRY_STEP_SIZE is set in a.py:1. The same name is defined separately in b0.py:1, b1.py:1, b2.py:1 and 2 more")
}

// TestWholeWordAnyCase compares wholeWord with a plain version that turns every line into lower case.
func TestWholeWordAnyCase(t *testing.T) {
	pieces := []string{"error", "Error", "ERROR", "errorCode", "a-a", "\u212Ailo", "kilo", "İlk", "ilk", "ş", "Ş", "_", ".", "\xff", " ", " ", " ", "1"}
	r := rand.New(rand.NewSource(1))
	for range 20000 {
		var b strings.Builder
		for range r.Intn(12) {
			b.WriteString(pieces[r.Intn(len(pieces))])
		}
		for _, w := range []string{"error", "errorcode", "a-a", "kilo", "ilk", "ş", "1", "Ş"} {
			lines := []string{b.String()}
			if got, want := wholeWord(lines, w, true), wholeWord([]string{strings.ToLower(lines[0])}, strings.ToLower(w), false); !reflect.DeepEqual(got, want) {
				t.Fatalf("%q in %q: got %v, want %v", w, lines[0], got, want)
			}
		}
	}
}
