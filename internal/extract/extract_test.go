package extract

import (
	"runtime"
	"strings"
	"testing"
	"time"
)

func sym(t *testing.T, f *File, name string, a, b int) {
	t.Helper()
	for _, s := range f.Syms {
		if s.Name == name {
			if s.Start != a || s.End != b {
				t.Errorf("%s: lines %d-%d, want %d-%d", name, s.Start, s.End, a, b)
			}
			return
		}
	}
	t.Errorf("%s not found in %v", name, f.Syms)
}

func ref(f *File, k RefKind, n string) bool {
	for _, r := range f.Refs {
		if r.Kind == k && r.Name == n {
			return true
		}
	}
	return false
}

func TestPHP(t *testing.T) {
	src := `<?php

namespace App\Services;

use App\Models\{User, Plan as P};
use App\Mail\Welcome;

/**
 * Sends the mails. Nothing else.
 */
final class Mailer
{
    public const MAX_MAILS_PER_DAY = 5; // } not a brace

    public function send(User $u): void
    {
        $s = "a } brace { in {$u->name} text";
        # } old comment
        $sql = <<<SQL
            select } from x
            SQL;
        Helper::run('mail.welcome');
        view('emails.hello');
    }

    private function other() { return P::find(1); }
}
`
	f := Parse("app/Services/Mailer.php", src)
	sym(t, f, "Mailer", 11, 27)
	sym(t, f, "MAX_MAILS_PER_DAY", 13, 13)
	sym(t, f, "send", 15, 24)
	sym(t, f, "other", 26, 26)
	if f.Role != "Sends the mails" {
		t.Errorf("role %q", f.Role)
	}
	for _, c := range []struct {
		k RefKind
		n string
	}{{Class, `App\Models\User`}, {Class, `App\Models\Plan`}, {Class, `App\Mail\Welcome`}, {SameNS, "Helper"}, {View, "emails.hello"}, {MaybeView, "mail.welcome"}} {
		if !ref(f, c.k, c.n) {
			t.Errorf("missing reference %v %s in %v", c.k, c.n, f.Refs)
		}
	}
}

func TestRoutes(t *testing.T) {
	src := `<?php
use App\Http\Controllers\OrderController;
Route::prefix('admin')->name('admin.')->group(function () {
    Route::prefix('orders')->group(function () {
        Route::get('/{order}', [OrderController::class, 'show'])->name('orders.show');
    });
    Route::inertia('/home', 'Admin/Home');
});
Route::match(['get', 'post'], '/x', OrderController::class);
`
	f := Parse("routes/web.php", src)
	want := []Route{
		{Verb: "get", URI: "/admin/orders/{order}", Name: "admin.orders.show", Class: `App\Http\Controllers\OrderController`},
		{Verb: "inertia", URI: "/admin/home", Page: "Admin/Home"},
		{Verb: "match", URI: "/x", Class: `App\Http\Controllers\OrderController`},
	}
	if len(f.Routes) != len(want) {
		t.Fatalf("routes %+v", f.Routes)
	}
	for i := range want {
		if f.Routes[i] != want[i] {
			t.Errorf("route %d: %+v, want %+v", i, f.Routes[i], want[i])
		}
	}
}

func TestJS(t *testing.T) {
	src := "import A, { b } from '@/Lib/a';\nimport './side.css';\n\nexport const LIMIT = 5;\n\n" +
		"export default function Page({\n  id,\n}: Props) {\n  const save = async () => {\n    await http.post(`/api/orders/${id}/pay`, { a: '}' });\n  };\n  return <p>Don't {b} stop</p>;\n}\n\n" +
		"const re = /[}{]/g;\nexport class Api {\n  async load(id: string) {\n    return id;\n  }\n}\n"
	f := Parse("resources/js/Pages/Page.tsx", src)
	sym(t, f, "LIMIT", 4, 4)
	sym(t, f, "Page", 6, 13)
	sym(t, f, "save", 9, 11)
	sym(t, f, "Api", 16, 20)
	sym(t, f, "load", 17, 19)
	if !ref(f, Module, "@/Lib/a") || !ref(f, Module, "./side.css") || !ref(f, URL, "/api/orders/1/pay") {
		t.Errorf("refs %v", f.Refs)
	}
}

func TestDocAndGo(t *testing.T) {
	d := Parse("docs/a.md", "# Title\n\nSee `app/{A,B}.php`.\n")
	if d.Role != "Title" || !ref(d, DocPath, "app/A.php") || !ref(d, DocPath, "app/B.php") {
		t.Errorf("%+v", d)
	}
	g := Parse("a.go", "package a\n\nfunc (s *S) Run() error {\n\treturn nil\n}\n\ntype S struct {\n\tx int\n}\n")
	sym(t, g, "Run", 3, 5)
	sym(t, g, "S", 7, 9)
}

// Broken input must never panic or lose the line structure.
func FuzzParse(f *testing.F) {
	for _, s := range []string{"<?php /*", "<?php '", "`${`", "<<<X\n", "a/[", "<?php Route::get('", "{{--", "const a = {",
		"\"\"\"", "'\\", "r#\"", "/*", "--[[", "=begin\n", "class A\n  def b", "fn a() -> Vec<'a, {", "[A]\nclass B", "@a\n@b\nfun c() =", "package a\nfunc (", "x = [\n1,\n2", "impl A for", "{% include \""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		for _, p := range []string{"routes/a.php", "a.tsx", "a.blade.php", "a.md", "a.1", "a.go", "a.py", "a.java", "a.kt", "a.scala", "a.cs", "a.cc", "a.rs", "a.rb", "a.swift", "a.dart", "a.ex", "a.lua", "a.sh", "a.proto", "a.graphql", "a.scss", "views/a.html", "a.vue", "a.rst", "a.yml", "a.sql", "bin/a"} {
			t0 := time.Now()
			got := parse(p, s)
			Data(p, s)
			if d := time.Since(t0); d > 2*time.Second && !raceOn {
				t.Fatalf("%s took %v", p, d)
			}
			for _, y := range got.Syms {
				if y.Start < 1 || y.End < y.Start || y.End > strings.Count(s, "\n")+1 {
					t.Fatalf("%s: bad range %+v", p, y)
				}
			}
		}
		for _, php := range []bool{true, false} {
			c, b := blank(s, php)
			if len(c) != len(s) || len(b) != len(s) || strings.Count(b, "\n") != strings.Count(s, "\n") {
				t.Fatal("blank changed the layout")
			}
		}
		for lang, st := range styles {
			c, b := blankFor(s, st)
			if len(c) != len(s) || len(b) != len(s) || strings.Count(b, "\n") != strings.Count(s, "\n") {
				t.Fatalf("%s: blankFor changed the layout", lang)
			}
		}
	})
}

// A word that was seen before must not cost memory again: words are half of the
// work of the first index.
func TestKnownWordsAreCheap(t *testing.T) {
	src := strings.Repeat("The OrderTotal and the HttpServer share RouteNames.\n", 2000)
	Parse("a.md", src)
	if n := testing.AllocsPerRun(5, func() { Parse("a.md", src) }); n > 200 {
		t.Errorf("%.0f allocations for the same few words", n)
	}
}

// The index keeps the names of a file, not its text.
func TestNamesDoNotKeepTheText(t *testing.T) {
	heap := func() int {
		var m runtime.MemStats
		for range 3 { // what lies in a pool goes with the second one
			runtime.GC()
		}
		runtime.ReadMemStats(&m)
		return int(m.HeapAlloc)
	}
	for p, src := range map[string]string{
		"a.ts":  "import { a } from './b'\nexport const LIMIT_OF_ITEMS = 3\nexport class Shop {\n  open() {\n    return 3\n  }\n}\n",
		"a.go":  "package a\n\nimport \"fmt\"\n\nfunc Shop() { fmt.Println(3, 3) }\n",
		"a.php": "<?php\nnamespace A;\nuse B\\C;\nclass Shop extends C { const SIZES = ['a1', 'b2', 'c3']; }\n",
		"a.cs":  "using A.B;\nnamespace C;\nclass Shop { void Open() { var a = 3; } }\n",
		"a.md":  "# Shop\n\nSee a/b.go and 3 more, 3 in all.\n",
	} {
		before := heap()
		var files []*File
		for range 30 {
			files = append(files, Parse(p, src+strings.Repeat(" \n", 50_000)))
		}
		if kept := (heap() - before) / len(files); kept > 20_000 {
			t.Errorf("%s: a text of 100 kB keeps %d kB in memory", p, kept/1000)
		}
		runtime.KeepAlive(files)
	}
}

// Lines are looked at before a pattern runs on them. These are easy to lose.
func TestDefinitionsOverLines(t *testing.T) {
	for _, c := range []struct{ path, src, want string }{
		{"a.ts", "export default async\nfunction load(\n  a) {\n}\nclass A {\n\n  public async save(\n    a) {\n    if (a) {\n      b()\n    }\n  }\n}\n", "load A save"},
		{"a.php", "<?php\n/** Keeps the orders. More. */\n#[Entity] #[Table('a')]\nfinal\nreadonly class Order {\n  final public const string MAX_A = 'b';\n  abstract protected\n  function total(\n  ): int;\n}\n", "Order MAX_A total"},
		{"a.cc", "int\nmain(int a) {\n  run(a);\n  return f(a);\n}\n#define MAX_ITEMS 4\nconst int MIN_ITEMS = 3;\nLOG_CALL(a);\n", "main MAX_ITEMS MIN_ITEMS"},
		{"a.cs", "class A {\n  public (int a, string b) Find(int c) {\n  }\n}\n", "A Find"},
	} {
		f := Parse(c.path, c.src)
		var got []string
		for _, s := range f.Syms {
			got = append(got, s.Name)
		}
		if g := strings.Join(got, " "); g != c.want {
			t.Errorf("%s: got %q, want %q", c.path, g, c.want)
		}
		if c.path == "a.php" && f.Role != "Keeps the orders" {
			t.Errorf("role is %q", f.Role)
		}
	}
	var got []string
	for _, r := range Parse("a.md", "See src/{a,\nb}.go, {not closed.py or {x y}/c.tsx. v1.2 and .github/d.md.").Refs {
		got = append(got, r.Name)
	}
	if g := strings.Join(got, " "); g != "src/a.go src/b.go closed.py xy/c.tsx .github/d.md" {
		t.Errorf("paths: %q", g)
	}
	got = nil
	for _, r := range Parse("a.ex", "defmodule Shop.Web do\n  alias Shop.{Order, Item}\n  def a, do: Order.Line.new(Ecto.Query.from(x), xShop.Y)\nend\n").Refs {
		got = append(got, r.Name)
	}
	if g := strings.Join(got, " "); g != "Shop.Web Shop.Order Shop.Item Shop.Order.Line Ecto.Query Y" {
		t.Errorf("names: %q", g)
	}
}
