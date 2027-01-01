package index

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	x "repokin/internal/extract"
	"repokin/internal/text"
)

var head = regexp.MustCompile(`^== (\S+) (\d+)`)
var numbered = regexp.MustCompile(`^(\d+) (.*)$`)

// quoted checks that every numbered line of an answer is the same line of the file.
func quoted(t *testing.T, dir, answer string) int {
	t.Helper()
	var src []string
	n := 0
	for _, l := range strings.Split(answer, "\n") {
		if m := head.FindStringSubmatch(l); m != nil {
			b, err := os.ReadFile(filepath.Join(dir, m[1]))
			if err != nil {
				t.Fatal(err)
			}
			src = strings.Split(string(b), "\n")
			continue
		}
		m := numbered.FindStringSubmatch(l)
		if m == nil || src == nil {
			continue
		}
		k, _ := strconv.Atoi(m[1])
		if want := strings.TrimRight(src[k-1], " \t"); m[2] != want && !strings.Contains(m[2], "[masked]") {
			t.Errorf("line %d is %q, the file has %q", k, m[2], want)
		}
		n++
	}
	return n
}

func TestExcerpts(t *testing.T) {
	r, ix := shop(t)
	r.write("app/Services/RefundService.php", "<?php\nnamespace App\\Services;\nclass RefundService\n{\n    private $token = 'abcdef123456';\n\n    public function refundOrder($order)\n    {\n        $token = $order->token();\n        $key = env('REFUND_API_KEY', 'abcdef987654');\n        return $order->total();\n    }\n}\n")
	s := find(t, ix, "refund", "order")
	if quoted(t, r.dir, s) < 5 {
		t.Errorf("no code in the answer:\n%s", s)
	}
	for _, want := range []string{"== app/Services/RefundService.php", "$token = $order->token();", "do not open them again"} {
		if !strings.Contains(s, want) {
			t.Errorf("%q is missing:\n%s", want, s)
		}
	}
	for _, bad := range []string{"abcdef123456", "abcdef987654", "supersecret99", "topsecretvalue"} {
		if strings.Contains(s, bad) {
			t.Errorf("%q was shown", bad)
		}
	}
	// An edit that moves the code moves the numbers.
	r.write("app/Services/RefundService.php", "<?php\nnamespace App\\Services;\n\n\nclass RefundService\n{\n    public function refundOrder($order)\n    {\n        return $order->total() - 1;\n    }\n}\n")
	s = find(t, ix, "refund", "order")
	if quoted(t, r.dir, s); !strings.Contains(s, "$order->total() - 1;") {
		t.Errorf("the edit is not in the answer:\n%s", s)
	}
	short, err := ix.FindContext([]string{"refund", "order"}, 1000)
	if err != nil || strings.Contains(short, "\n== ") {
		t.Errorf("a list-sized budget still gave code: %v\n%s", err, short)
	}
}

func TestExcerptsSkipPrivateKeys(t *testing.T) {
	r, ix := shop(t)
	r.write("app/Signer.php", "<?php\nclass Signer\n{\n    public function signReceipt()\n    {\n        return '-----BEGIN PRIVATE KEY-----\nMIIabcabcabc\nMIIdefdefdef\n-----END PRIVATE KEY-----';\n    }\n}\n")
	if s := find(t, ix, "sign", "receipt"); !strings.Contains(s, "app/Signer.php") || strings.Contains(s, "MII") {
		t.Errorf("the file must be listed without its text:\n%s", s)
	}
}

func TestLongFiles(t *testing.T) {
	r, ix := shop(t)
	var doc, code strings.Builder
	doc.WriteString("# Invoices\n\nWhat an invoice is. See app/InvoiceJob.php, app/Models/Order.php and routes/web.php.\n")
	for i := range 12 {
		fmt.Fprintf(&doc, "\n## Part %d\n\n", i)
		for range 25 {
			doc.WriteString("Some long sentence about nothing in particular that fills the invoice document.\n")
		}
	}
	doc.WriteString("\n## How it works\n\nThe invoice job runs at night.\n")
	r.write("docs/invoices.md", doc.String())
	code.WriteString("<?php\nclass InvoiceJob\n{\n    public function sendInvoice()\n    {\n")
	for i := range 300 {
		fmt.Fprintf(&code, "        $this->invoice(%d, '%s');\n", i, strings.Repeat("x", 500))
	}
	code.WriteString("    }\n}\n")
	r.write("app/InvoiceJob.php", code.String())
	for _, b := range []int{0, 1200, 2000, 6000} {
		s, err := ix.FindContext([]string{"invoice"}, b)
		if err != nil {
			t.Fatal(err)
		}
		if n := text.Tokens(s); n > budget(b, FindBudget) {
			t.Errorf("budget %d, answer %d tokens", b, n)
		}
	}
	s := find(t, ix, "invoice")
	for _, want := range []string{"What an invoice is.", "The invoice job runs at night.", "other sections: ", "[cut]"} {
		if !strings.Contains(s, want) {
			t.Errorf("%q is missing:\n%.3000s", want, s)
		}
	}
}

func TestSections(t *testing.T) {
	for _, c := range []struct {
		in   string
		want string
	}{
		{"", "1-1"},
		{"plain\ntext", "1-2"},
		{"# A\n\ntext\n\n## B\nmore\n", "1-3 5-6"},
		{"# A\n```\n# not a heading\n```\n## B\nx", "1-4 5-6"},
		{"## A\n## B\nx", "1-1 2-3"},
	} {
		var got []string
		for _, s := range sections(x.Parse("a.md", c.in), strings.Split(c.in, "\n")) {
			got = append(got, fmt.Sprintf("%d-%d", s.from, s.to))
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%q: %v, want %s", c.in, got, c.want)
		}
	}
}
