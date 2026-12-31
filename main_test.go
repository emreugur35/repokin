package main

import (
	"flag"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	for in, want := range map[string]string{
		"-C x a b":      "x 0 a|b",
		"a -C x b":      "x 0 a|b",
		"a b -budget 9": ". 9 a|b",
		"a -- -C b":     ". 0 a|-C|b",
		"":              ". 0 ",
	} {
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		dir, n := fs.String("C", ".", ""), fs.Int("budget", 0, "")
		args := parse(fs, strings.Fields(in))
		if got := *dir + " " + string(rune('0'+*n)) + " " + strings.Join(args, "|"); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
