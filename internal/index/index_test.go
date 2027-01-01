package index

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"repokin/internal/scan"
	"repokin/internal/text"
)

type repo struct {
	t   *testing.T
	dir string
}

func (r repo) git(args ...string) {
	r.t.Helper()
	c := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"}, args...)...)
	c.Dir = r.dir
	c.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	if out, err := c.CombinedOutput(); err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func (r repo) write(p, s string) {
	r.t.Helper()
	f := filepath.Join(r.dir, p)
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(f, []byte(s), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func shop(t *testing.T) (repo, *Index) {
	t.Helper()
	r := repo{t, t.TempDir()}
	r.git("init", "-q", "-b", "main")
	r.write("app/Models/Order.php", "<?php\nnamespace App\\Models;\nclass Order\n{\n    public const FREE_ORDER_LIMIT = 5;\n    public function total()\n    {\n        return 1;\n    }\n}\n")
	r.write("app/Http/Controllers/OrderController.php", "<?php\nnamespace App\\Http\\Controllers;\nuse App\\Models\\Order;\nclass OrderController\n{\n    public function show()\n    {\n        return Inertia::render('Orders/Show', ['t' => (new Order)->total()]);\n    }\n}\n")
	r.write("routes/web.php", "<?php\nuse App\\Http\\Controllers\\OrderController;\nRoute::get('/orders/{id}', [OrderController::class, 'show'])->name('orders.show');\n")
	r.write("resources/js/Pages/Orders/Show.tsx", "import { FREE_ORDER_LIMIT } from '@/Lib/limits';\nexport default function Show() {\n  fetch(`/orders/${1}`);\n  return FREE_ORDER_LIMIT;\n}\n")
	r.write("resources/js/Lib/limits.ts", "export const FREE_ORDER_LIMIT = 5;\n")
	r.write("tests/Feature/OrderTest.php", "<?php\nnamespace Tests\\Feature;\nclass OrderTest\n{\n    public function test_show()\n    {\n        $this->get('/orders/1');\n    }\n}\n")
	r.write("docs/orders.md", "# Orders\n\nThe total of an order.\npassword: supersecret99\n")
	r.write(".gitignore", "ignored/\n")
	r.write("ignored/OrderDraft.php", "<?php class OrderDraft {}\n")
	r.write(".env", "ORDER_SECRET=topsecretvalue\n")
	if err := os.Symlink("/etc/hosts", filepath.Join(r.dir, "order_hosts.md")); err != nil {
		t.Fatal(err)
	}
	r.git("add", "-A")
	r.git("commit", "-qm", "one")
	ix, err := Open(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	return r, ix
}

func find(t *testing.T, ix *Index, k ...string) string {
	t.Helper()
	s, err := ix.FindContext(k, 0)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestAnswers(t *testing.T) {
	_, ix := shop(t)
	s := find(t, ix, "order", "total")
	for _, w := range []string{"app/Models/Order.php  total 6-9", "uses FREE_ORDER_LIMIT :4", "doc: docs/orders.md", "tests: tests/Feature/OrderTest.php"} {
		if !strings.Contains(s, w) {
			t.Errorf("missing %q in\n%s", w, s)
		}
	}
	for _, w := range []string{".env", "secret", "OrderDraft", "order_hosts"} {
		if strings.Contains(s, w) {
			t.Errorf("%q leaked into\n%s", w, s)
		}
	}
	s, err := ix.Related("app/Models/Order.php", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"app/Http/Controllers/OrderController.php:8", "resources/js/Lib/limits.ts  defines the same constant FREE_ORDER_LIMIT"} {
		if !strings.Contains(s, w) {
			t.Errorf("missing %q in\n%s", w, s)
		}
	}
	s, err = ix.Related("OrderController.php", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"routes/web.php", "routes to /orders/{id}", "calls URL of /orders/1", "renders", "tests/Feature/OrderTest.php"} {
		if !strings.Contains(s, w) {
			t.Errorf("missing %q in\n%s", w, s)
		}
	}
	s, err = ix.Related("app/Models/Order.php", "total", 0)
	if err != nil || !strings.Contains(s, "OrderController.php\n  8 [show] return Inertia::render(") {
		t.Errorf("usage: %v\n%s", err, s)
	}
	s, err = ix.Outline("Order.php", 0)
	if err != nil || !strings.Contains(s, "6-9 total") {
		t.Errorf("outline: %v\n%s", err, s)
	}
}

func TestRefusesOutsideAndSecrets(t *testing.T) {
	_, ix := shop(t)
	if _, err := ix.Refresh(); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{".env", "../../etc/hosts", "/etc/hosts", "order_hosts.md", "ignored/OrderDraft.php", ""} {
		if s, err := ix.Outline(p, 0); err == nil {
			t.Errorf("%q was answered: %s", p, s)
		}
	}
}

// The answer must follow the work tree through every git operation.
func TestStaysCurrent(t *testing.T) {
	r, ix := shop(t)
	has := func(step, file string, want bool) {
		t.Helper()
		if got := strings.Contains(find(t, ix, "invoice", "refund"), file); got != want {
			t.Errorf("after %s: %s listed %v, want %v", step, file, got, want)
		}
	}
	const inv = "app/Services/Invoice.php"
	has("start", inv, false)
	r.write(inv, "<?php\nnamespace App\\Services;\nclass Invoice { }\n")
	has("new file", inv, true)
	r.git("add", "-A")
	r.git("commit", "-qm", "two")
	r.git("checkout", "-q", "-b", "side", "HEAD~1")
	has("branch switch", inv, false)
	r.write("app/Services/Refund.php", "<?php\nnamespace App\\Services;\nclass Refund { }\n")
	r.git("add", "-A")
	r.git("commit", "-qm", "three")
	r.git("merge", "-q", "--no-edit", "main")
	has("merge", inv, true)
	has("merge", "app/Services/Refund.php", true)
	r.git("reset", "-q", "--hard", "HEAD~1")
	has("reset", inv, false)
	r.git("rebase", "-q", "main")
	has("rebase", inv, true)
	r.write(inv, "<?php\nnamespace App\\Services;\n\n\nclass Invoice\n{\n    public function refund()\n    {\n    }\n}\n")
	r.git("stash", "-q")
	r.git("stash", "pop", "-q")
	if s := find(t, ix, "invoice", "refund"); !strings.Contains(s, "refund 7-9") {
		t.Errorf("line numbers are old:\n%s", s)
	}
	if err := os.Remove(filepath.Join(r.dir, inv)); err != nil {
		t.Fatal(err)
	}
	has("delete", inv, false)
	n, err := ix.Refresh()
	if err != nil || n != 0 {
		t.Errorf("an unchanged tree was read again: %d %v", n, err)
	}
}

func TestBudgetAndRepeat(t *testing.T) {
	r, ix := shop(t)
	for i := range 60 {
		n := string(rune('A'+i%26)) + string(rune('a'+i/26))
		r.write("app/Orders/Order"+n+".php", "<?php\nnamespace App\\Orders;\nclass Order"+n+"\n{\n    public function order()\n    {\n    }\n}\n")
	}
	for _, b := range []int{150, 400, 1000} {
		s, err := ix.FindContext([]string{"order"}, b)
		if err != nil {
			t.Fatal(err)
		}
		if n := text.Tokens(s); n > b {
			t.Errorf("budget %d, answer %d tokens", b, n)
		}
	}
	other, err := Open(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	if a, b := find(t, ix, "order", "total"), find(t, other, "order", "total"); a != b {
		t.Errorf("two answers differ:\n%s\n---\n%s", a, b)
	}
}

// The date of a file stays the same when it becomes readable.
func TestReadableAgain(t *testing.T) {
	ix := project(t, map[string]string{"a.go": "package a\n", "berth.go": "package a\n\nfunc BerthPlan() {}\n"})
	f := filepath.Join(ix.Root, "berth.go")
	if err := os.Chmod(f, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(f); err == nil {
		t.Skip("this user can read everything")
	}
	ix, err := Open(ix.Root)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if n, err := ix.Refresh(); err != nil || n != 2-2*i { // a file that stays closed is no change
			t.Errorf("refresh %d: %d changed, %v", i, n, err)
		}
	}
	if err := os.Chmod(f, 0o644); err != nil {
		t.Fatal(err)
	}
	wants(t, find(t, ix, "BerthPlan"), "berth.go  BerthPlan 3")
}

func TestLimitKeepsCode(t *testing.T) {
	var all []scan.File
	for i := range MaxFiles {
		all = append(all, scan.File{Path: fmt.Sprintf("tests/a%d_test.go", i)})
	}
	all = append(all, scan.File{Path: "src/main/shop/orders/total.go"})
	ix := &Index{}
	if l := ix.limit(all); len(l) != MaxFiles || l[0].Path != "src/main/shop/orders/total.go" || ix.Truncated != 1 {
		t.Errorf("%d files, %d left out, first %v", len(l), ix.Truncated, l[0])
	}
}

func TestSaysWhatIsMissing(t *testing.T) {
	ix := project(t, map[string]string{"main.tf": "x = 1\n"})
	wants(t, find(t, ix, "berth plan"), "holds no file in a language that is searched here")
	repo{t, ix.Root}.git("clone", "-q", ix.Root, "inner")
	wants(t, find(t, ix, "berth plan"), "Not indexed: the git repository inner.")
}

// The next call of a model depends on what it reads after a wrong one.
func TestLookupForms(t *testing.T) {
	r, ix := shop(t)
	find(t, ix, "order")
	const order = "app/Models/Order.php"
	for _, p := range []string{order + ":5", order + ":5-9", order + ":5:3", order + "#L5", order + "#L5-L9", "`" + order + "`", "\"" + order + "\"",
		"file://" + ix.Root + "/" + order + ":5", "app/Models/Order", "Models\\Order.php", r.dir + "/" + order} {
		if f, err := ix.Lookup(p); err != nil || f.Path != order {
			t.Errorf("%s: %v", p, err)
		}
	}
	for _, x := range [][2]string{
		{"", `"file" is missing`},
		{"app/Domain/Models/Order.php", order},
		{"resources/js/Lib/limits.js", "similar are 1: resources/js/Lib/limits.ts"},
		{"app/Models", order},
		{`C:\shop\app\Nothing.php`, `"C:/shop/app/Nothing.php" is not in the index (`},
		{r.dir + "/order_hosts.md", "order_hosts.md\" is not in the index ("}, // the place that the link leads to is nobody's business
	} {
		if _, err := ix.Lookup(x[0]); err == nil || !strings.Contains(err.Error(), x[1]) {
			t.Errorf("%q: %v", x[0], err)
		}
	}
	for _, x := range [][2]string{{"total", "does not define \"total\"; call related with a file that does (1): " + order}, {"nothingLikeIt", "use grep"}} {
		if _, err := ix.Related("routes/web.php", x[0], 0); err == nil || !strings.Contains(err.Error(), x[1]) {
			t.Errorf("%s: %v", x[0], err)
		}
	}
}

// A helper of the tests has no line in the code, so the lines of the tests are the answer.
func TestUsesInTestsOnly(t *testing.T) {
	_, ix := shop(t)
	s, err := ix.Related("tests/Feature/OrderTest.php", "test_show", 0)
	if err != nil || !strings.Contains(s, "0 code files and 1 in tests") || !strings.Contains(s, "  5 public function test_show()") {
		t.Errorf("%v\n%s", err, s)
	}
}

func TestBestFileAtSmallBudget(t *testing.T) {
	r, ix := shop(t)
	r.write("app/Http/Controllers/CheckoutDiscountController.php", "<?php\n/** Decides which discount a customer gets at the checkout, by the country, the basket and the date. */\nclass CheckoutDiscountController\n{\n    public function checkoutDiscountForCustomer()\n    {\n    }\n    public function checkoutDiscountForCountry()\n    {\n    }\n    public function checkoutDiscountForBasket()\n    {\n    }\n}\n")
	s, err := ix.FindContext([]string{"checkout", "discount"}, 1)
	if err != nil || !strings.HasPrefix(s, "app/Http/Controllers/CheckoutDiscountController.php") {
		t.Errorf("%v\n%s", err, s)
	}
}

// One large file must neither wait for the end nor hold up its neighbours.
func TestBatches(t *testing.T) {
	var files []scan.File
	for i := range 50 {
		files = append(files, scan.File{Path: strconv.Itoa(i), Size: 1000})
	}
	files[20].Size = 300_000
	seen := make([]int, len(files))
	for k, b := range batches(files) {
		if heavy := b.from == 20 && b.to == 21; heavy != (k == 0) {
			t.Errorf("batch %d holds the files %d to %d", k, b.from, b.to)
		}
		for i := b.from; i < b.to; i++ {
			seen[i]++
		}
	}
	if slices.Min(seen) != 1 || slices.Max(seen) != 1 {
		t.Errorf("how often each file is read: %v", seen)
	}
}
