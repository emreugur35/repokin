package extract

import (
	"strings"
	"testing"
	"time"
)

// A file at the size limit must stay cheap even when it is broken on purpose.
func TestLargeBrokenFiles(t *testing.T) {
	if raceOn || testing.Short() {
		t.Skip("slow, and the race detector makes timing meaningless")
	}
	const size = 390_000
	for name, unit := range map[string]string{
		"open functions": "function a() {\n", "open quotes": "'a\n", "heredocs": "$a = <<<X\n", "templates": "`${", "comments": "/* a\n",
		"calls": "Route::get('/a', [A::class, 'b'])\n", "groups": "Route::prefix('a')->group(function () {\n", "braces": "{a,b}/", "regex": "=/a[\n", "imports": "import a\n", "words": "a.b/c ",
		"indents": "  \n", "defs": "def a\n", "classes": "class A {\n", "attributes": "@a(\n", "quotes3": "\"\"\"\n", "chars": "'\\", "generics": "A<", "types": "A a ", "chain": "a::", "uses": "use a::{", "stars": "a* ", "parens": "a(", "numbers": "1, ", "lists": "[\"a\", ", "consts": "A_B = 1\n", "at": "@", "php classes": "class A\n", "php functions": "function a(\n", "php constants": "const A =\n", "open regex": "=/[", "regex in call": "(/[a", "hash": "#[a]\n", "spaces": "a                ",
		"alias lists": "alias A.{\n", "branches": "#if\n#el\n{\n", "nested branches": "#if A\n#else\nif (x) {\n", "macros": "class A_B C ", "tuples": "public (a, b) ", "methods": "  a(\n", "rescues": "def a\nrescue\n", "module names": "__MODULE__\n",
		"namespaces": "namespace a {\n", "open values": "let a=(\n", "open fields": "a.b=<T,\n", "chains": "a.b = ", "heredoc heads": "a <<A\n", "ruby constants": "  A = [\n", "conflicts": "\n<<<<<<< a\n=======\n>>>>>>> b\n", "broken declarations": "func a(\n",
		"long macros": "#define a(x) \\\n", "operators": "a operator==(\n", "constructors": "class A {\n  A(int a) : a(\n", "class templates": "template <class T> class A {\n", "annotated": "@a class A\n", "values": "static final A a = (\n",
		"escaped quotes": "\\\"\n", "getters": "  var a: A\n  get(\n", "ends of attributes": "func a\n)]\n", "shell functions": "a() {\n", "assigned functions": "a = function(\n", "constant tables": "const A: a = [\n", "initializers": "init(a\n  :\n",
		"names in strings": "'A\\A.a.a' ", "partials": "render \"a ", "associations": "has_many :a\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := strings.Repeat(unit, size/len(unit))
			for _, p := range []string{"routes/a.php", "a.tsx", "a.blade.php", "a.md", "a.rst", "a.1", "a.go", "a.py", "a.java", "a.kt", "a.scala", "a.cs", "a.cc", "a.rs", "a.rb", "a.swift", "a.dart", "a.ex", "a.lua", "a.sh", "a.proto", "a.graphql", "a.scss", "views/a.html", "a.vue"} {
				if strings.HasSuffix(p, ".php") {
					src = "<?php\n" + src
				}
				quick(t, p, src)
			}
		})
	}
	// These need a beginning and an end to do harm.
	quick(t, "tests/ATest.php", "<?php\n$this->get('"+strings.Repeat("{$a", size/3)+"')")
	quick(t, "a.ex", "defmodule A"+strings.Repeat("b", 20_000)+" do\n"+strings.Repeat("__MODULE__\n", 34_000))
	quick(t, "a.c", strings.Repeat("#if\n#el\n{\n", 23_000)+strings.Repeat("#endif\n", 23_000))
	quick(t, "a.md", strings.Repeat("{a,b}/", size/6)+"x.md")
}

func quick(t *testing.T, p, src string) {
	t.Helper()
	t0 := time.Now()
	Parse(p, src)
	if d := time.Since(t0); d > 5*time.Second {
		t.Errorf("%s took %v", p, d.Round(time.Millisecond))
	}
}
