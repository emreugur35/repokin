// Package scan lists and reads the files of a folder that are safe and useful to index.
//
// All git commands and all file reads of the program go through this package,
// because it holds the protection against repositories that were prepared to do harm.
package scan

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"

	"repokin/internal/extract"
	"repokin/internal/text"
)

// MaxSize is the largest file that is read. Larger files are data or bundles.
const MaxSize = 400_000

// maxEntries is how much of a folder without git is looked at. Only tests change it.
var maxEntries = 60_000

var errNotRepo = errors.New("not a git repository")

// File is one indexable file. Path is relative to the root, with slashes.
type File struct {
	Path  string
	Size  int64
	Mtime int64
}

// Tree is a git repository, or a folder that may hold several of them.
type Tree struct {
	Root string
	dir  atomic.Pointer[os.Root] // no read can leave this folder, also not through a link
	git  bool
	kind map[string]kind // of every path in the last listing
}

// kind says what a path is good for. The patterns behind it cost more than the
// rest of a listing, so an answer is kept while the path exists.
type kind byte

const (
	other kind = 1 << iota
	wanted
	defines // the project file of a language, such as go.mod or package.json
	loose   // not indexed, but an answer may say that it holds a word
)

func kindOf(p string) kind {
	k := other
	if project(p) {
		k |= defines
	}
	if Wanted(p) {
		k |= wanted
	} else if visible(p) && !Secret(p) && !skipDir.MatchString(p) && !bundle.MatchString(path.Base(p)) {
		k |= loose
	}
	return k
}

// Open finds the repository that contains dir. A folder outside of any
// repository is used as it is, unless it is far too wide to be a project.
func Open(dir string) (*Tree, error) {
	root, err := top(dir)
	if err == nil && Wide(root) { // a home folder that is kept in git, to save its settings
		err = errNotRepo
	}
	t := &Tree{Root: root, git: err == nil}
	if errors.Is(err, errNotRepo) {
		if t.Root, err = filepath.Abs(dir); err == nil && Wide(t.Root) {
			err = fmt.Errorf("%s is not a project folder; start repokin in the project, or add \"-C\", \"/path/to/project\" to its arguments", t.Root)
		}
	}
	if err != nil {
		return nil, err
	}
	return t, t.reopen()
}

// reopen opens the root again when another folder is now at its path, for example
// after the project was cloned a second time.
func (t *Tree) reopen() error {
	if t.current() {
		return nil
	}
	dir, err := os.OpenRoot(t.Root)
	if err == nil {
		t.dir.Store(dir) // the old one may still be read from; it is closed when nothing uses it
	}
	return err
}

// current reports whether the open root is the folder that is at its path now.
func (t *Tree) current() bool {
	old := t.dir.Load()
	if old == nil {
		return false
	}
	a, err1 := old.Stat(".")
	b, err2 := os.Stat(t.Root)
	return err1 == nil && err2 == nil && os.SameFile(a, b)
}

// Wide reports whether a folder is the home folder or lies above it.
func Wide(dir string) bool {
	if dir == filepath.Dir(dir) {
		return true
	}
	home, err := os.UserHomeDir()
	return err == nil && holds(dir, home)
}

// environ is the environment for git. Variables that point git at another
// repository are removed, and git must neither ask questions nor use the network.
func environ() []string {
	drop := map[string]bool{"GIT_DIR": true, "GIT_WORK_TREE": true, "GIT_INDEX_FILE": true, "GIT_PREFIX": true, "GIT_COMMON_DIR": true, "GIT_OBJECT_DIRECTORY": true, "GIT_ALTERNATE_OBJECT_DIRECTORIES": true, "GIT_NAMESPACE": true}
	var env []string
	for _, v := range os.Environ() {
		if k, _, _ := strings.Cut(v, "="); !drop[k] {
			env = append(env, v)
		}
	}
	return append(env, "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=none", "LC_ALL=C")
}

// realGit finds the program behind /usr/bin/git on a Mac, which only looks for it, every time.
// That takes longer than listing the files of a project.
var realGit = sync.OnceValue(func() string {
	if p, err := exec.LookPath("git"); err != nil || runtime.GOOS != "darwin" || p != "/usr/bin/git" {
		return "git"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, "/usr/bin/xcrun", "--find", "git")
	c.WaitDelay = time.Second
	out, _ := c.Output()
	return cmp.Or(strings.TrimSpace(string(out)), "git")
})

// program is the git to start. The real one is gone while Xcode is being updated.
func program() string {
	if p := realGit(); filepath.IsAbs(p) {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "git"
}

// git runs a read-only git command in dir. It never takes the optional locks, so
// it cannot collide with the user's own git commands, and it switches off the
// settings with which a repository could start a program.
func git(dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, program(), append([]string{"-c", "core.quotepath=off", "-c", "core.fsmonitor=false",
		"-c", "log.showSignature=false", "-c", "color.ui=false", "-c", "safe.bareRepository=explicit"}, args...)...)
	c.Dir, c.Env, c.WaitDelay = dir, environ(), time.Second
	var stderr bytes.Buffer
	c.Stderr = &stderr
	out, err := c.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// holds reports whether dir is root or lies inside it.
func holds(root, dir string) bool {
	a, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}
	if dir, err = filepath.Abs(dir); err != nil {
		return false
	}
	b, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(a, b)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// top returns the top folder of the repository that holds dir.
func top(dir string) (string, error) {
	out, err := git(dir, "rev-parse", "--show-toplevel")
	switch {
	case err == nil:
		root := filepath.FromSlash(strings.TrimRight(string(out), "\r\n"))
		if !holds(root, dir) { // core.worktree in the settings of the repository
			return "", fmt.Errorf("the git settings of %s point to another folder, %s", dir, root)
		}
		return root, nil
	case errors.Is(err, exec.ErrNotFound):
		return "", errors.New("git was not found in PATH")
	case strings.Contains(err.Error(), "safe.directory"):
		_, command, _ := strings.Cut(err.Error(), "call:")
		return "", fmt.Errorf("git refuses this repository because another user owns it; run: %s", strings.TrimSpace(command))
	}
	if _, serr := os.Stat(dir); serr != nil {
		return "", serr
	}
	for _, s := range [...]string{"not a git repository", "must be run in a work tree", "cannot use bare repository"} {
		if strings.Contains(strings.ToLower(err.Error()), s) {
			return "", errNotRepo
		}
	}
	return "", fmt.Errorf("git does not work in %s, and without it ignored files cannot be told apart: %w", dir, err)
}

// Head returns the current commits of the given repositories, see List.
func (t *Tree) Head(repos []string) string {
	out := make([]string, len(repos))
	var wg sync.WaitGroup
	for i, r := range repos {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b, _ := git(filepath.Join(t.Root, filepath.FromSlash(r)), "rev-parse", "-q", "--verify", "HEAD") // fails before the first commit
			out[i] = r + "=" + strings.TrimSpace(string(b))
		}()
	}
	wg.Wait()
	return strings.Join(out, " ")
}

// Commit is one change: its title and the files it touched.
type Commit struct {
	Title string
	Files []string
}

// History returns the paths that were changed together, newest commit first.
// Commits with a single file or with more than maxFiles say nothing and are left out.
func (t *Tree) History(repos []string, commits, maxFiles int) []Commit {
	var all []Commit
	for _, r := range repos {
		out, err := git(filepath.Join(t.Root, filepath.FromSlash(r)), "log", "-z", "--no-merges", "--no-renames", "--name-only", "--format=%x01%s", "-n", fmt.Sprint(commits))
		if err != nil {
			continue // a repository without commits
		}
		for _, c := range strings.Split(string(out), "\x01") {
			title, names, _ := strings.Cut(c, "\x00")
			var files []string
			for _, f := range strings.Split(names, "\x00") {
				if f = strings.TrimLeft(f, "\n"); f != "" {
					files = append(files, path.Join(r, f))
				}
			}
			if len(files) >= 2 && len(files) <= maxFiles {
				all = append(all, Commit{title, files})
			}
		}
	}
	return all
}

// projectFile matches the files that define import names. They are read, never quoted.
var projectFile = regexp.MustCompile(`(?:^|/)(?:go\.mod|Cargo\.toml|package\.json|(?:tsconfig|jsconfig)(?:\.app|\.base)?\.json)$`)

// Listing is the state of a tree at one moment.
type Listing struct {
	Files   []File
	Project []File   // files that define import names
	Repos   []string // git repositories inside the tree, "" for the root itself
	Loose   []string // other files that may be named, without bundles and other people's code
	Large   []string // files that would be indexed if they were smaller
	Closed  []string // repositories inside of a repository, and those that git cannot read
	Partial bool     // the folder has more entries than are looked at
}

var modulePath = regexp.MustCompile(`(?m)^\s*path\s*=\s*(.*\S)`)
var hidden = regexp.MustCompile(`(?:^|/)\.`)

// IsRepo reports whether the root itself is a git repository.
func (t *Tree) IsRepo() bool { return t.git }

// List returns the files worth indexing: in a repository the tracked files and
// the new ones that git does not ignore, in other folders everything outside of
// hidden and generated folders. Symbolic links are skipped.
func (t *Tree) List() (l Listing, err error) {
	for range 3 {
		if err = t.reopen(); err == nil {
			l, err = t.list()
		}
		if t.current() { // otherwise these are the dates of one folder and the open root is another
			return l, err
		}
	}
	return Listing{}, cmp.Or(err, fmt.Errorf("%s is being replaced; try again", t.Root))
}

func (t *Tree) list() (Listing, error) {
	var l Listing
	var paths []string
	if _, err := os.Lstat(filepath.Join(t.Root, ".git")); err == nil && !t.git { // "git init" after the start
		root, err := top(t.Root)
		t.git = err == nil && holds(t.Root, root)
	}
	if t.git {
		l.Repos = []string{""}
	} else {
		paths = t.walk(&l)
	}
	lists := make([][]string, len(l.Repos))
	inner := make([][]string, len(l.Repos))
	errs := make([]error, len(l.Repos))
	var wg sync.WaitGroup
	for i, r := range l.Repos {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out, err := git(filepath.Join(t.Root, filepath.FromSlash(r)), "ls-files", "-z", "--cached", "--others", "--exclude-standard")
			errs[i] = err
			for _, p := range strings.Split(string(out), "\x00") {
				if strings.HasSuffix(p, "/") { // a repository, as git names no other folder
					inner[i] = append(inner[i], path.Join(r, p))
				} else if p != "" {
					lists[i] = append(lists[i], path.Join(r, p))
				}
			}
			modules, _ := t.Read(path.Join(r, ".gitmodules"))
			for _, m := range modulePath.FindAllStringSubmatch(modules, -1) {
				p := path.Join(r, m[1])
				if _, err := os.Lstat(filepath.Join(t.Root, filepath.FromSlash(p), ".git")); err == nil {
					inner[i] = append(inner[i], p)
				}
			}
		}()
	}
	wg.Wait()
	if t.git && errs[0] != nil {
		return l, errs[0]
	}
	for i, x := range lists {
		paths = append(paths, x...)
		if errs[i] != nil {
			l.Closed = append(l.Closed, l.Repos[i])
		}
		for _, p := range inner[i] {
			if visible(p) && !hidden.MatchString(p) && !skipDir.MatchString(p+"/") && !slices.Contains(l.Closed, p) {
				l.Closed = append(l.Closed, p)
			}
		}
	}
	kinds := make(map[string]kind, len(paths))
	keep := paths[:0]
	for _, p := range paths {
		if kinds[p] != 0 {
			continue // git lists a file with a conflict more than once
		}
		k := t.kind[p]
		if k == 0 {
			k = kindOf(p)
		}
		if kinds[p] = k; k&(wanted|defines) != 0 {
			keep = append(keep, p)
		} else if k&loose != 0 {
			l.Loose = append(l.Loose, p)
		}
	}
	t.kind = kinds
	found := make([]File, len(keep))
	n := min(runtime.NumCPU(), 8)
	for w := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := w; i < len(keep); i += n {
				st, err := os.Lstat(filepath.Join(t.Root, filepath.FromSlash(keep[i])))
				if err == nil && st.Mode().IsRegular() {
					found[i] = File{keep[i], st.Size(), st.ModTime().UnixNano()}
				}
			}
		}()
	}
	wg.Wait()
	for _, f := range found {
		switch {
		case f.Path == "":
		case f.Size > MaxSize:
			if kinds[f.Path]&wanted == 0 {
				continue
			} else if extract.Lang(f.Path) == "conf" { // settings of that size are data
				l.Loose = append(l.Loose, f.Path)
			} else {
				l.Large = append(l.Large, f.Path)
			}
		default:
			if kinds[f.Path]&defines != 0 {
				l.Project = append(l.Project, f)
			}
			if kinds[f.Path]&wanted != 0 {
				l.Files = append(l.Files, f)
			}
		}
	}
	return l, nil
}

// walk lists a folder that is no repository and collects the repositories in it.
func (t *Tree) walk(l *Listing) []string {
	var out []string
	left := maxEntries
	queue := []string{""} // breadth first, so that the limit cuts the deepest files
	for len(queue) > 0 {
		dir := queue[0]
		queue = queue[1:]
		entries, err := os.ReadDir(filepath.Join(t.Root, filepath.FromSlash(dir)))
		if err != nil {
			continue
		}
		if len(entries) > left { // a folder full of data does not hide the code next to it
			l.Partial = true
			if left -= maxEntries / 10; left < 0 {
				break
			}
			continue
		}
		left -= len(entries)
		repo := false
		for _, e := range entries {
			repo = repo || dir != "" && e.Name() == ".git"
		}
		if repo {
			l.Repos = append(l.Repos, dir)
			continue
		}
		for _, e := range entries {
			p := path.Join(dir, e.Name())
			switch {
			case e.Name()[0] == '.':
			case e.IsDir():
				if !skipDir.MatchString(p + "/") {
					queue = append(queue, p)
				}
			case e.Type().IsRegular():
				out = append(out, p)
			}
		}
	}
	sort.Strings(out)
	return out
}

func project(p string) bool { return projectFile.MatchString(p) && !skipDir.MatchString(p) }

var tplDir = regexp.MustCompile(`(?:^|/)(?:templates?|views|layouts|partials|_includes|_layouts)/`)
var skipDir = regexp.MustCompile(`(?:^|/)(?:vendor|node_modules|bower_components|dist|\.next|\.nuxt|\.svelte-kit|coverage|__pycache__|\.venv|venv|target|third_party)/|^public/(?:build|assets|plugins|css|js|fonts|vendor)/|(?:^|/)wp-(?:admin|includes)/`)
var bundle = regexp.MustCompile(`(?i)\.min\.|\.bundle\.|^_ide_helper|^CHANGELOG(?:$|.*\.(?:mdx?|rst|txt)$)`)
var skipName = regexp.MustCompile(`(?i)\.min\.|\.bundle\.|\.generated\.|\.pb\.(?:go|gw\.go|cc|h)$|_pb2(?:_grpc)?\.pyi?$|\.(?:g|freezed|gr|mocks)\.dart$|^zz_generated\.|^_ide_helper|^CHANGELOG(?:$|.*\.(?:mdx?|rst|txt)$)`)

// skipConf matches settings that no person wrote, or that are data of a test.
var skipConf = regexp.MustCompile(`(?i)(?:^|/)(?:fixtures?|testdata|__snapshots__|snapshots|__mocks__|mocks|cassettes|golden|sboms?|\.idea|ISSUE_TEMPLATE|[^/]+\.(?:xcodeproj|xcworkspace|xcassets|docset)|res/(?:drawable|mipmap|anim|font)[^/]*)/|(?:^|[^/]*[.\-_])lock\.(?:json|ya?ml|toml)$|(?:^|/)(?:npm-shrinkwrap\.json|\d+_snapshot\.json|key-[0-9a-f\-]{36}\.xml|google-services\.json|[^/]*\.Shipped\.txt|generated[^/]*)$|(?:^|[/._\-])baseline[^/]*\.(?:neon|xml|ya?ml)$|\.tfvars$`)

// secretName matches files that hold credentials by convention. They are never opened.
var secretName = regexp.MustCompile(`(?i)^\.env|\.env(?:\.|$)|^wp-config|^\.?(?:npmrc|netrc|htpasswd|pgpass|pypirc)$|^auth\.json$|\.(?:pem|key|p12|pfx|jks|keystore|kdbx|ppk|sql|sqlite|sqlite3|db|dump|bak)$|^id_(?:rsa|dsa|ecdsa|ed25519)|^(?:credentials?|secrets?|service[-_]?account[\w\-]*)\.(?:json|ya?ml|toml|ini|txt|md|php|py|js|ts)$`)

// schema matches SQL that describes tables. Other SQL files are often dumps.
var schema = regexp.MustCompile(`(?i)(?:^|/)(?:migrations?|schemas?|ddl)/(?:.*/)?[^/]+\.sql$|(?:^|[/_.\-])(?:schema|structure|tables|ddl)\.sql$`)

// Secret reports whether the file name suggests credentials.
func Secret(p string) bool {
	for _, part := range strings.Split(p, "/") {
		if part == ".ssh" || part == ".aws" || part == ".gnupg" {
			return true
		}
	}
	return secretName.MatchString(path.Base(p)) && !extract.EnvSample(p) && !schema.MatchString(p)
}

// Wanted reports whether a path is code or documentation worth reading.
func Wanted(p string) bool {
	if !visible(p) {
		return false
	}
	switch strings.ToLower(path.Ext(p)) {
	case ".html": // elsewhere these are exports and reports
		if !strings.HasSuffix(p, ".component.html") && !tplDir.MatchString(p) {
			return false
		}
	}
	if l := extract.Lang(p); (l == "conf" || l == "script") && (skipConf.MatchString(p) || extract.IsTest(p)) {
		return false
	}
	return extract.Lang(p) != "" && !skipDir.MatchString(p) && !skipName.MatchString(path.Base(p)) && !Secret(p)
}

// visible reports whether a name has no control or invisible characters. A line
// break in a file name could otherwise add its own lines to an answer.
func visible(p string) bool { return text.Visible(p) == p && !strings.ContainsAny(p, "\n\t") }

// Read returns the text of a file, or "" when it is no text. A link is not read,
// and no path can lead out of the root.
func (t *Tree) Read(p string) (string, error) {
	r := t.Reader()
	defer r.Close()
	return r.Read(p)
}

// Reader reads many files. It keeps the folder of the last file open, as
// opening every folder on the way to a file takes longer than reading it.
type Reader struct {
	t   *Tree
	in  string
	dir *os.Root
	buf bytes.Buffer
}

func (t *Tree) Reader() *Reader { return &Reader{t: t} }

func (r *Reader) Close() {
	if r.dir != nil && r.in != "" {
		r.dir.Close()
	}
	r.dir = nil
}

func (r *Reader) Read(p string) (string, error) {
	name, err := r.enter(p)
	if err != nil {
		return "", err
	}
	st, err := r.dir.Lstat(name)
	if err != nil {
		return "", err
	}
	if !st.Mode().IsRegular() || st.Size() > MaxSize { // also a pipe, which would block
		return "", nil
	}
	f, err := r.dir.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	r.buf.Reset()
	r.buf.Grow(int(st.Size()) + bytes.MinRead) // enough for the whole file and the read that finds its end
	if _, err := r.buf.ReadFrom(io.LimitReader(f, MaxSize+1)); err != nil {
		return "", err
	}
	b := fromUTF16(r.buf.Bytes())
	if len(b) > MaxSize || bytes.IndexByte(b[:min(len(b), 8000)], 0) >= 0 {
		return "", nil
	}
	b = bytes.TrimPrefix(b, []byte("\ufeff")) // a mark of Windows editors that would hide the first line
	return strings.ReplaceAll(string(b), "\r\n", "\n"), nil
}

// fromUTF16 decodes a file that starts with the mark of UTF-16, as some Windows programs write it.
func fromUTF16(b []byte) []byte {
	var order binary.ByteOrder = binary.LittleEndian
	switch {
	case bytes.HasPrefix(b, []byte("\xfe\xff")):
		order = binary.BigEndian
	case !bytes.HasPrefix(b, []byte("\xff\xfe")):
		return b
	}
	u := make([]uint16, len(b)/2-1)
	for i := range u {
		u[i] = order.Uint16(b[2*i+2:])
	}
	return []byte(string(utf16.Decode(u)))
}
