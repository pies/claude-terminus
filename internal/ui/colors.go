package ui

import (
	"context"
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/claude"
)

// promptColor is one of the colors /color offers, in the order of the grid.
type promptColor struct {
	name    string
	r, g, b int
}

// promptColors go round the color wheel, 8 to a row. Claude Code's own eight have its shades.
var promptColors = []promptColor{
	{"red", 220, 38, 38}, {"rose", 225, 29, 72}, {"coral", 239, 105, 80}, {"orange", 217, 119, 87},
	{"amber", 217, 119, 6}, {"yellow", 202, 138, 4}, {"gold", 180, 150, 40}, {"olive", 132, 140, 40},
	{"lime", 101, 163, 13}, {"green", 22, 163, 74}, {"emerald", 5, 150, 105}, {"mint", 52, 190, 150},
	{"teal", 13, 148, 136}, {"cyan", 8, 145, 178}, {"sky", 14, 165, 233}, {"blue", 106, 155, 204},
	{"indigo", 99, 102, 241}, {"violet", 139, 92, 246}, {"purple", 130, 125, 189}, {"lavender", 167, 139, 250},
	{"magenta", 192, 38, 211}, {"pink", 196, 102, 134}, {"brown", 161, 98, 57}, {"slate", 100, 116, 139},
}

func colorNames() []string {
	names := make([]string, len(promptColors))
	for i, k := range promptColors {
		names[i] = k.name
	}
	return names
}

var hexColor = regexp.MustCompile(`^#([0-9a-f]{3}|[0-9a-f]{6})$`)

// colorRGB is the color's red, green and blue: of a name in the list or of #rgb or #rrggbb.
func colorRGB(color string) (r, g, b int, ok bool) {
	if i := slices.IndexFunc(promptColors, func(k promptColor) bool { return k.name == color }); i >= 0 {
		k := promptColors[i]
		return k.r, k.g, k.b, true
	}
	if !hexColor.MatchString(color) {
		return 0, 0, 0, false
	}
	h := color[1:]
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	fmt.Sscanf(h, "%02x%02x%02x", &r, &g, &b)
	return r, g, b, true
}

// colorClass is the CSS class that gives the prompt the color; the rule is made the first time.
var (
	colorRules    = map[string]bool{}
	colorProvider *gtk.CSSProvider
	colorCSS      strings.Builder
)

func colorClass(color string) string {
	r, g, b, ok := colorRGB(color)
	if !ok {
		return ""
	}
	class := "color-" + strings.TrimPrefix(color, "#")
	if !colorRules[class] {
		colorRules[class] = true
		rgb := fmt.Sprintf("rgb(%d,%d,%d)", r, g, b)
		fmt.Fprintf(&colorCSS, ".conv-prompt.%s { border-color: %s; }\n.conv-prompt.%s .conv-prompt-mark, .color-swatch.%s { color: %s; }\n.color-swatch.%s > .swatch { background-color: %s; }\n",
			class, rgb, class, class, rgb, class, rgb)
		if colorProvider == nil {
			colorProvider = gtk.NewCSSProvider()
			gtk.StyleContextAddProviderForDisplay(gdk.DisplayGetDefault(), colorProvider, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION+2)
		}
		colorProvider.LoadFromString(colorCSS.String())
	}
	return class
}

func (c *Conversation) setColor(arg string) {
	arg = strings.ToLower(strings.TrimSpace(arg))
	switch {
	case arg == "":
		c.chooseColor()
		return
	case arg == "random":
		for arg == "random" || arg == c.S.Color {
			arg = promptColors[rand.IntN(len(promptColors))].name
		}
	case slices.Contains([]string{"default", "reset", "none", "gray", "grey"}, arg):
		arg = "default"
	default:
		if _, _, _, ok := colorRGB(arg); !ok {
			c.reply("/color "+arg, "The colors are "+strings.Join(colorNames(), ", ")+", default, random, and any #rrggbb.")
			return
		}
	}
	c.applyColor(arg)
}

func (c *Conversation) applyColor(color string) {
	if color == c.S.Color {
		return
	}
	c.S.Color = color
	if c.far != nil {
		c.far.Do("color", color)
	}
	c.showColor()
	c.Changed()
	// Claude Code keeps its own eight with the session; the others only this app keeps.
	if c.S.Out != nil && (color == "default" || slices.Contains(claude.Colors, color)) {
		c.send("/color " + color)
	}
}

func (c *Conversation) showColor() {
	if c.colorClass != "" {
		c.promptBox.RemoveCSSClass(c.colorClass)
	}
	c.colorClass = colorClass(c.S.Color)
	if c.colorClass != "" {
		c.promptBox.AddCSSClass(c.colorClass)
	}
}

// chooseColor shows the colors as a grid over the prompt.
func (c *Conversation) chooseColor() {
	pop := gtk.NewPopover()
	pop.SetPosition(gtk.PosTop)
	pop.SetHAlign(gtk.AlignStart) // over the ❯ at the window's edge, not out of the window
	pop.SetHasArrow(false)        // it would be at the grid's rounded corner
	pop.SetParent(c.mark)
	pop.ConnectClosed(func() {
		glib.IdleAdd(pop.Unparent)
		c.Focus()
	})
	pick := func(color string) {
		pop.Popdown()
		c.applyColor(color)
	}
	box := gtk.NewBox(gtk.OrientationVertical, 8)
	box.AddCSSClass("color-chooser")
	grid := gtk.NewGrid()
	grid.SetRowSpacing(4)
	grid.SetColumnSpacing(4)
	focus := (*gtk.Button)(nil)
	for i, k := range promptColors {
		b := swatch(k.name, k.name, c.S.Color == k.name, func() { pick(k.name) })
		if i == 0 || c.S.Color == k.name {
			focus = b
		}
		grid.Attach(b, i%8, i/8, 1, 1)
	}
	box.Append(grid)
	row := hbox(4)
	def := gtk.NewButtonWithLabel("Default")
	def.ConnectClicked(func() { pick("default") })
	random := gtk.NewButtonWithLabel("Random")
	random.ConnectClicked(func() { pop.Popdown(); c.setColor("random") })
	custom := gtk.NewButtonWithLabel("Custom…")
	custom.ConnectClicked(func() {
		pop.Popdown()
		c.customColor()
	})
	for _, b := range []*gtk.Button{def, random, custom} {
		b.SetHExpand(true)
		row.Append(b)
	}
	if hexColor.MatchString(c.S.Color) { // the custom one in use, to go back to it
		row.Prepend(swatch(c.S.Color, c.S.Color, true, func() { pick(c.S.Color) }))
	}
	box.Append(row)
	pop.SetChild(box)
	pop.Popup()
	focus.GrabFocus()
}

func swatch(color, tooltip string, chosen bool, onClick func()) *gtk.Button {
	dot := gtk.NewBox(gtk.OrientationVertical, 0)
	dot.AddCSSClass("swatch")
	if chosen {
		check := gtk.NewImageFromIconName("object-select-symbolic")
		check.SetVExpand(true)
		dot.Append(check)
	}
	b := gtk.NewButton()
	b.SetChild(dot)
	b.SetCSSClasses([]string{"flat", "color-swatch", colorClass(color)})
	b.SetTooltipText(tooltip)
	b.ConnectClicked(onClick)
	return b
}

// customColor lets one pick any color.
func (c *Conversation) customColor() {
	d := gtk.NewColorDialog()
	d.SetTitle("Prompt Color")
	d.SetWithAlpha(false)
	var initial *gdk.RGBA
	if r, g, b, ok := colorRGB(c.S.Color); ok {
		rgba := gdk.NewRGBA(float32(r)/255, float32(g)/255, float32(b)/255, 1)
		initial = &rgba
	}
	d.ChooseRGBA(context.Background(), &c.pane.win.ApplicationWindow.Window, initial, func(res gio.AsyncResulter) {
		rgba, err := d.ChooseRGBAFinish(res)
		if err != nil || rgba == nil || c.closed {
			return
		}
		to := func(f float32) int { return int(f*255 + 0.5) }
		c.applyColor(fmt.Sprintf("#%02x%02x%02x", to(rgba.Red()), to(rgba.Green()), to(rgba.Blue())))
	})
}
