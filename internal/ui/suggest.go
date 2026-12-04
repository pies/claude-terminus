package ui

import (
	"slices"
	"strings"

	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/lineedit"
)

const suggested = 30 // at most this many

// pickList is a list to choose from with the keys while the focus stays in a text field.
type pickList struct {
	*gtk.ScrolledWindow
	list *gtk.ListBox
	n    int
}

func newPickList(height int) *pickList {
	p := &pickList{ScrolledWindow: gtk.NewScrolledWindow(), list: gtk.NewListBox()}
	p.list.AddCSSClass("conv-pick-list")
	p.SetChild(p.list)
	p.SetMaxContentHeight(height)
	p.SetPropagateNaturalHeight(true)
	p.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	return p
}

func (p *pickList) clear() {
	p.list.RemoveAll()
	p.n = 0
	p.VAdjustment().SetValue(0)
}

func (p *pickList) add(child gtk.Widgetter) {
	r := gtk.NewListBoxRow()
	r.SetFocusable(false)
	r.SetChild(child)
	p.list.Append(r)
	if p.n == 0 {
		p.list.SelectRow(r)
	}
	p.n++
}

// selected is the chosen row's number, -1 if the list is empty.
func (p *pickList) selected() int {
	if r := p.list.SelectedRow(); r != nil {
		return r.Index()
	}
	return -1
}

func (p *pickList) move(step int) {
	if p.n == 0 {
		return
	}
	r := p.list.RowAtIndex(min(p.n-1, max(0, p.selected()+step)))
	p.list.SelectRow(r)
	if b, ok := r.ComputeBounds(p.list); ok {
		adj := p.VAdjustment()
		adj.ClampPage(float64(b.Y()), float64(b.Y()+b.Height()))
	}
}

// suggestions are the /commands and @files that match what is being typed.
type suggestions struct {
	*pickList
	c         *Conversation
	inserts   []string // by row
	start     int      // the word being completed
	word      string
	dismissed string // closed with Esc for this word
	quiet     bool   // the prompt's text is being set, not typed
	files     []string
	loading   bool
}

func newSuggestions(c *Conversation) *suggestions {
	s := &suggestions{pickList: newPickList(300), c: c}
	s.AddCSSClass("conv-picker")
	s.SetVisible(false)
	s.list.ConnectRowActivated(func(*gtk.ListBoxRow) { s.accept() })
	buf := c.entry.Buffer()
	buf.NotifyProperty("cursor-position", s.update)
	buf.ConnectChanged(s.update)
	return s
}

func (s *suggestions) hide() {
	s.word = ""
	s.SetVisible(false)
}

func (s *suggestions) update() {
	buf := s.c.entry.Buffer()
	start, word, ok := lineedit.Token(buf.Text(buf.StartIter(), s.c.entry.cursor(), false))
	if s.quiet {
		s.dismissed = word
	}
	if !ok {
		s.dismissed = ""
	}
	if !ok || word == s.dismissed || s.c.shell {
		s.hide()
		return
	}
	if word == s.word && start == s.start {
		return
	}
	if word[0] == '@' && (s.word == "" || s.word[0] != '@') {
		s.loadFiles()
	}
	s.start, s.word = start, word
	s.fill()
}

// loadFiles reads the list of files anew for each @; until it is there, the last one serves.
func (s *suggestions) loadFiles() {
	if s.loading {
		return
	}
	s.loading = true
	cwd := s.c.S.Cwd
	go func() {
		files := claude.ProjectFiles(cwd)
		glib.IdleAdd(func() {
			s.files, s.loading = files, false
			if strings.HasPrefix(s.word, "@") && s.selected() <= 0 {
				s.fill()
			}
		})
	}()
}

func (s *suggestions) fill() {
	s.clear()
	s.inserts = nil
	if s.word[0] == '/' {
		for _, cmd := range claude.RankedNames(append(slices.Clone(s.c.S.Commands), ownCommands...), s.word[1:], func(c claude.Command) string { return c.Name }) {
			if cmd.Name == "" || s.n == suggested {
				continue
			}
			name := label(strings.TrimSpace("/"+cmd.Name+" "+cmd.ArgumentHint), "conv-pick-name")
			name.SetEllipsize(pango.EllipsizeEnd)
			name.SetWidthChars(26)
			name.SetMaxWidthChars(26)
			desc := label(strings.Join(strings.Fields(clean(cmd.Description)), " "), "dim-label")
			desc.SetEllipsize(pango.EllipsizeEnd)
			desc.SetHExpand(true)
			box := hbox(12)
			box.Append(name)
			box.Append(desc)
			s.add(box)
			s.inserts = append(s.inserts, "/"+cmd.Name+" ")
		}
	} else {
		typed := strings.TrimPrefix(s.word[1:], `"`)
		for _, f := range claude.RankedNames(s.files, typed, func(f string) string { return f }) {
			if f == typed {
				continue
			}
			if s.n == suggested {
				break
			}
			name := label(clean(f), "conv-pick-name")
			name.SetEllipsize(pango.EllipsizeStart)
			s.add(name)
			insert := lineedit.Mention(f)
			if strings.HasSuffix(f, "/") {
				insert = strings.TrimSuffix(insert, `"`) // to go on into the folder
			} else {
				insert += " "
			}
			s.inserts = append(s.inserts, insert)
		}
	}
	s.SetVisible(s.n > 0)
}

// key: Up and Down choose, Tab or Enter take, Esc closes.
func (s *suggestions) key(key uint, mods gdk.ModifierType) bool {
	if !s.Visible() || mods != 0 {
		return false
	}
	switch key {
	case gdk.KEY_Up:
		s.move(-1)
	case gdk.KEY_Down:
		s.move(1)
	case gdk.KEY_Tab, gdk.KEY_Return, gdk.KEY_KP_Enter:
		// A command that is there in full is sent.
		if i := s.selected(); key != gdk.KEY_Tab && i >= 0 && i < len(s.inserts) && s.inserts[i] == s.word+" " {
			s.hide()
			return false
		}
		return s.accept()
	case gdk.KEY_Escape:
		s.dismissed = s.word
		s.hide()
	default:
		return false
	}
	return true
}

func (s *suggestions) accept() bool {
	i := s.selected()
	if i < 0 || i >= len(s.inserts) || s.word == "" {
		return false
	}
	insert, start, end := s.inserts[i], s.start, s.start+len([]rune(s.word))
	buf := s.c.entry.Buffer()
	buf.BeginUserAction()
	buf.Delete(buf.IterAtOffset(start), buf.IterAtOffset(end))
	buf.Insert(buf.IterAtOffset(start), insert)
	buf.EndUserAction()
	s.c.entry.GrabFocus()
	return true
}
