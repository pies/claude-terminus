package ui

import (
	"fmt"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// searchSwitch is a tool window header's search: a field where there is room, else a 🔍 button
// with the field in its popover. Its box goes in the header; its breakpoint, on the bin that
// knows the window's width, switches between the two.
type searchSwitch struct {
	box   *gtk.Box // the field, or the button
	btn   *gtk.MenuButton
	field *gtk.SearchEntry
	pop   *gtk.Box // the popover's content: the field, while narrow
	gap   *gtk.Box // what takes the room in the header while it is narrow; may be nil
}

func newSearchSwitch(field *gtk.SearchEntry, tip string, popWidth int, gap *gtk.Box) *searchSwitch {
	s := &searchSwitch{box: hbox(0), btn: gtk.NewMenuButton(), field: field, pop: hbox(0, "todo-search-pop"), gap: gap}
	field.SetPlaceholderText("Search")
	field.SetObjectProperty("width-chars", 6)
	field.SetHExpand(true)
	field.SetVAlign(gtk.AlignCenter)
	s.box.SetHExpand(true)
	s.box.Append(field)
	s.btn.SetIconName("system-search-symbolic")
	s.btn.SetTooltipText(tip)
	s.btn.AddCSSClass("flat")
	s.btn.SetVAlign(gtk.AlignCenter)
	s.btn.SetVisible(false)
	pop := gtk.NewPopover()
	s.pop.SetSizeRequest(popWidth, -1)
	pop.SetChild(s.pop)
	pop.ConnectShow(func() { idle(func() { field.GrabFocus() }) })
	s.btn.SetPopover(pop)
	s.box.Append(s.btn)
	// The button is marked while there is something searched for, which its field hides.
	field.ConnectSearchChanged(func() { setClass(s.btn, "todo-shown", strings.TrimSpace(field.Text()) != "") })
	if gap != nil {
		gap.SetHExpand(false) // the field takes the room
	}
	return s
}

// breakpoint makes it a button up to a width.
func (s *searchSwitch) breakpoint(width int) *adw.Breakpoint {
	b := adw.NewBreakpoint(adw.BreakpointConditionParse(fmt.Sprintf("max-width: %dpx", width)))
	b.ConnectApply(func() { s.narrow(true) })
	b.ConnectUnapply(func() { s.narrow(false) })
	return b
}

func (s *searchSwitch) narrow(on bool) {
	if on == s.btn.Visible() {
		return
	}
	if on {
		s.box.Remove(s.field)
		s.pop.Append(s.field)
	} else {
		s.btn.Popdown()
		s.pop.Remove(s.field)
		s.box.Prepend(s.field)
	}
	s.btn.SetVisible(on)
	s.box.SetHExpand(!on)
	if s.gap != nil {
		s.gap.SetHExpand(on)
	}
}

// start goes to the field, opening the popover while it is a button.
func (s *searchSwitch) start() {
	if s.btn.Visible() {
		s.btn.Popup()
		return
	}
	s.field.GrabFocus()
}
