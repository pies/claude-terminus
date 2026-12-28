package ui

import (
	"slices"
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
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
	for _, group := range shortcuts { // the usual ones don't clash
		for _, s := range group.keys {
			for _, a := range keysOf(s) {
				if use := fixedUse(comboOf(a)); s.action != "" && use != "" {
					t.Errorf("%s of %q is also for %q", a, s.title, use)
				}
			}
		}
	}

	// The to-do list gets the key of a new session, which gets it back once that is undone.
	k := comboOf("<Ctrl>t")
	own := setKey(nil, "win.todo", &k)
	all := actionKeys(own)
	if len(all["win.new-here"]) != 0 || len(all["win.todo"]) != 1 || comboOf(all["win.todo"][0]) != k {
		t.Errorf("%v %v", all["win.new-here"], all["win.todo"])
	}
	own = setKey(own, "win.projects", &k) // and then the projects
	if all = actionKeys(own); len(all["win.todo"]) != 0 || len(all["win.projects"]) != 1 {
		t.Errorf("%v %v", all["win.todo"], all["win.projects"])
	}
	if all = actionKeys(nil); !slices.Equal(all["win.new-here"], keysOf(shortcuts[0].keys[0])) {
		t.Errorf("%v", all["win.new-here"])
	}
}
