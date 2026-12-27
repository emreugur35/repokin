// Package scan lists the files of a git repository that are safe and useful to index.
package scan

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// MaxSize is the largest file that is read. Larger files are data or bundles.
const MaxSize = 400_000

// ErrNotRepo means the folder is not inside a git work tree.
var ErrNotRepo = errors.New("not a git repository")

// File is one indexable file. Path is relative to the repository root, with slashes.
type File struct {
	Path  string
	Size  int64
	Mtime int64
}

// Git runs a read-only git command in dir. It never takes the optional locks,
// so it cannot collide with the user's own git commands.
func Git(dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, "git", append([]string{"--no-optional-locks", "-c", "core.quotepath=off", "-c", "core.fsmonitor=false"}, args...)...)
	c.Dir = dir
	var stderr bytes.Buffer
	c.Stderr = &stderr
	out, err := c.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// Root returns the top folder of the repository that holds dir.
func Root(dir string) (string, error) {
	out, err := Git(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", err
		}
		return "", ErrNotRepo
	}
	return filepath.FromSlash(strings.TrimSpace(string(out))), nil
}

// Head returns the current commit, or "" in a repository without commits.
func Head(root string) string {
	out, err := Git(root, "rev-parse", "-q", "--verify", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// List returns tracked files plus new files that git does not ignore.
// Symbolic links are skipped, so no path can lead outside the repository.
func List(root string) ([]File, error) {
	out, err := Git(root, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	var files []File
	seen := map[string]bool{}
	for _, p := range strings.Split(string(out), "\x00") {
		if p == "" || seen[p] || !Wanted(p) {
			continue
		}
		seen[p] = true
		st, err := os.Lstat(filepath.Join(root, filepath.FromSlash(p)))
		if err != nil || !st.Mode().IsRegular() || st.Size() > MaxSize {
			continue
		}
		files = append(files, File{p, st.Size(), st.ModTime().UnixNano()})
	}
	return files, nil
}

var codeExt = map[string]bool{
	".php": true, ".ts": true, ".tsx": true, ".js": true, ".jsx": true, ".mjs": true, ".cjs": true, ".mts": true, ".cts": true,
	".vue": true, ".svelte": true, ".css": true, ".scss": true, ".go": true, ".py": true, ".rb": true, ".rs": true, ".java": true,
	".kt": true, ".cs": true, ".c": true, ".h": true, ".cc": true, ".cpp": true, ".hpp": true, ".swift": true, ".dart": true,
	".ex": true, ".exs": true, ".scala": true, ".sh": true, ".lua": true, ".md": true, ".graphql": true, ".proto": true, ".twig": true,
}

var skipDir = regexp.MustCompile(`(?:^|/)(?:vendor|node_modules|bower_components|dist|\.next|\.nuxt|\.svelte-kit|coverage|__pycache__|\.venv|venv|target|third_party)/|^public/(?:build|assets|plugins|css|js|fonts|vendor)/|(?:^|/)wp-(?:admin|includes)/`)
var skipName = regexp.MustCompile(`(?i)\.min\.|\.bundle\.|\.generated\.|\.pb\.go$|^_ide_helper|^CHANGELOG`)

// secretName matches files that hold credentials by convention. They are never opened.
var secretName = regexp.MustCompile(`(?i)^\.env|\.env(?:\.|$)|^wp-config|^\.?(?:npmrc|netrc|htpasswd|pgpass|pypirc)$|^auth\.json$|\.(?:pem|key|p12|pfx|jks|keystore|kdbx|ppk|sql|sqlite|sqlite3|db|dump|bak)$|^id_(?:rsa|dsa|ecdsa|ed25519)|^(?:credentials?|secrets?|service[-_]?account[\w\-]*)\.(?:json|ya?ml|toml|ini|txt|md|php|py|js|ts)$`)

// Secret reports whether the file name suggests credentials.
func Secret(p string) bool {
	for _, part := range strings.Split(p, "/") {
		if part == ".ssh" || part == ".aws" || part == ".gnupg" {
			return true
		}
	}
	return secretName.MatchString(path.Base(p))
}

// Wanted reports whether a path is code or documentation worth reading.
func Wanted(p string) bool {
	return codeExt[strings.ToLower(path.Ext(p))] && !skipDir.MatchString(p) && !skipName.MatchString(path.Base(p)) && !Secret(p)
}

// Read returns the content of a listed file. Binary content gives "".
func Read(root, p string) (string, error) {
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(p)))
	if err != nil {
		return "", err
	}
	if len(b) > MaxSize || bytes.IndexByte(b[:min(len(b), 8000)], 0) >= 0 {
		return "", nil
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n"), nil
}
