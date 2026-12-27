package main

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"repokin/internal/extract"
	"repokin/internal/index"
	"repokin/internal/text"
)

// check prints what the index knows, so that gaps are visible.
func check(ix *index.Index, verbose bool) error {
	t := time.Now()
	if _, err := ix.Refresh(); err != nil {
		return err
	}
	first := time.Since(t)
	t = time.Now()
	if _, err := ix.Refresh(); err != nil {
		return err
	}
	again := time.Since(t)
	g := ix.G
	langs := map[string]int{}
	syms, links, alone := 0, 0, 0
	for i, f := range g.Files {
		langs[f.Lang]++
		syms += len(f.Syms)
		links += len(g.Links[i])
		if len(g.W[i]) == 0 && (f.Lang == "php" || f.Lang == "js" || f.Lang == "blade") {
			alone++
		}
	}
	var ls []string
	for l, n := range langs {
		ls = append(ls, fmt.Sprintf("%s %d", l, n))
	}
	sort.Strings(ls)
	fmt.Printf("%s\n", ix.Root)
	fmt.Printf("code files   %d (%s)\n", len(g.Files), strings.Join(ls, ", "))
	fmt.Printf("symbols      %d\nlinks        %d\n", syms, links/2)
	if g.Internal > 0 {
		fmt.Printf("internal references resolved  %d of %d (%.1f%%)\n", g.Resolved, g.Internal, 100*float64(g.Resolved)/float64(g.Internal))
	}
	fmt.Printf("code files without any link   %d\n", alone)
	fmt.Printf("first build %v, nothing changed %v\n", first.Round(time.Millisecond), again.Round(time.Millisecond))
	if ix.Truncated > 0 {
		fmt.Printf("left out     %d files, the repository is above the supported size\n", ix.Truncated)
	}
	n := 10
	if verbose {
		n = 200
	}
	for i, m := range g.Missing {
		if i == n {
			fmt.Printf("  and %d more\n", len(g.Missing)-n)
			break
		}
		fmt.Println("  not found:", m)
	}
	return nil
}

type evalCase struct {
	Name     string   `json:"name"`
	Keywords []string `json:"keywords"`
	Must     []string `json:"must"`
}

// eval measures how many of the expected files the search returns.
func eval(ix *index.Index, file string, tokens int, verbose bool) error {
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var cases []evalCase
	if err := json.Unmarshal(b, &cases); err != nil {
		return err
	}
	if _, err := ix.Refresh(); err != nil {
		return err
	}
	var r5, r10, r20, inText, size float64
	for _, c := range cases {
		var list []string
		for _, h := range ix.Search(c.Keywords) {
			if p := ix.G.Files[h.I].Path; !extract.IsTest(p) && !strings.Contains(p, "/migrations/") {
				list = append(list, p)
			}
		}
		at := func(k int) float64 {
			n := 0
			for _, m := range c.Must {
				for i, p := range list {
					if i < k && p == m {
						n++
					}
				}
			}
			return float64(n) / float64(len(c.Must))
		}
		out, err := ix.FindContext(c.Keywords, tokens)
		if err != nil {
			return err
		}
		n, missed := 0, []string{}
		for _, m := range c.Must {
			if strings.Contains(out, m) {
				n++
			} else {
				missed = append(missed, m)
			}
		}
		r5, r10, r20 = r5+at(5), r10+at(10), r20+at(20)
		inText += float64(n) / float64(len(c.Must))
		size += float64(text.Tokens(out))
		if verbose {
			fmt.Printf("%-40.40s R@10 %.2f answer %d/%d missing %v\n", c.Name, at(10), n, len(c.Must), missed)
		}
	}
	n := float64(len(cases))
	fmt.Printf("%d cases  R@5 %.3f  R@10 %.3f  R@20 %.3f  in answer %.3f  answer tokens %.0f\n", len(cases), r5/n, r10/n, r20/n, inText/n, size/n)
	return nil
}
