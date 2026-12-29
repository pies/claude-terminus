package ui

import (
	"slices"
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

func TestKeys(t *testing.T) {
	ctrl, shift := gdk.ControlMask, gdk.ShiftMask
	if k := pressed(gdk.KEY_T, ctrl|shift|gdk.LockMask); k != comboOf("<Ctrl><Shift>t") {
		t.Errorf("Ctrl+Shift+T: %v", k)
	}
	if k := pressed(gdk.KEY_question, ctrl|shift); k != comboOf("<Ctrl>question") {
		t.Errorf("Ctrl+?: %v", k)
	}
	if pressed(gdk.KEY_a, shift).usable() || pressed(gdk.KEY_Control_L, 0).usable() || !pressed(gdk.KEY_F6, 0).usable() || !pressed(gdk.KEY_Left, gdk.AltMask).usable() {
		t.Error("which keys are usable")
	}
	seen := map[combo]string{} // the usual ones don't clash
	for _, group := range shortcuts {
		for _, s := range group.keys {
			for _, a := range keysOf(s) {
				k := comboOf(a)
				if use := fixedUse(k) + seen[k]; use != "" || k.key == 0 || s.action == "" {
					t.Errorf("%s of %q is also for %q", a, s.title, use)
				}
				seen[k] = s.title
			}
		}
	}

	// The to-do list gets the key of a new session, which gets it back once that is undone.
	k := comboOf(keysOf(shortcuts[0].keys[0])[0]) // Ctrl+T, or ⌘T on a Mac
	own := setKey(nil, "win.todo", &k)
	all := actionKeys(own)
	if len(all["win.new-here"]) != 0 || len(all["win.todo"]) != 1 || comboOf(all["win.todo"][0]) != k {
		t.Errorf("%v %v", all["win.new-here"], all["win.todo"])
	}
	own = setKey(own, "win.projects", &k) // and then the projects
	if all = actionKeys(own); !slices.Equal(all["win.todo"], keysOf(shortcuts[0].keys[6])) || len(all["win.projects"]) != 1 {
		t.Errorf("%v %v", all["win.todo"], all["win.projects"])
	}
	if all = actionKeys(nil); !slices.Equal(all["win.new-here"], keysOf(shortcuts[0].keys[0])) {
		t.Errorf("%v", all["win.new-here"])
	}

	own = without(own, "win.new-here", []combo{k}) // "Reset" takes it back
	if all = actionKeys(own); len(own) != 0 || len(all["win.new-here"]) != 1 {
		t.Errorf("%v", own)
	}
}

func TestPromptKeys(t *testing.T) {
	defer setPromptKeys(nil)
	does := func(accel string) string {
		k := comboOf(accel)
		key, mods, what := promptKey(k.key, k.mods)
		return gtk.AcceleratorName(key, mods) + " " + what
	}
	setPromptKeys(nil)
	for accel, want := range map[string]string{"<Ctrl>r": "<Control>r prompt.search", "<Alt>Return": "<Shift>Return prompt.new-line",
		"<Ctrl>g": "<Control>g other", "x": "x other", "Return": "Return other", "Escape": "Escape prompt.stop"} {
		if got := does(accel); got != want {
			t.Errorf("%s: %q, not %q", accel, got, want)
		}
	}
	search, start := comboOf("<Ctrl>g"), comboOf("<Ctrl>r")
	own := setKey(nil, "prompt.search", &search)
	own = setKey(own, "prompt.background", nil)
	setPromptKeys(own)
	if does("<Ctrl>g") != "<Control>r prompt.search" || does("<Ctrl>r") != "<Control>r " || does("<Ctrl>b") != "<Control>b other" {
		t.Errorf("%q %q %q", does("<Ctrl>g"), does("<Ctrl>r"), does("<Ctrl>b"))
	}
	setPromptKeys(setKey(own, "prompt.line-start", &start)) // the usual key of another
	if does("<Ctrl>r") != "<Control>a prompt.line-start" || does("<Ctrl>a") != "<Control>a " {
		t.Errorf("%q %q", does("<Ctrl>r"), does("<Ctrl>a"))
	}
}
