package ui

import (
	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// listDialog is a list to search and choose from. The keys go to the search, Up and Down
// choose a row, Enter takes it.
type listDialog struct {
	*adw.Dialog
	view   *adw.ToolbarView
	bar    *gtk.Box // with the search
	search *gtk.SearchEntry
	list   *gtk.ListBox
	runs   []func() // by row; nil for a heading

	onFill    func() // makes the list
	filledFor string // the search it was made for
}

func newListDialog(title, hint string, width, height int) *listDialog {
	d := &listDialog{Dialog: adw.NewDialog(), view: adw.NewToolbarView(), bar: hbox(6), search: gtk.NewSearchEntry(), list: gtk.NewListBox()}
	d.SetTitle(title)
	d.SetContentWidth(width)
	d.SetContentHeight(height)
	d.search.SetPlaceholderText(hint)
	d.search.SetHExpand(true)
	d.search.SetKeyCaptureWidget(d)
	d.list.SetSelectionMode(gtk.SelectionBrowse)
	d.list.AddCSSClass("launcher-list")
	d.bar.SetMarginStart(12)
	d.bar.SetMarginEnd(12)
	d.bar.SetMarginBottom(6)
	d.bar.Append(d.search)

	activate := func(r *gtk.ListBoxRow) {
		if r == nil || r.Index() >= len(d.runs) || d.runs[r.Index()] == nil {
			return
		}
		run := d.runs[r.Index()]
		d.Close()
		run()
	}
	d.list.ConnectRowActivated(activate)
	d.search.ConnectActivate(func() {
		if d.onFill != nil && d.search.Text() != d.filledFor {
			d.refill()
		}
		activate(d.list.SelectedRow())
	})
	d.search.ConnectStopSearch(func() { d.Close() })
	keys := gtk.NewEventControllerKey()
	keys.SetPropagationPhase(gtk.PhaseCapture)
	keys.ConnectKeyPressed(func(key, _ uint, _ gdk.ModifierType) bool {
		step := map[uint]int{gdk.KEY_Down: 1, gdk.KEY_Up: -1}[key]
		if r := d.list.SelectedRow(); step != 0 && r != nil {
			for i := r.Index() + step; i >= 0 && i < len(d.runs); i += step {
				if d.runs[i] != nil {
					d.choose(i)
					break
				}
			}
			return true
		}
		return false
	})
	control(d.search, keys)

	clamp := adw.NewClamp()
	clamp.SetMaximumSize(1100)
	clamp.SetChild(d.list)
	clamp.SetMarginStart(12)
	clamp.SetMarginEnd(12)
	clamp.SetMarginBottom(12)
	scroll := gtk.NewScrolledWindow()
	scroll.SetChild(clamp)
	scroll.SetVExpand(true)
	scroll.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	d.view.AddTopBar(adw.NewHeaderBar())
	d.view.AddTopBar(d.bar)
	d.view.SetContent(scroll)
	d.SetChild(d.view)
	d.SetFocus(d.search)
	return d
}

// onSearch fills the list now and as the search changes. That comes a moment after the typing,
// so Enter fills it first if it is behind: it must not take what the list showed before.
func (d *listDialog) onSearch(fill func()) {
	d.onFill = fill
	d.search.ConnectSearchChanged(d.refill)
	d.refill()
}

func (d *listDialog) refill() {
	d.filledFor = d.search.Text()
	d.onFill()
}

func (d *listDialog) clear() {
	d.list.RemoveAll()
	d.runs = nil
}

func (d *listDialog) add(child gtk.Widgetter, run func()) {
	r := gtk.NewListBoxRow()
	r.SetChild(child)
	d.list.Append(r)
	d.runs = append(d.runs, run)
}

func (d *listDialog) heading(text string) {
	d.list.Append(row(label(text, "heading", "launcher-heading")))
	d.runs = append(d.runs, nil)
}

func (d *listDialog) selectRow(i int) { d.list.SelectRow(d.list.RowAtIndex(i)) }

// choose selects a row and scrolls to it.
func (d *listDialog) choose(i int) {
	d.selectRow(i)
	d.list.RowAtIndex(i).GrabFocus()
	d.search.GrabFocus()
	d.search.SetPosition(-1)
}

func (d *listDialog) selectFirst() {
	for i, run := range d.runs {
		if run != nil {
			d.selectRow(i)
			return
		}
	}
}

// item is the number of a row among those that are no headings.
func (d *listDialog) item(row int) int {
	n := -1
	for _, run := range d.runs[:min(row+1, len(d.runs))] {
		if run != nil {
			n++
		}
	}
	return n
}
