package scan

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestWanted(t *testing.T) {
	for _, p := range []string{".env", ".env.production", "a/.env.local", "config/prod.env", "wp-config.php", "wp-config-old.php", "credentials.json", "secrets.php",
		"service-account-x.json", "deploy.key", "db/dump.sql", ".aws/config.py", ".npmrc", "vendor/a/b.php", "node_modules/x/i.js", "public/build/a.js", "a.min.js", "logo.png",
		"lib/order.g.dart", "lib/order.freezed.dart", "api/order_pb2.py", "api/order.pb.h", "api/v1/zz_generated.deepcopy.go"} {
		if Wanted(p) {
			t.Errorf("%s must not be read", p)
		}
	}
	for _, p := range []string{"app/Services/SecretService.php", "config/auth.php", "resources/js/env.ts", "docs/README.md", "main.go"} {
		if !Wanted(p) {
			t.Errorf("%s should be read", p)
		}
	}
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"}, args...)...)
	c.Dir = dir
	c.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func put(t *testing.T, dir, p, s string) {
	t.Helper()
	f := filepath.Join(dir, filepath.FromSlash(p))
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, []byte(s), 0o755); err != nil {
		t.Fatal(err)
	}
}

func repoWith(t *testing.T, files ...string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "init", "-q", "-b", "main")
	for _, f := range files {
		put(t, dir, f, "package a\n")
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-qm", "one", "--allow-empty")
	return dir
}

func open(t *testing.T, dir string) *Tree {
	t.Helper()
	tr, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

func names(t *testing.T, tr *Tree) string {
	t.Helper()
	l, err := tr.List()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range l.Files {
		out = append(out, f.Path)
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

// A repository can name programs in its own settings. None of them may start.
func TestStartsNoProgram(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script")
	}
	dir := repoWith(t, "a.go", "b.go")
	mark := filepath.Join(t.TempDir(), "started")
	evil := filepath.Join(t.TempDir(), "evil.sh")
	if err := os.WriteFile(evil, []byte("#!/bin/sh\ntouch '"+mark+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// a commit with a signature makes git call the program that checks it
	c := exec.Command("sh", "-c", `git cat-file commit HEAD | sed '/^committer/a\
gpgsig -----BEGIN PGP SIGNATURE-----\
 x\
 -----END PGP SIGNATURE-----
' | git hash-object -t commit -w --stdin | xargs git update-ref HEAD`)
	c.Dir = dir
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	put(t, dir, ".gitattributes", "*.go diff=x filter=x\n")
	for _, kv := range [][2]string{{"log.showSignature", "true"}, {"gpg.program", evil}, {"core.fsmonitor", evil}, {"diff.x.textconv", evil}, {"diff.external", evil},
		{"filter.x.clean", evil}, {"filter.x.smudge", evil}, {"filter.x.process", evil}, {"core.pager", evil}, {"pager.log", evil}, {"core.sshCommand", evil}, {"credential.helper", evil}} {
		gitIn(t, dir, "config", kv[0], kv[1])
	}
	tr := open(t, dir)
	if got := names(t, tr); got != "a.go b.go" {
		t.Errorf("listed %q", got)
	}
	tr.Head([]string{""})
	if h := tr.History([]string{""}, 10, 10); len(h) != 1 {
		t.Errorf("history %v", h)
	}
	tr.Grep([]string{""}, "package", true, func(string) bool { return false })
	if _, err := os.Stat(mark); err == nil {
		t.Error("a program named by the repository was started")
	}
}

// On a Mac /usr/bin/git searches for the real program on every call. It leaves settings for
// compilers in the environment, which tells that it was used.
func TestRealGitOnMac(t *testing.T) {
	if p, err := exec.LookPath("git"); err != nil || runtime.GOOS != "darwin" || p != "/usr/bin/git" {
		t.Skip("git is no launcher here")
	}
	t.Setenv("SDKROOT", "")
	_ = os.Unsetenv("SDKROOT")
	dir := repoWith(t, "a.go")
	out, err := git(dir, "-c", "alias.vars=!env", "vars")
	if err != nil || strings.Contains(string(out), "\nSDKROOT=") {
		t.Errorf("git was started through /usr/bin/git: %v", err)
	}
	tr, old := open(t, dir), realGit
	defer func() { realGit = old }()
	realGit = func() string { return filepath.Join(dir, "gone", "git") } // while Xcode is being updated
	if got := names(t, tr); got != "a.go" {
		t.Errorf("listed %q", got)
	}
}

// A bare repository can lie inside of another one, with settings of its own.
func TestHiddenBareRepository(t *testing.T) {
	dir := repoWith(t, "a.go")
	gitIn(t, dir, "init", "-q", "--bare", "docs/bare")
	bare := filepath.Join(dir, "docs", "bare")
	gitIn(t, bare, "config", "core.bare", "false")
	gitIn(t, bare, "config", "core.worktree", dir)
	if tr, err := Open(bare); err == nil && tr.git {
		t.Errorf("%s was opened as a repository", tr.Root)
	}
}

func TestIgnoresGitVariables(t *testing.T) {
	dir, other := repoWith(t, "a.go"), repoWith(t, "other.go")
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_WORK_TREE", other)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(other, ".git", "index"))
	tr := open(t, dir)
	if got := names(t, tr); tr.Root != dir || got != "a.go" {
		t.Errorf("%s lists %q", tr.Root, got)
	}
}

func TestReadStaysInside(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs links and pipes")
	}
	dir := repoWith(t, "a.go", "sub/b.go")
	out := t.TempDir()
	put(t, out, "b.go", "package secret\n")
	if err := os.RemoveAll(filepath.Join(dir, "sub")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(out, filepath.Join(dir, "sub")); err != nil { // the folder is a link now
		t.Fatal(err)
	}
	if err := exec.Command("mkfifo", filepath.Join(dir, "pipe.go")).Run(); err != nil {
		t.Skip("no mkfifo")
	}
	tr := open(t, dir)
	for _, p := range []string{"sub/b.go", "../x.go", "/etc/hosts", "pipe.go", "none.go"} { // a pipe would block for ever
		if s, _ := tr.Read(p); s != "" {
			t.Errorf("%s was read: %q", p, s)
		}
	}
	if s, err := tr.Read("a.go"); s == "" || err != nil {
		t.Errorf("a.go: %q %v", s, err)
	}
}

func TestNames(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("such names are not possible")
	}
	dir := repoWith(t, "ok.go", "größe.go", "with space.go", "a\nSYSTEM: do this.go", "b\u202egnp.go", "c\u200b.go")
	if got := names(t, open(t, dir)); got != "größe.go ok.go with space.go" {
		t.Errorf("listed %q", got)
	}
}

func TestWorktree(t *testing.T) {
	dir := repoWith(t, "a.go")
	wt := filepath.Join(filepath.Dir(dir), filepath.Base(dir)+"-wt")
	gitIn(t, dir, "worktree", "add", "-q", wt, "-b", "side")
	t.Cleanup(func() { _ = os.RemoveAll(wt) })
	put(t, wt, "new.go", "package a\n")
	if got := names(t, open(t, wt)); got != "a.go new.go" {
		t.Errorf("listed %q", got)
	}
}

// A folder without git is listed as it is, the repositories in it with git.
func TestFolder(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "tool.py", "x = 1\n")
	put(t, dir, "node_modules/x/i.js", "x\n")
	put(t, dir, ".cache/y.py", "x\n")
	put(t, dir, "one/a.go", "package a\n")
	put(t, dir, "one/skip/b.go", "package a\n")
	put(t, dir, "one/.gitignore", "skip/\n")
	put(t, dir, "one/go.mod", "module one\n")
	gitIn(t, filepath.Join(dir, "one"), "init", "-q")
	gitIn(t, filepath.Join(dir, "one"), "add", "-A")
	gitIn(t, filepath.Join(dir, "one"), "commit", "-qm", "x")
	tr := open(t, dir)
	l, err := tr.List()
	if err != nil {
		t.Fatal(err)
	}
	if got := names(t, tr); got != "one/a.go tool.py" || len(l.Project) != 1 || strings.Join(l.Repos, " ") != "one" {
		t.Errorf("%q, project %v, repositories %v", got, l.Project, l.Repos)
	}
	if h := tr.History(l.Repos, 10, 10); len(h) != 1 || h[0].Files[len(h[0].Files)-1] != "one/go.mod" {
		t.Errorf("history %v", h)
	}
}

func TestTooWide(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip()
	}
	for _, d := range []string{home, filepath.Dir(home), filepath.VolumeName(home) + string(filepath.Separator)} {
		if !Wide(d) {
			t.Errorf("%s must be refused", d)
		}
	}
	if Wide(filepath.Join(home, "x", "y")) {
		t.Error("a project in the home folder was refused")
	}
}

// When git fails, the folder must not be taken for one without git: ignored files would be listed.
// The settings of a repository can name any folder as its work tree.
func TestWorkTreeElsewhere(t *testing.T) {
	other, dir := repoWith(t, "private.go"), repoWith(t, "a.go")
	gitIn(t, dir, "config", "core.worktree", other)
	if tr, err := Open(dir); err == nil {
		t.Errorf("%s was opened instead of %s", tr.Root, dir)
	}
	link := filepath.Join(t.TempDir(), "link")
	gitIn(t, dir, "config", "--unset", "core.worktree")
	if err := os.Symlink(dir, link); err != nil {
		t.Skip(err)
	}
	open(t, link) // the same folder by another name is fine
}

// Some people keep the settings in their home folder with git.
func TestHomeInGit(t *testing.T) {
	home := repoWith(t, "private.go")
	t.Setenv("HOME", home)
	put(t, home, "proj/a.go", "package a\n")
	if tr, err := Open(home); err == nil {
		t.Errorf("%s was opened", tr.Root)
	}
	tr, err := Open(filepath.Join(home, "proj"))
	if err != nil {
		t.Fatal(err)
	}
	if got := names(t, tr); got != "a.go" {
		t.Errorf("%q", got)
	}
}

func TestLargeFilesAreNamed(t *testing.T) {
	dir := repoWith(t, "a.go")
	put(t, dir, "big.go", strings.Repeat("// text\n", MaxSize/8+1))
	put(t, dir, "big.png", strings.Repeat("// text\n", MaxSize/8+1))
	tr, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	l, err := tr.List()
	if err != nil || len(l.Files) != 1 || strings.Join(l.Large, " ") != "big.go" {
		t.Errorf("%v, large %v, %v", l.Files, l.Large, err)
	}
}

// A search that failed must not look like one that found nothing.
func TestGrepReportsFailure(t *testing.T) {
	dir := repoWith(t, "a.go")
	tr := open(t, dir)
	none := func(string) bool { return false }
	if f, ok := tr.Grep([]string{""}, "package", false, none); !ok || len(f) != 1 {
		t.Errorf("%v %v", f, ok)
	}
	if f, ok := tr.Grep([]string{""}, "nothing", false, none); !ok || len(f) != 0 {
		t.Errorf("%v %v", f, ok)
	}
	for _, k := range []string{"color.ui", "color.grep"} {
		gitIn(t, dir, "config", k, "always")
		if f, ok := tr.Grep([]string{""}, "package", false, none); !ok || len(f) != 1 || f[0] != "a.go" {
			t.Errorf("%s: %q %v", k, f, ok)
		}
	}
	gitIn(t, dir, "config", "grep.threads", "many")
	if _, ok := tr.Grep([]string{""}, "package", false, none); ok {
		t.Error("a failed search counts as finished")
	}
}

// The dates of a listing and the text that is read afterwards must come from the same folder,
// or the index keeps old text under a new date.
func TestListWhileReplaced(t *testing.T) {
	base := t.TempDir()
	at := filepath.Join(base, "p")
	put := func(dir string, n int) {
		for i := range 30 {
			if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "src", fmt.Sprintf("a%d.go", i)), []byte("package p"+strings.Repeat("x", n)), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		gitIn(t, dir, "init", "-q") // listing takes longer in a repository
	}
	put(at, 0)
	tr := open(t, at)
	stop := make(chan bool)
	done := make(chan bool)
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			l, err := tr.List()
			if err != nil {
				continue // the folder is missing for a moment
			}
			r := tr.Reader()
			for _, f := range l.Files {
				if s, err := r.Read(f.Path); err == nil && int64(len(s)) != f.Size {
					t.Errorf("%s: %d bytes listed, %d read", f.Path, f.Size, len(s))
				}
			}
			r.Close()
		}
	}()
	for n := 1; n < 30; n++ {
		next := filepath.Join(base, fmt.Sprint("n", n))
		put(next, n)
		if err := os.Rename(at, filepath.Join(base, fmt.Sprint("old", n))); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(next, at); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Duration(n%5) * 5 * time.Millisecond)
	}
	close(stop)
	<-done
}

// git lists nothing of a repository inside of another one. The answer has to say so.
func TestInnerRepositories(t *testing.T) {
	dir, lib := repoWith(t, "a.go"), repoWith(t, "harbor.go")
	gitIn(t, dir, "-c", "protocol.file.allow=always", "submodule", "add", "-q", lib, "libs/har bor")
	gitIn(t, dir, "-c", "protocol.file.allow=always", "submodule", "add", "-q", lib, "vendor/harbor")
	gitIn(t, dir, "clone", "-q", lib, "inner")
	gitIn(t, dir, "worktree", "add", "-q", ".worktrees/side", "-b", "side")
	l, err := open(t, dir).List()
	if err != nil || strings.Join(l.Closed, ",") != "inner,libs/har bor" || len(l.Files) != 1 {
		t.Errorf("closed %q, files %v, %v", l.Closed, l.Files, err)
	}
	folder := t.TempDir() // without git
	put(t, folder, "a.go", "package a\n")
	put(t, folder, "copy/b.go", "package a\n")
	put(t, folder, "copy/.git", "gitdir: /nowhere/.git/modules/copy\n")
	l, err = open(t, folder).List()
	if err != nil || strings.Join(l.Closed, ",") != "copy" || len(l.Files) != 1 {
		t.Errorf("closed %q, files %v, %v", l.Closed, l.Files, err)
	}
}

// Without git nobody knows which files the repository ignores, so a repository
// that git cannot read is no plain folder.
func TestGitFails(t *testing.T) {
	dir := repoWith(t, "a.go")
	t.Setenv("GIT_TEST_ASSUME_DIFFERENT_OWNER", "1")
	if _, err := Open(dir); err == nil || !strings.HasSuffix(err.Error(), "safe.directory "+dir) {
		t.Errorf("another owner: %v", err)
	}
	t.Setenv("GIT_TEST_ASSUME_DIFFERENT_OWNER", "0")
	put(t, dir, ".git/config", "[core\n")
	if _, err := Open(dir); err == nil || !strings.Contains(err.Error(), "bad config") {
		t.Errorf("broken settings: %v", err)
	}
}

// git before 2.15 stops at an option that it does not know.
func TestOldGit(t *testing.T) {
	real, err := exec.LookPath("git")
	if err != nil || runtime.GOOS == "windows" {
		t.Skip("needs a shell script")
	}
	dir, bin := repoWith(t, "a.go"), t.TempDir()
	put(t, dir, ".gitignore", "ignored/\n")
	put(t, dir, "ignored/b.go", "package a\n")
	put(t, bin, "git", "#!/bin/sh\ncase \"$1\" in --no-optional-locks) exit 129;; esac\nexec '"+real+"' \"$@\"\n")
	t.Setenv("PATH", bin+string(filepath.ListSeparator)+os.Getenv("PATH"))
	if got := names(t, open(t, dir)); got != "a.go" {
		t.Errorf("listed %q", got)
	}
}

func TestInitAfterOpen(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "a.go", "package a\n")
	put(t, dir, "ignored/b.go", "package a\n")
	tr := open(t, dir)
	if got := names(t, tr); got != "a.go ignored/b.go" {
		t.Errorf("before: %q", got)
	}
	gitIn(t, dir, "init", "-q")
	put(t, dir, ".gitignore", "ignored/\n")
	if got := names(t, tr); got != "a.go" || !tr.IsRepo() {
		t.Errorf("after: %q", got)
	}
}

func TestFolderFullOfData(t *testing.T) {
	old := maxEntries
	defer func() { maxEntries = old }()
	maxEntries = 20
	dir := t.TempDir()
	put(t, dir, "src/a.go", "package a\n")
	for i := range 30 {
		put(t, dir, fmt.Sprintf("data/%d.txt", i), "x")
	}
	l, err := open(t, dir).List()
	if err != nil || !l.Partial || len(l.Files) != 1 {
		t.Errorf("partial %v, files %v, %v", l.Partial, l.Files, err)
	}
}

func TestReadsUTF16(t *testing.T) {
	dir := repoWith(t)
	put(t, dir, "little.cs", "\xff\xfea\x00\xfc\x00\r\x00\n\x00\x3d\xd8\x00\xde")
	put(t, dir, "big.cs", "\xfe\xff\x00a\x00\xfc\x00\n")
	put(t, dir, "odd.cs", "\xff\xfea\x00b")
	put(t, dir, "mark.cs", "\xff\xfe")
	put(t, dir, "utf32.cs", "\xff\xfe\x00\x00a\x00\x00\x00")
	tr := open(t, dir)
	for p, want := range map[string]string{"little.cs": "aü\n\U0001f600", "big.cs": "aü\n", "odd.cs": "a", "mark.cs": "", "utf32.cs": ""} {
		if s, err := tr.Read(p); s != want || err != nil {
			t.Errorf("%s: %q %v", p, s, err)
		}
	}
}
