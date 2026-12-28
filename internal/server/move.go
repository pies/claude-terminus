package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/running"
)

// Moving a session to another computer. The server that a client asks ("move") connects to both,
// reads the session's files from one and gives them to the other. That one puts them in their place
// only when all are there and whole; then the first closes the session and puts its own aside. So
// whatever fails, the session is somewhere: at worst in both.

// Move is the call "move".
type Move struct {
	Session string   `json:"session"`
	From    []string `json:"from,omitempty"` // the ways there (Known.Way), from the server that is asked; empty: itself
	To      []string `json:"to,omitempty"`
	Cwd     string   `json:"cwd"` // its folder there
}

// Moving is a session that moves, for the two servers.
type Moving struct {
	Session string       `json:"session"`
	Cwds    []string     `json:"cwds,omitempty"` // the folder it is in, and the one it began in
	Cwd     string       `json:"cwd,omitempty"`  // its folder there
	Files   []MovingFile `json:"files,omitempty"`
}

type MovingFile struct {
	Name string    `json:"name"`
	Size int64     `json:"size"`
	Time time.Time `json:"time"`
	Sum  string    `json:"sum"`
}

// Part is some of a file.
type Part struct {
	Session string `json:"session"`
	Name    string `json:"name"`
	At      int64  `json:"at"`
	Data    []byte `json:"data,omitempty"` // compressed
}

// Folder is what a client shows of a folder before a session moves from or to it.
type Folder struct {
	Path     string `json:"path"`
	There    bool   `json:"there"`
	Like     string `json:"like,omitempty"`     // not there: one with its name that sessions were in
	Repo     string `json:"repo,omitempty"`     // git: where it came from
	Branch   string `json:"branch,omitempty"`   //
	Changed  int    `json:"changed,omitempty"`  // files that are not committed
	Unpushed int    `json:"unpushed,omitempty"` // commits
}

const partSize = 4 << 20

func movingDir(id string) string {
	return filepath.Join(claude.StateHome(), "claude-terminus", "moving", id)
}

// movedDir has what a session left behind here. It is not deleted.
func movedDir(id string) string {
	return filepath.Join(claude.StateHome(), "claude-terminus", "moved", id)
}

// moveCall is run apart: these take a while.
func (s *Server) moveCall(c *Call, r *Reply) (err error) {
	id := c.Text
	switch {
	case c.Moving != nil:
		id = c.Moving.Session
	case c.Part != nil:
		id = c.Part.Session
	case c.Move != nil:
		id = c.Move.Session
	}
	if c.Do == "folder" {
		r.Folder, err = lookAt(c.Text)
		return err
	}
	if !sessionID.MatchString(id) {
		return errors.New("Not a session's ID")
	}
	switch c.Do {
	case "move":
		if c.Move == nil {
			return errors.New("Where to?")
		}
		return s.move(*c.Move)
	case "move-files":
		r.Moving, err = s.moveFiles(id)
	case "move-read":
		if c.Part == nil {
			return errors.New("No file was named")
		}
		r.Part, err = movePart(*c.Part)
	case "move-begin":
		return s.moveBegin(c.Moving)
	case "move-write":
		return moveWrite(c.Part)
	case "move-in":
		return s.moveIn(c.Moving)
	case "move-out":
		return s.moveOut(c.Moving)
	case "move-undo":
		return s.moveUndo(id)
	}
	return err
}

// --- the server that is asked ---------------------------------------------------------------

func (s *Server) move(m Move) error {
	if slices.Equal(m.From, m.To) {
		return errors.New("It is there already")
	}
	if _, busy := s.moves.LoadOrStore(m.Session, true); busy {
		return errors.New("The session is being moved already")
	}
	defer s.moves.Delete(m.Session)
	from, err := s.reach(m.From)
	if err != nil {
		return err
	}
	defer from.Close()
	to, err := s.reach(m.To)
	if err != nil {
		return err
	}
	defer to.Close()
	if !from.Moves || !to.Moves {
		return errors.New("Sessions can't be moved yet: update Claude Terminus on both computers")
	}
	r, err := from.Call(Call{Do: "move-files", Text: m.Session})
	if err != nil {
		return err
	}
	it := r.Moving
	if it == nil || len(it.Files) == 0 {
		return errors.New("The session has no conversation yet")
	}
	it.Cwd = m.Cwd
	if _, err = to.Call(Call{Do: "move-begin", Moving: it}); err != nil {
		return err
	}
	for _, f := range it.Files {
		for at := int64(0); at < f.Size; at += partSize {
			r, err := from.Call(Call{Do: "move-read", Part: &Part{Session: m.Session, Name: f.Name, At: at}})
			if err == nil {
				_, err = to.Call(Call{Do: "move-write", Part: r.Part})
			}
			if err != nil {
				return err
			}
		}
	}
	if _, err = to.Call(Call{Do: "move-in", Moving: it}); err != nil {
		return err
	}
	if _, err = from.Call(Call{Do: "move-out", Moving: it}); err != nil {
		if errors.Is(err, ErrLost) {
			return errors.New("The connection was lost at the end: the session is on both computers now. Close one of them")
		}
		if _, undo := to.Call(Call{Do: "move-undo", Text: m.Session}); undo != nil {
			return fmt.Errorf("%w. The session is on both computers now", err)
		}
		return err
	}
	slog.Info("a session was moved to another computer", "session", m.Session)
	return nil
}

// reach connects to a server as an app would: to itself, or to another computer's.
func (s *Server) reach(way []string) (*Client, error) {
	news, lost := func(*Update, *Overview) {}, func() {}
	if len(way) == 0 {
		a, b := net.Pipe()
		go s.serve(b)
		return Connect(a, news, lost)
	}
	r := s.others.find(way[0])
	if r == nil {
		return nil, errors.New("The server is not paired with this computer any more")
	}
	c, err := r.dial()
	if err != nil {
		return nil, err
	}
	return kept(c, Call{Auth: r.auth(), To: way[1:]}, 4*answerTime, news, lost)
}

// --- where it is ---------------------------------------------------------------------------

func (s *Server) byID(id string) *Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, h := range s.sessions {
		if h.now.Load() == id {
			return h
		}
	}
	return nil
}

var errWorks = errors.New("Claude is still working in this session: wait until it is done, or stop it")

func (s *Server) moveFiles(id string) (*Moving, error) {
	m := &Moving{Session: id}
	if h := s.byID(id); h != nil {
		h.mu.Lock()
		busy, cwd := h.inUse() || h.starting, h.s.Cwd
		h.mu.Unlock()
		if busy {
			return nil, errWorks
		}
		m.Cwds = append(m.Cwds, cwd)
	} else if err := s.elsewhere(id); err != nil {
		return nil, err
	}
	dir, names, err := claude.SessionFiles(id)
	if err != nil {
		return nil, err
	}
	if info, err := claude.ReadInfo(filepath.Join(dir, names[0])); err == nil && !slices.Contains(m.Cwds, info.Cwd) {
		m.Cwds = append(m.Cwds, info.Cwd)
	}
	for _, name := range names {
		f, err := fileNow(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		f.Name = name
		m.Files = append(m.Files, f)
	}
	return m, nil
}

// elsewhere: a session that is not in this server can run in another app.
func (s *Server) elsewhere(id string) error {
	for _, r := range s.runs.read() {
		if r.ID == id && r.App != running.Server {
			return fmt.Errorf("The session runs in another app (%s): close it there first", r.App)
		}
	}
	return nil
}

// fileNow reads it all, for its sum.
func fileNow(path string) (m MovingFile, err error) {
	f, err := os.Open(path)
	if err != nil {
		return m, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return m, err
	}
	sum := sha256.New()
	n, err := io.Copy(sum, io.LimitReader(f, st.Size()))
	return MovingFile{Size: n, Time: st.ModTime(), Sum: hex.EncodeToString(sum.Sum(nil))}, err
}

func movePart(p Part) (*Part, error) {
	if !claude.IsSessionFile(p.Session, p.Name) || p.At < 0 {
		return nil, errors.New("Not one of the session's files")
	}
	path := claude.FindTranscript(p.Session)
	if path == "" {
		return nil, errors.New("The session is gone")
	}
	f, err := os.Open(filepath.Join(filepath.Dir(path), filepath.FromSlash(p.Name)))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var b bytes.Buffer
	z, _ := gzip.NewWriterLevel(&b, gzip.BestSpeed)
	if _, err = io.Copy(z, io.NewSectionReader(f, p.At, partSize)); err == nil {
		err = z.Close()
	}
	p.Data = b.Bytes()
	return &p, err
}

// moveOut closes the session here, which is elsewhere now, and puts its files aside.
func (s *Server) moveOut(m *Moving) error {
	if m == nil || len(m.Files) == 0 {
		return errors.New("Which files?")
	}
	h := s.byID(m.Session)
	if h == nil {
		if err := s.elsewhere(m.Session); err != nil {
			return err
		}
	}
	dir, names, err := claude.SessionFiles(m.Session)
	if err != nil {
		return err
	}
	changed := len(names) != len(m.Files)
	for _, f := range m.Files {
		if !claude.IsSessionFile(m.Session, f.Name) {
			return errors.New("Not one of the session's files")
		}
		st, err := os.Stat(filepath.Join(dir, filepath.FromSlash(f.Name)))
		changed = changed || err != nil || st.Size() != f.Size || !st.ModTime().Equal(f.Time)
	}
	if changed {
		return errors.New("The session went on meanwhile, and was not moved: try again")
	}
	if h != nil {
		wait, ok := h.closeIdle()
		if !ok {
			return errWorks
		}
		s.forgetSession(h)
		wait() // it writes a little at its end
	}
	aside := movedDir(m.Session)
	if err := os.RemoveAll(aside); err != nil { // from when it was moved from here before
		return err
	}
	for _, f := range m.Files { // the transcript first: without it, it is not in the lists
		if err := claude.MoveFile(filepath.Join(dir, filepath.FromSlash(f.Name)), filepath.Join(aside, filepath.FromSlash(f.Name))); err != nil {
			slog.Error("a file of a session that was moved stays", "error", err)
			if f.Name == m.Session+".jsonl" {
				return err
			}
		}
	}
	return nil
}

// --- where it goes ------------------------------------------------------------------------

func (s *Server) moveBegin(m *Moving) error {
	if err := s.moveCheck(m); err != nil {
		return err
	}
	staged := movingDir(m.Session)
	if err := os.RemoveAll(staged); err != nil {
		return err
	}
	return os.MkdirAll(staged, 0o700)
}

func (s *Server) moveCheck(m *Moving) error {
	switch {
	case m == nil:
		return errors.New("Which session?")
	case !filepath.IsAbs(m.Cwd) || !claude.IsDir(m.Cwd):
		return fmt.Errorf("There is no folder %s there", m.Cwd)
	case s.byID(m.Session) != nil || claude.FindTranscript(m.Session) != "":
		return errors.New("The session is there already")
	}
	if len(m.Files) == 0 || m.Files[0].Name != m.Session+".jsonl" {
		return errors.New("The session has no conversation")
	}
	for _, f := range m.Files {
		if !claude.IsSessionFile(m.Session, f.Name) {
			return errors.New("Not one of the session's files")
		}
	}
	_, err := claude.SessionFolder(m.Cwd)
	return err
}

func moveWrite(p *Part) error {
	if p == nil || !claude.IsSessionFile(p.Session, p.Name) || p.At < 0 {
		return errors.New("Not one of the session's files")
	}
	staged := movingDir(p.Session)
	if !claude.IsDir(staged) {
		return errors.New("The session is not being moved here")
	}
	z, err := gzip.NewReader(bytes.NewReader(p.Data))
	if err != nil {
		return err
	}
	path := filepath.Join(staged, filepath.FromSlash(p.Name))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(io.NewOffsetWriter(f, p.At), io.LimitReader(z, partSize))
	return errors.Join(err, f.Close())
}

// moveIn puts the files in their place, once they are all as they were.
func (s *Server) moveIn(m *Moving) (err error) {
	if err := s.moveCheck(m); err != nil {
		return err
	}
	staged := movingDir(m.Session)
	for _, f := range m.Files {
		path := filepath.Join(staged, filepath.FromSlash(f.Name))
		if f.Size == 0 { // nothing came of it
			if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, nil, 0o600)); err != nil {
				return err
			}
		}
		if now, err := fileNow(path); err != nil || now.Sum != f.Sum || now.Size != f.Size {
			return errors.New("The session did not arrive whole, and was not moved: try again")
		}
	}
	dir, _ := claude.SessionFolder(m.Cwd)
	folders := claude.NewFolders(m.Cwd, m.Cwds...)
	s.moved.Store(m.Session, true)
	defer func() {
		if err != nil {
			s.moveUndo(m.Session)
		}
	}()
	for _, f := range slices.Backward(m.Files) { // the transcript last: with it, the session is there
		from, to := filepath.Join(staged, filepath.FromSlash(f.Name)), filepath.Join(dir, filepath.FromSlash(f.Name))
		if strings.HasSuffix(f.Name, ".jsonl") {
			if err := newFolders(from, folders); err != nil {
				return err
			}
		}
		if err := claude.MoveFile(from, to); err != nil {
			return err
		}
		os.Chtimes(to, f.Time, f.Time)
	}
	return os.RemoveAll(staged)
}

// newFolders has a transcript say where the session is now.
func newFolders(path string, folders claude.Folders) error {
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(path+".new", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err := errors.Join(folders.Copy(out, in), out.Close()); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}

// moveUndo removes a session that came just now, when the other computer keeps it after all.
func (s *Server) moveUndo(id string) error {
	if _, came := s.moved.LoadAndDelete(id); !came || s.byID(id) != nil {
		return errors.New("The session is in use there")
	}
	dir, names, err := claude.SessionFiles(id)
	if err != nil {
		return nil // it isn't there
	}
	for _, name := range names {
		err = errors.Join(err, os.Remove(filepath.Join(dir, filepath.FromSlash(name))))
	}
	return err
}

// --- folders --------------------------------------------------------------------------------

func lookAt(path string) (*Folder, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("Not a whole path")
	}
	f := &Folder{Path: filepath.Clean(path)}
	if f.There = claude.IsDir(f.Path); !f.There {
		for _, i := range claude.SessionIndex(earlierMax) {
			if filepath.Base(i.Cwd) == filepath.Base(f.Path) && claude.IsDir(i.Cwd) {
				f.Like = i.Cwd
				break
			}
		}
		return f, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	git := func(args ...string) string {
		c := exec.CommandContext(ctx, "git", append([]string{"-C", f.Path}, args...)...)
		c.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0")
		out, _ := c.Output()
		return strings.TrimRight(string(out), "\n")
	}
	if git("rev-parse", "--is-inside-work-tree") != "true" {
		return f, nil
	}
	f.Repo, f.Branch = repoName(git("remote", "get-url", "origin")), git("branch", "--show-current")
	if changed := git("status", "--porcelain"); changed != "" {
		f.Changed = strings.Count(changed, "\n") + 1
	}
	f.Unpushed, _ = strconv.Atoi(git("rev-list", "--count", "HEAD", "--not", "--remotes"))
	return f, nil
}

// repoName is a repository's address without a password, and the same for ssh and https.
func repoName(remote string) string {
	name := strings.TrimSuffix(strings.TrimSuffix(remote, "/"), ".git")
	if u, err := url.Parse(name); err == nil && u.Host != "" {
		return u.Hostname() + u.Path
	}
	if host, path, ok := strings.Cut(name, ":"); ok && !strings.Contains(host, "/") {
		return host[strings.LastIndex(host, "@")+1:] + "/" + strings.TrimPrefix(path, "/")
	}
	return name
}
