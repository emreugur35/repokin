package scan

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"
)

// WordChar reports whether a name goes on with this character. Quotation marks
// and dashes from a text editor are none.
func WordChar(c rune) bool { return c == '_' || unicode.IsLetter(c) || unicode.IsDigit(c) }

// searchTime is how long an answer may wait for a search. Only tests change it.
var searchTime = 400 * time.Millisecond

// Search returns those of the given files that hold a word on its own, and false when some could not be searched
// in time. It is for files that are not indexed: data, generated code and code that is too large. "git grep" takes
// ten times as long, because it lists the work tree again and reads the indexed files too. With --untracked, it also
// misses tracked files that .gitignore names.
func (t *Tree) Search(paths []string, word string, fold bool) ([]string, bool) {
	w := []byte(word)
	if fold {
		lower(w)
	}
	if word == "" {
		return nil, true
	}
	const batch = 16 // neighbours share a folder
	hit, end := make([]bool, len(paths)), time.Now().Add(searchTime)
	var at atomic.Int64
	var failed atomic.Bool
	var wg sync.WaitGroup
	for range min(runtime.NumCPU(), 8, len(paths)/batch+1) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := t.Reader()
			defer r.Close()
			buf := make([]byte, max(64<<10, 4*len(w)))
			for from := 0; from < len(paths); {
				from = int(at.Add(batch)) - batch
				for i := from; i < min(from+batch, len(paths)); i++ {
					ok, err := r.names(paths[i], w, fold, buf, end)
					if hit[i] = ok; err != nil && !errors.Is(err, fs.ErrNotExist) {
						failed.Store(true)
					}
				}
			}
		}()
	}
	wg.Wait()
	var files []string
	for i, p := range paths {
		if hit[i] {
			files = append(files, p)
		}
	}
	return files, !failed.Load()
}

var errLate = errors.New("no time left")

// names reports whether a text file holds the word on its own. It reads piece by piece, because such a file can be huge.
func (r *Reader) names(p string, word []byte, fold bool, buf []byte, end time.Time) (bool, error) {
	name, err := r.enter(p)
	if err != nil {
		return false, err
	}
	if st, err := r.dir.Lstat(name); err != nil || !st.Mode().IsRegular() {
		return false, err
	}
	f, err := r.dir.Open(name)
	if err != nil {
		return false, err
	}
	defer f.Close()
	keep := len(word) + 2*utf8.UTFMax // the end of a piece, which is seen again with the next one
	for have := 0; ; have = copy(buf, buf[len(buf)-keep:]) {
		if time.Now().After(end) {
			return false, errLate
		}
		n, err := io.ReadFull(f, buf[have:])
		if have == 0 && bytes.IndexByte(buf[:min(n, 8000)], 0) >= 0 { // git calls this a binary file, too
			return false, nil
		}
		b := buf[:have+n]
		if fold {
			lower(b[have:])
		}
		for k, at := 0, 0; ; at = k + len(word) {
			if k = bytes.Index(b[at:], word); k < 0 {
				break
			}
			k += at
			before, _ := utf8.DecodeLastRune(b[:k])
			after, _ := utf8.DecodeRune(b[k+len(word):])
			seen := have > 0 && k < utf8.UTFMax                     // with the piece before
			later := err == nil && k+len(word)+utf8.UTFMax > len(b) // with the next piece
			if !seen && !later && !WordChar(before) && !WordChar(after) {
				return true, nil
			}
		}
		if err != nil {
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				err = nil
			}
			return false, err
		}
	}
}

// lower changes the letters A to Z in place.
func lower(b []byte) {
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
}

// enter opens the folder of a file, unless it is open already, and returns the name of the file in it.
func (r *Reader) enter(p string) (string, error) {
	in, name := filepath.Split(filepath.FromSlash(p))
	if r.dir == nil || r.in != in {
		r.Close()
		if r.dir, r.in = r.t.dir.Load(), in; in != "" {
			var err error
			if r.dir, err = r.dir.OpenRoot(filepath.Clean(in)); err != nil {
				r.dir = nil
				return "", err
			}
		}
	}
	return name, nil
}
