package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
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
	total, linked := map[string]int{}, map[string]int{}
	syms, links, alone := 0, 0, 0
	for i, f := range g.Files {
		total[f.Lang]++
		syms += len(f.Syms)
		for _, l := range g.Links[i] {
			if l.Out {
				links++
			}
		}
		if len(g.W[i]) > 0 {
			linked[f.Lang]++
		} else {
			alone++
		}
	}
	var ls []string
	for l, n := range total {
		ls = append(ls, fmt.Sprintf("%s %d of %d", l, linked[l], n))
	}
	sort.Strings(ls)
	fmt.Printf("%s\n", ix.Root)
	fmt.Printf("code files   %d, documents %d, config files %d\n", len(g.Files), ix.Documents(), ix.Settings())
	fmt.Printf("symbols      %d\nlinks        %d\n", syms, links)
	fmt.Printf("files with links  %s\n", strings.Join(ls, ", "))
	if g.Internal > 0 {
		fmt.Printf("internal references resolved  %d of %d (%.1f%%)\n", g.Resolved, g.Internal, 100*float64(g.Resolved)/float64(g.Internal))
	}
	fmt.Printf("code files without any link   %d\n", alone)
	fmt.Printf("first build %v, nothing changed %v\n", first.Round(time.Millisecond), again.Round(time.Millisecond))
	if s := ix.Gap(true); s != "" {
		fmt.Printf("not indexed  %s\n", text.Mask(s))
	}
	if b, err := os.ReadFile(filepath.Join(ix.Root, ".gitmodules")); err == nil {
		fmt.Printf("submodules   %d, not indexed; run repokin inside them\n", strings.Count(string(b), "[submodule "))
	}
	for _, f := range g.Files {
		if f.Broken {
			fmt.Printf("only its words are known, please report it: %s\n", f.Path)
		}
	}
	n := 10
	if verbose {
		n = 200
		for i, f := range g.Files {
			if len(g.W[i]) == 0 {
				fmt.Println("  no link:", f.Path)
			}
		}
	}
	for i, m := range g.Missing {
		if i == n {
			fmt.Printf("  and %d more\n", len(g.Missing)-n)
			break
		}
		fmt.Println("  not found:", text.Mask(m))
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
	cases = slices.DeleteFunc(cases, func(c evalCase) bool { return len(c.Must) == 0 })
	if len(cases) == 0 {
		return errors.New("no case names a file that must be found")
	}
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
		head, _, _ := strings.Cut(out, "\n== ")
		named := map[string]bool{} // files of the list; a quoted document names more
		for _, w := range strings.Fields(head) {
			for _, p := range extract.Braces(w) {
				named[p] = true
			}
		}
		n, missed := 0, []string{}
		for _, m := range c.Must {
			if named[m] {
				n++
			} else {
				missed = append(missed, m)
			}
		}
		r5, r10, r20 = r5+at(5), r10+at(10), r20+at(20)
		inText += float64(n) / float64(len(c.Must))
		size += float64(text.Tokens(out))
		if verbose {
			fmt.Printf("%-40.40s R@10 %.2f list %d/%d missing %v\n", c.Name, at(10), n, len(c.Must), missed)
		}
	}
	n := float64(len(cases))
	fmt.Printf("%d cases  R@5 %.3f  R@10 %.3f  R@20 %.3f  in list %.3f  answer tokens %.0f\n", len(cases), r5/n, r10/n, r20/n, inText/n, size/n)
	return nil
}

// evalHistory measures search and links on past commits. File contents are those
// of today, so the numbers are a little too good; compare them with each other.
func evalHistory(ix *index.Index, verbose bool) error {
	cases, err := ix.Replay(150)
	if err != nil {
		return err
	}
	if len(cases) == 0 {
		return fmt.Errorf("no suitable commits: a case needs a title of three words and 2 to 8 changed code files")
	}
	recall := func(list, must []string, k int) float64 {
		n := 0
		for i, p := range list {
			for _, m := range must {
				if i < k && p == m {
					n++
				}
			}
		}
		return float64(n) / float64(len(must))
	}
	var find, plain [3]float64
	var near float64
	for _, c := range cases {
		var list []string
		for _, h := range ix.Search([]string{c.Title}) {
			if p := ix.G.Files[h.I].Path; !extract.IsTest(p) {
				list = append(list, p)
			}
		}
		words := ix.Plain([]string{c.Title})
		for i, k := range [...]int{5, 10, 20} {
			find[i] += recall(list, c.Must, k)
			plain[i] += recall(words, c.Must, k)
		}
		near += recall(ix.Neighbours(c.Must[0]), c.Must[1:], 10)
		if verbose {
			fmt.Printf("%-60.60s R@10 %.2f\n", text.Mask(c.Title), recall(list, c.Must, 10))
		}
	}
	n := float64(len(cases))
	fmt.Printf("%d commits as questions; links from the history use only older commits\n", len(cases))
	fmt.Printf("search by title     R@5 %.3f  R@10 %.3f  R@20 %.3f\n", find[0]/n, find[1]/n, find[2]/n)
	fmt.Printf("most words in file  R@5 %.3f  R@10 %.3f  R@20 %.3f\n", plain[0]/n, plain[1]/n, plain[2]/n)
	fmt.Printf("other files of the same commit, from the first one  R@10 %.3f\n", near/n)
	return nil
}
