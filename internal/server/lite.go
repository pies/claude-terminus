package server

import (
	"encoding/json"
	"errors"
	"unicode/utf8"

	"terminus/internal/claude"
)

// A phone shows a step as one line until the user opens it. All of what the steps of a long
// session read and wrote, the pictures above all, is tens of megabytes: a client that asks for
// light rows (Call.Light) gets them without that, and the whole row with the call "row".

// Cut is what a light row was sent without.
type Cut struct {
	Images  int `json:"images,omitempty"`
	Added   int `json:"added,omitempty"` // lines of the changed files
	Removed int `json:"removed,omitempty"`
}

const liteText = 300 // bytes of a step's text that a light row has

// lite is the row without what takes long to send; the row itself if it has nothing like that.
func lite(r *Row) *Row {
	var cut Cut
	some := false
	short := func(s string) string {
		if len(s) <= liteText {
			return s
		}
		some = true
		n := liteText
		for !utf8.RuneStart(s[n]) {
			n--
		}
		return s[:n] + "…"
	}
	out := *r
	switch {
	case r.Prompt != nil && len(r.Prompt.Images) > 0:
		p := *r.Prompt
		cut.Images, p.Images, some = len(p.Images), nil, true
		out.Prompt = &p
	case r.Tool != nil:
		t := *r.Tool
		if len(t.Images) > 0 {
			cut.Images, t.Images, some = len(t.Images), nil, true
		}
		for _, c := range t.Changes {
			a, d := claude.Count(c.Hunks)
			cut.Added, cut.Removed = cut.Added+a, cut.Removed+d
		}
		if len(t.Changes) > 0 {
			t.Changes, some = nil, true
		}
		t.Text = short(t.Text)
		t.Input = make(claude.Args, len(r.Tool.Input))
		for k, v := range r.Tool.Input {
			if s, ok := v.(string); ok {
				v = short(s)
			} else if data, err := json.Marshal(v); err != nil || len(data) > liteText {
				v, some = "…", true
			}
			t.Input[k] = v
		}
		out.Tool = &t
	}
	if !some {
		return r
	}
	out.Cut = &cut
	return &out
}

func liteRows(rows []*Row) []*Row {
	out := make([]*Row, len(rows))
	for i, r := range rows {
		out[i] = lite(r)
	}
	return out
}

// wholeRow is a row of the session as it is now.
func (h *Session) wholeRow(epoch int64, n int) (*Row, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if epoch != h.epoch || n < 0 || n >= len(h.rows) {
		return nil, errNoRow
	}
	r := *h.rows[n]
	if r.Tool != nil { // it may still run
		t := *r.Tool
		r.Tool = &t
	}
	if r.Text != nil {
		t := *r.Text
		r.Text = &t
	}
	if r.Shell != nil {
		s := *r.Shell
		r.Shell = &s
	}
	if r.Request != nil {
		q := *r.Request
		r.Request = &q
	}
	return &r, nil
}

var errNoRow = errors.New("That part of the conversation is no longer there")
