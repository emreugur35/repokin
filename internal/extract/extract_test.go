package extract

import (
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
		for _, p := range []string{"routes/a.php", "a.tsx", "a.blade.php", "a.md", "a.go", "a.py", "a.java", "a.kt", "a.scala", "a.cs", "a.cc", "a.rs", "a.rb", "a.swift", "a.dart", "a.ex", "a.lua", "a.sh", "a.proto", "a.graphql", "a.scss", "views/a.html", "a.vue"} {
			t0 := time.Now()
			got := parse(p, s)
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
