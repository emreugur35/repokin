package index

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// An index that followed many changes must give the answers of a new one.
func TestUpdatesLeaveNoTrace(t *testing.T) {
	r := repo{t, t.TempDir()} // a folder without git, where a step takes a few milliseconds
	rnd := rand.New(rand.NewPCG(7, 7))
	word := func() string {
		l := strings.Fields("order invoice cart total price refund customer limit parse cache ticket route export vendor")
		return l[rnd.IntN(len(l))]
	}
	title := func(s string) string { return strings.ToUpper(s[:1]) + s[1:] }
	files := []string{"app/cart.go"}
	file := func() string { return files[rnd.IntN(len(files))] }
	clock := time.Now().Add(-time.Hour)
	stamp := func(p string) { // two versions never share a time, also where the clock of the disk is coarse
		clock = clock.Add(time.Second)
		if err := os.Chtimes(filepath.Join(r.dir, p), clock, clock); err != nil {
			t.Fatal(err)
		}
	}
	write := func(p string) {
		name, other, s := baseName(p), baseName(file()), ""
		switch path.Ext(p) {
		case ".go":
			s = fmt.Sprintf("package app\n\n// %s %s\nfunc %s() { %s(); %s%s() }\n", word(), word(), title(name), title(other), word(), title(word()))
		case ".ts":
			s = fmt.Sprintf("import { %s } from './%s';\nexport const MAX_%s_%s = 4;\nexport function %s() {\n  return %s(%s);\n}\n", other, other, strings.ToUpper(word()), strings.ToUpper(word()), name, other, word())
		case ".py":
			s = fmt.Sprintf("from app.%s import %s\n\ndef %s():\n    return '%s %s'\n", other, other, name, word(), word())
		case ".md":
			s = fmt.Sprintf("# %s\n\nSee %s. %s\n\n## %s %s\n", title(word()), file(), word(), word(), word())
		}
		r.write(p, s+strings.Repeat("\n", rnd.IntN(4)))
		stamp(p)
	}
	unused := func() string {
		dir := [...]string{"app", "src/lib", "docs"}[rnd.IntN(3)]
		return dir + "/" + word() + title(word()) + [...]string{".go", ".ts", ".py", ".md"}[rnd.IntN(4)]
	}
	add := func() {
		if p := unused(); !slices.Contains(files, p) {
			write(p)
			files = append(files, p)
		}
	}
	write(files[0])
	for len(files) < 60 {
		add()
	}
	open := func() *Index {
		ix, err := Open(r.dir)
		if err != nil {
			t.Fatal(err)
		}
		return ix
	}
	old := open()
	for step := range 30 {
		n := 1 + rnd.IntN(3)
		if step%10 == 9 {
			n = 80 // such as another branch
		}
		did := ""
		for range n {
			p := file()
			switch k := rnd.IntN(10); {
			case k < 5:
				write(p)
				did += " edit " + p
			case k < 7:
				add()
				did += " add"
			case k < 9:
				q := unused()
				if slices.Contains(files, q) {
					continue
				}
				if err := os.Rename(filepath.Join(r.dir, p), filepath.Join(r.dir, q)); err != nil {
					t.Fatal(err)
				}
				files[slices.Index(files, p)] = q
				did += " rename " + p + " " + q
			default:
				if err := os.Remove(filepath.Join(r.dir, p)); err != nil {
					t.Fatal(err)
				}
				files = slices.DeleteFunc(files, func(q string) bool { return q == p })
				did += " delete " + p
			}
		}
		fresh := open()
		ask := [][]string{{word(), word()}, {word() + title(word()), word()}, {"MAX_" + strings.ToUpper(word()+"_"+word())}}
		about := []string{file(), file(), file()}
		answers := func(ix *Index) (out []string) {
			for _, k := range ask {
				out = append(out, find(t, ix, k...))
			}
			for _, p := range about {
				s, err := ix.Related(p, "", 0)
				out = append(out, fmt.Sprint(s, err))
			}
			return out
		}
		a, b := answers(old), answers(fresh)
		for i := range a {
			if a[i] != b[i] {
				t.Fatalf("step %d,%s: the answer differs from that of a new index:\n%s\n---\n%s", step, did, a[i], b[i])
			}
		}
		for i, l := range [...][2]*bm25{{old.name, fresh.name}, {old.full, fresh.full}, {old.docs, fresh.docs}} {
			if !reflect.DeepEqual(l[0].files, l[1].files) || l[0].avg != l[1].avg {
				t.Fatalf("step %d,%s: word index %d differs from a new one", step, did, i)
			}
		}
	}
}

// An edit costs as much as the file, not as much as the project.
func TestAnEditIsCheap(t *testing.T) {
	r := repo{t, t.TempDir()}
	for i := range 300 {
		var s strings.Builder
		for k := range 300 {
			fmt.Fprintf(&s, "word%da ", i+k)
		}
		r.write(fmt.Sprintf("src/f%d.go", i), "package src\n\n// "+s.String()+"\n")
	}
	ix, err := Open(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	refresh := func() uint64 {
		var a, b runtime.MemStats
		runtime.ReadMemStats(&a)
		if n, err := ix.Refresh(); n == 0 || err != nil {
			t.Fatal(n, err)
		}
		runtime.ReadMemStats(&b)
		return b.TotalAlloc - a.TotalAlloc
	}
	first := refresh()
	r.write("src/f7.go", "package src\n\n// another text\n")
	if edit := refresh(); edit > first/8 {
		t.Errorf("%d kB for the first index and %d kB after one edit", first>>10, edit>>10)
	}
}
