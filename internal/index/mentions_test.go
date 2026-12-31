package index

import (
	"fmt"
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
	wants(t, s, "lines with 5 near the topic", "PREVIEW_LIMIT is set in app/Models/User.php:6 and resources/js/Lib/limits.ts:1 (change all)", "1 export const text = 'The trial has 5 routes';")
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
	wants(t, find(t, ix, "basket reminder mails"), "| reminder for an open basket | after three days |", "== docs/mails.md 1-")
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
