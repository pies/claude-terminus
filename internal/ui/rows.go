package ui

import (
	"encoding/base64"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"regexp"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gdkpixbuf/v2"
	glibv2 "github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/markdown"
)

const maxLines = 400 // of a result or diff shown before "… more"

// --- small helpers -------------------------------------------------------------------

func vbox(spacing int, css ...string) *gtk.Box {
	b := gtk.NewBox(gtk.OrientationVertical, spacing)
	b.SetCSSClasses(css)
	return b
}

func hbox(spacing int, css ...string) *gtk.Box {
	b := gtk.NewBox(gtk.OrientationHorizontal, spacing)
	b.SetCSSClasses(css)
	return b
}

func label(text string, css ...string) *gtk.Label {
	l := gtk.NewLabel(text)
	l.SetXAlign(0)
	l.SetCSSClasses(css)
	return l
}

// menuRow is a row of a popover's menu: a flat button that closes the popover, then does f.
func menuRow(pop *gtk.Popover, box *gtk.Box, text string, f func()) *gtk.Button {
	l := label(text)
	l.SetEllipsize(pango.EllipsizeEnd)
	l.SetMaxWidthChars(50)
	b := gtk.NewButton()
	b.AddCSSClass("flat")
	b.SetChild(l)
	b.ConnectClicked(func() { pop.Popdown(); f() })
	box.Append(b)
	return b
}

func wrapped(text string, css ...string) *gtk.Label {
	l := label(text, css...)
	l.SetWrap(true)
	l.SetWrapMode(pango.WrapWordChar)
	return l
}

func row(child gtk.Widgetter, css ...string) *gtk.ListBoxRow {
	r := gtk.NewListBoxRow()
	r.SetChild(child)
	r.SetActivatable(false)
	r.SetSelectable(false)
	r.SetCSSClasses(css)
	return r
}

func separator() *gtk.Separator {
	line := gtk.NewSeparator(gtk.OrientationHorizontal)
	line.SetMarginTop(4)
	line.SetMarginBottom(4)
	return line
}

func clearBox(b *gtk.Box) {
	for c := b.FirstChild(); c != nil; c = b.FirstChild() {
		b.Remove(c)
	}
}

// --- texts ---------------------------------------------------------------------------

var linkTag = regexp.MustCompile(`</?a\b[^>]*>`)

// setMarkup shows markup, or the plain text if Pango does not take it.
func setMarkup(l *gtk.Label, markup, plain string) {
	// Pango's own check does not know links (GtkLabel does): check without them.
	if _, _, _, err := pango.ParseMarkup(linkTag.ReplaceAllString(markup, ""), 0); err != nil {
		l.SetText(plain)
		return
	}
	l.SetMarkup(markup)
}

func linked(l *gtk.Label) *gtk.Label {
	l.SetSelectable(true)
	l.ConnectActivateLink(func(uri string) bool {
		if cmd, ok := markdown.PromptCommand(uri); ok {
			if c := conversationOf(l); c != nil {
				c.offerCommand(cmd)
			}
			return true
		}
		path, line := markdown.ParseFileURI(uri)
		if path == "" {
			openLink(uri, l)
			return true
		}
		openPath(path, line, l)
		return true
	})
	return l
}

func blockWidget(b markdown.Block) gtk.Widgetter {
	switch b.Kind {
	case markdown.Code:
		l := linked(label("", "conv-code"))
		l.SetWrap(true)
		l.SetWrapMode(pango.WrapChar)
		setMarkup(l, b.Markup, b.Plain)
		monoCells(l)
		return l
	case markdown.Table:
		grid := gtk.NewGrid()
		grid.SetColumnSpacing(18)
		grid.SetRowSpacing(4)
		grid.AddCSSClass("conv-table")
		for r, cells := range b.Rows {
			for c, cell := range cells {
				// One line per cell; a wide table scrolls sideways.
				l := linked(label("", "conv-text"))
				setMarkup(l, cell, cell)
				grid.Attach(l, c, r, 1, 1)
			}
		}
		s := gtk.NewScrolledWindow()
		s.SetChild(grid)
		s.SetPolicy(gtk.PolicyExternal, gtk.PolicyNever)
		s.SetPropagateNaturalHeight(true)
		// Its scrollbar is below it: in it, without overlay scrollbars, it would take the
		// height of the last row.
		adj := s.HAdjustment()
		bar := gtk.NewScrollbar(gtk.OrientationHorizontal, adj)
		fits := func() { bar.SetVisible(adj.Upper() > adj.PageSize()+1) }
		adj.NotifyProperty("upper", fits)
		adj.NotifyProperty("page-size", fits)
		fits()
		box := vbox(0)
		box.Append(s)
		box.Append(bar)
		return box
	}
	l := linked(wrapped("", "conv-text"))
	l.SetHExpand(true)
	setMarkup(l, b.Markup, b.Plain)
	return l
}

func markdownBox(text, cwd string) *gtk.Box {
	box := vbox(8)
	for _, b := range markdown.Render(text, cwd) {
		box.Append(blockWidget(b))
	}
	return box
}

// textRow is a message of Claude's, drawn again as it streams in.
type textRow struct {
	*gtk.ListBoxRow
	box     *gtk.Box
	text    string
	cwd     string
	blocks  []markdown.Block
	widgets []gtk.Widgetter
	waiting bool
}

// newTextRow shows a message; one of Claude's has the time it came (the app's own have none).
func newTextRow(text, cwd, at string) *textRow {
	t := &textRow{box: vbox(8), cwd: cwd, text: text}
	t.box.SetHExpand(true)
	// The terminal's dot in front of each message.
	dot := label("⏺", "conv-dot")
	dot.SetWidthChars(2)
	dot.SetVAlign(gtk.AlignStart)
	outer := hbox(0)
	outer.Append(dot)
	outer.Append(t.box)
	if at != "" {
		when := label(at, "caption", "numeric", "conv-time")
		when.SetVAlign(gtk.AlignStart)
		when.SetMarginStart(12)
		when.SetMarginEnd(2)
		when.SetMarginTop(3)
		outer.Append(when)
	}
	t.ListBoxRow = row(outer, "conv-ai")
	t.render()
	return t
}

func (t *textRow) setText(text string) {
	t.text = text
	if !t.waiting {
		t.waiting = true
		after(80, func() bool { t.waiting = false; t.render(); return false })
	}
}

// render replaces only the blocks that changed, so that a long text streams in smoothly and
// what is selected in it stays selected.
func (t *textRow) render() {
	blocks := markdown.Render(t.text, t.cwd)
	same := 0
	for same < len(blocks) && same < len(t.blocks) && blocks[same].Equal(t.blocks[same]) {
		same++
	}
	for _, w := range t.widgets[same:] {
		t.box.Remove(w)
	}
	t.widgets = t.widgets[:same]
	for _, b := range blocks[same:] {
		w := blockWidget(b)
		t.box.Append(w)
		t.widgets = append(t.widgets, w)
	}
	t.blocks = blocks
	// A full answer gets an accent dot, a short status line a gray one.
	if markdown.IsFullAnswer(t.text) {
		t.AddCSSClass("conv-ai-answer")
	} else {
		t.RemoveCSSClass("conv-ai-answer")
	}
}

func userRow(text string, images []string, cwd string) *gtk.ListBoxRow {
	box := vbox(6, "conv-user")
	box.SetHAlign(gtk.AlignStart)
	for _, data := range images {
		if p := picture(data, 120); p != nil {
			box.Append(p)
		}
	}
	if text != "" {
		l := linked(wrapped(""))
		l.SetMaxWidthChars(90)
		setMarkup(l, markdown.UserMarkup(text, cwd), text)
		box.Append(l)
	}
	return row(box, "conv-user-row")
}

func noteRow(text string, isError bool) *gtk.ListBoxRow {
	css := "dim-label"
	if isError {
		css = "error"
	}
	l := wrapped(text, "caption", css)
	l.SetXAlign(0.5)
	return row(l, "conv-note")
}

func cutLines(text string, limit int) string {
	lines := strings.Split(text, "\n")
	if len(lines) <= limit {
		return text
	}
	return strings.Join(lines[:limit], "\n") + fmt.Sprintf("\n… %d more lines", len(lines)-limit)
}

// --- tool calls ----------------------------------------------------------------------

var toolIcons = map[string]string{
	"Bash": "utilities-terminal-symbolic", "Read": "document-open-symbolic",
	"Edit": "document-edit-symbolic", "MultiEdit": "document-edit-symbolic",
	"Write": "document-save-symbolic", "NotebookEdit": "document-edit-symbolic",
	"Grep": "edit-find-symbolic", "Glob": "edit-find-symbolic",
	"WebFetch": "web-browser-symbolic", "WebSearch": "web-browser-symbolic",
	"Agent": "system-users-symbolic", "Task": "system-users-symbolic",
	"TodoWrite": "view-list-symbolic", "TaskCreate": "view-list-symbolic", "TaskUpdate": "view-list-symbolic",
	"Monitor": "view-reveal-symbolic", "AskUserQuestion": "dialog-question-symbolic", "Skill": "starred-symbolic",
}

// toolRow is a tool call; opened, it shows its input and result.
type toolRow struct {
	*gtk.ListBoxRow
	a        *claude.Activity
	cwd      string
	status   *gtk.Image
	expander *gtk.Expander
	head     *gtk.Box
	built    bool
	pressed  func(selected func() bool) // called for a press on its text
}

func newToolRow(a *claude.Activity, cwd string) *toolRow {
	t := &toolRow{a: a, cwd: cwd, status: gtk.NewImage(), expander: gtk.NewExpander("")}
	icon := toolIcons[a.Name]
	if icon == "" {
		icon = "applications-system-symbolic"
	}
	head := hbox(8)
	head.Append(gtk.NewImageFromIconName(icon))
	head.Append(label(a.Name, "heading"))
	text := a.Summary(cwd)
	sum := label(text, "dim-label")
	sum.SetEllipsize(pango.EllipsizeEnd)
	sum.SetHExpand(true)
	sum.SetTooltipText(text)
	head.Append(sum)
	head.Append(t.status)
	t.head = head
	head.Append(label(a.Time, "caption", "numeric", "conv-time")) // shown on hover
	t.expander.SetLabelWidget(head)
	t.expander.NotifyProperty("expanded", func() {
		if t.expander.Expanded() && !t.built {
			t.build()
		}
	})
	t.ListBoxRow = row(t.expander, "conv-tool")
	t.update()
	return t
}

func (t *toolRow) update() {
	switch {
	case t.a.Error:
		t.status.SetFromIconName("dialog-error-symbolic")
		t.status.SetTooltipText("Failed")
	case !t.a.Done:
		t.status.SetFromIconName("content-loading-symbolic")
		t.status.SetTooltipText("Running")
	default:
		t.status.Clear()
	}
	if t.built {
		t.build()
	} else if len(t.a.Images) > 0 { // pictures show without opening the row
		t.expander.SetExpanded(true)
	}
}

func (t *toolRow) build() {
	t.built = true
	a := t.a
	box := vbox(6)
	box.SetMarginStart(24)
	box.SetMarginTop(4)
	box.SetMarginBottom(6)
	if d := a.Detail(); d != "" {
		box.Append(t.text(textView(d, "side-mono", "side-input")))
	}
	if len(a.Changes) > 0 {
		box.Append(t.text(diffView(a.Changes, t.cwd)))
	}
	for _, data := range a.Images {
		if p := picture(data, 120); p != nil {
			box.Append(p)
		}
	}
	if a.Text != "" && (len(a.Changes) == 0 || a.Error) {
		box.Append(t.text(textView(a.Text, "side-mono")))
	} else if !a.Done {
		box.Append(label("Running…", "dim-label"))
	}
	t.expander.SetChild(box)
}

// text makes a press on one of its texts known. (Only the press: the text takes the click.)
func (t *toolRow) text(w gtk.Widgetter) gtk.Widgetter {
	selected := func() bool {
		switch w := w.(type) {
		case *gtk.Label:
			_, _, ok := w.SelectionBounds()
			return ok
		case *gtk.TextView:
			return w.Buffer().HasSelection()
		}
		return false
	}
	click := gtk.NewGestureClick()
	click.SetPropagationPhase(gtk.PhaseCapture)
	click.ConnectPressed(func(int, float64, float64) {
		if t.pressed != nil {
			t.pressed(selected)
		}
	})
	control(w, click)
	return w
}

// textView shows a command, a result or the like. (A label: a text view does not know its
// height when its row is first measured.)
func textView(text string, css ...string) *gtk.Label {
	l := label(cutLines(clean(text), maxLines), css...)
	l.SetWrap(true)
	l.SetWrapMode(pango.WrapWordChar)
	l.SetSelectable(true)
	monoCells(l)
	return l
}

// clean is text as GTK takes it.
func clean(text string) string {
	return strings.ToValidUTF8(strings.ReplaceAll(text, "\x00", ""), "�")
}

// diffView shows added lines green and removed ones red.
func diffView(changes []claude.Change, cwd string) *gtk.TextView {
	var lines []string
	var kinds []byte
	add := func(kind byte, text string) {
		lines, kinds = append(lines, text), append(kinds, kind)
	}
	shown := 0
	for _, c := range changes {
		if len(changes) > 1 {
			add('#', claude.Short(c.Path, cwd))
		}
		for _, h := range c.Hunks {
			if h.OldStart > 0 || h.NewStart > 0 {
				add('@', fmt.Sprintf("@@ -%d,%d +%d,%d @@", h.OldStart, h.OldLines, h.NewStart, h.NewLines))
			}
			for _, l := range h.Lines {
				if shown++; shown > maxLines {
					continue
				}
				kind := byte(' ')
				if l != "" {
					kind = l[0]
				}
				add(kind, l)
			}
		}
	}
	if shown > maxLines {
		add('@', fmt.Sprintf("… %d more lines", shown-maxLines))
	}
	for i := range lines {
		lines[i] = clean(lines[i])
	}
	v := gtk.NewTextView() // it shades whole lines, which a label cannot
	v.SetEditable(false)
	v.SetCursorVisible(false)
	v.SetWrapMode(gtk.WrapWordChar)
	v.AddCSSClass("side-mono")
	v.SetTopMargin(4)
	v.SetBottomMargin(4)
	v.SetLeftMargin(6)
	v.SetRightMargin(6)
	v.ConnectMap(func() { idle(v.QueueResize) }) // now it knows its height
	buf := v.Buffer()
	buf.SetText(strings.Join(lines, "\n"))
	tag := func(property string, value any) *gtk.TextTag {
		t := gtk.NewTextTag("")
		t.SetObjectProperty(property, value)
		buf.TagTable().Add(t)
		return t
	}
	tags := map[byte]*gtk.TextTag{
		'+': tag("paragraph-background", "rgba(46,160,67,0.22)"),
		'-': tag("paragraph-background", "rgba(248,81,73,0.22)"),
		'@': tag("foreground", "rgb(127,127,127)"),
		'#': tag("weight", int(pango.WeightBold)),
	}
	at := 0
	for i, l := range lines {
		n := len([]rune(l)) + 1
		if t := tags[kinds[i]]; t != nil {
			buf.ApplyTag(t, buf.IterAtOffset(at), buf.IterAtOffset(at+n))
		}
		at += n
	}
	return v
}

// shownPictures are the pictures in conversations (base64), by their widget: takeApart forgets
// them. They are decoded only to be looked at: a screenshot takes 8 MB or more then.
var shownPictures = map[uintptr]string{}

// picturesAround are the pictures of the conversation that a picture is in, and its place
// among them; nil if it is in none.
func picturesAround(from gtk.Widgetter) ([]string, int) {
	list := gtk.BaseWidget(from).Parent()
	for list != nil && !gtk.BaseWidget(list).HasCSSClass("conv-list") {
		list = gtk.BaseWidget(list).Parent()
	}
	if list == nil {
		return nil, 0
	}
	var all []string
	at, want := 0, glib.InternObject(from).Native()
	var walk func(w gtk.Widgetter)
	walk = func(w gtk.Widgetter) {
		for c := gtk.BaseWidget(w).FirstChild(); c != nil; c = gtk.BaseWidget(c).NextSibling() {
			key := glib.InternObject(c).Native()
			if t := shownPictures[key]; t != "" {
				if key == want {
					at = len(all)
				}
				all = append(all, t)
			} else {
				walk(c)
			}
		}
	}
	walk(list)
	return all, at
}

// decoded is the whole picture; nil if it can't be read.
func decoded(data string) *gdk.Texture {
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return nil
	}
	t, err := gdk.NewTextureFromBytes(glibv2.NewBytesWithGo(raw))
	if err != nil {
		return nil
	}
	return gdk.BaseTexture(t)
}

// decodeLater reads the whole picture in the background, then calls f, unless it can't be read.
func decodeLater(data string, f func(t *gdk.Texture)) {
	go func() {
		if t := decoded(data); t != nil {
			idle(func() { f(t) })
		}
	}()
}

// thumbnail is a picture at most so high, and the size of the whole one. It has twice the
// pixels, for screens that show things at 200 %.
func thumbnail(data string, height int) (t *gdk.Texture, w, h int) {
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return nil, 0, 0
	}
	load := gdkpixbuf.NewPixbufLoader()
	load.ConnectSizePrepared(func(width, height0 int) {
		w, h = width, height0
		if h > 2*height {
			load.SetSize(max(1, w*2*height/h), 2*height)
		}
	})
	werr := load.Write(raw)
	if err := load.Close(); err == nil && werr == nil && w > 0 && h > 0 {
		if buf := load.Pixbuf(); buf != nil {
			return gdk.NewTextureForPixbuf(buf), w, h
		}
	}
	if t = decoded(data); t == nil { // a kind that only GTK reads
		return nil, 0, 0
	}
	return t, t.Width(), t.Height()
}

// pictureSize is from the start of the picture: that is quick. 0, 0 for a kind Go doesn't know.
func pictureSize(data string) (w, h int) {
	c, _, err := image.DecodeConfig(base64.NewDecoder(base64.StdEncoding, strings.NewReader(data)))
	if err != nil {
		return 0, 0
	}
	return c.Width, c.Height
}

var decoding = make(chan struct{}, 2) // so many pictures at a time

// picture is a thumbnail, at most this high. It has its size at once and shows a little later:
// a big screenshot takes 50 ms to read.
func picture(data string, height int) gtk.Widgetter {
	var texture *gdk.Texture
	fullW, fullH := pictureSize(data)
	later := fullW > 0 && fullH > 0
	if !later {
		if texture, fullW, fullH = thumbnail(data, height); texture == nil {
			return nil
		}
	}
	w, h := float64(fullW), float64(fullH)
	scale := min(1, float64(height)/h)
	p := gtk.NewPicture()
	show := func(t *gdk.Texture) { p.SetPaintable(scaled(t, max(1, w*scale), max(1, h*scale))) }
	if !later {
		show(texture)
	}
	p.SetCanShrink(true)
	p.SetContentFit(gtk.ContentFitContain)
	p.SetSizeRequest(-1, int(h*scale))
	p.SetHAlign(gtk.AlignStart)
	p.AddCSSClass("side-image")
	p.SetTooltipText(fmt.Sprintf("%d×%d, click to enlarge", fullW, fullH))
	p.SetCursorFromName("pointer")
	click := gtk.NewGestureClick()
	click.ConnectReleased(func(int, float64, float64) {
		decodeLater(data, func(t *gdk.Texture) {
			if p.Root() != nil {
				showPicture(t, "", p)
			}
		})
	})
	key := glib.InternObject(p).Native()
	shownPictures[key] = data
	if later {
		go func() {
			decoding <- struct{}{}
			t, _, _ := thumbnail(data, height)
			<-decoding
			idle(func() {
				switch {
				case shownPictures[key] == "": // gone already
				case t == nil:
					p.SetVisible(false)
				default:
					show(t)
				}
			})
		}()
	}
	p.ConnectDestroy(func() { delete(shownPictures, key) })
	control(p, click)
	// It asks for the height that it would have at the full width of its row.
	clamp := adw.NewClamp()
	clamp.SetUnit(adw.LengthUnitPx)
	clamp.SetMaximumSize(int(max(1, w*scale)))
	clamp.SetTighteningThreshold(int(max(1, w*scale)))
	clamp.SetHAlign(gtk.AlignStart)
	clamp.SetChild(p)
	return clamp
}
