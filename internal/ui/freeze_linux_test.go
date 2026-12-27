package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/diamondburned/gotk4/pkg/core/glib"
	coreglib "github.com/diamondburned/gotk4/pkg/glib/v2"

	"claude-terminus/internal/inspect"
)

func dawdle() { time.Sleep(400 * time.Millisecond) }

func TestFreezeIsNoted(t *testing.T) {
	watchFreezes()
	glib.IdleAdd(dawdle)
	glib.TimeoutAdd(20, func() bool { return true })
	for end := time.Now().Add(800 * time.Millisecond); time.Now().Before(end); {
		coreglib.MainContextDefault().Iteration(true)
	}
	if s := inspect.Freezes(); !strings.Contains(s, "1 of more than") {
		t.Error(s)
	}
}
