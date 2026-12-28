package claude

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// A session's files, for one that moves to another computer: its transcript, and a folder of the
// same name with its agents' and with long results.

var notAlnum = regexp.MustCompile(`[^A-Za-z0-9]`)

const longestFolder = 200 // Claude Code names the folders of longer paths in a way of its own

// SessionFolder is where Claude Code keeps the transcripts of the sessions in a folder.
func SessionFolder(cwd string) (string, error) {
	if real, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = real
	}
	name := notAlnum.ReplaceAllString(cwd, "-")
	if len(name) > longestFolder {
		return "", errors.New("The folder's path is too long")
	}
	return filepath.Join(ProjectsDir, name), nil
}

// SessionFiles are the paths of a session's files, from the folder that its transcript is in.
func SessionFiles(id string) (dir string, names []string, err error) {
	path := FindTranscript(id)
	if path == "" {
		return "", nil, errors.New("The session has no conversation yet")
	}
	dir = filepath.Dir(path)
	names = []string{id + ".jsonl"}
	err = filepath.WalkDir(filepath.Join(dir, id), func(p string, e fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if e.Type().IsRegular() {
			name, err := filepath.Rel(dir, p)
			if err != nil {
				return err
			}
			names = append(names, filepath.ToSlash(name))
		}
		return nil
	})
	return dir, names, err
}

// IsSessionFile is whether SessionFiles could have given this name: it comes from elsewhere.
func IsSessionFile(id, name string) bool {
	local := filepath.FromSlash(name)
	return filepath.IsLocal(local) && filepath.ToSlash(filepath.Clean(local)) == name && (name == id+".jsonl" || strings.HasPrefix(name, id+"/"))
}

// Folders are what a transcript's folders become where it goes to.
type Folders struct{ from, to [][]byte }

// NewFolders has each of these, and what is in it, become to.
func NewFolders(to string, from ...string) (f Folders) {
	slices.SortFunc(from, func(a, b string) int { return len(b) - len(a) }) // the inner ones first
	for _, old := range from {
		if old == "" || old == to {
			continue
		}
		was, is := cwdKey(old), cwdKey(to)
		f.from = append(f.from, append(slices.Clone(was), '"'))
		f.to = append(f.to, append(slices.Clone(is), '"'))
		if old != "/" {
			f.from = append(f.from, append(was, '/'))
			f.to = append(f.to, append(is, '/'))
		}
	}
	return f
}

// cwdKey is how a record has the folder, without the end: in a text, the quotes would have a \.
func cwdKey(path string) []byte {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.Encode(path)
	return append([]byte(`"cwd":`), bytes.TrimSuffix(bytes.TrimSpace(b.Bytes()), []byte(`"`))...)
}

// Copy copies a transcript.
func (f Folders) Copy(w io.Writer, r io.Reader) error {
	in, out := bufio.NewReaderSize(r, 1<<20), bufio.NewWriterSize(w, 1<<20)
	for {
		line, err := in.ReadBytes('\n')
		for i, from := range f.from {
			if bytes.Contains(line, from) {
				line = bytes.ReplaceAll(line, from, f.to[i])
				break // all of a record's are the same
			}
		}
		if _, err := out.Write(line); err != nil {
			return err
		}
		if err == io.EOF {
			return out.Flush()
		}
		if err != nil {
			return err
		}
	}
}

// MoveFile also moves to another file system.
func MoveFile(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	if os.Rename(from, to) == nil {
		return nil
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, st.Mode().Perm())
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err = errors.Join(err, out.Close()); err != nil {
		os.Remove(to)
		return err
	}
	os.Chtimes(to, st.ModTime(), st.ModTime())
	return os.Remove(from)
}
