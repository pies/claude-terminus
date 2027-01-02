package claude

import (
	"encoding/json"
	"strings"
)

// Side is where a side session starts: a copy of a session, that the user opened to talk about
// something without taking the session off its work. It can go on from a quick question (/btw),
// which Claude's own transcript doesn't have.
type Side struct {
	Question string `json:"question,omitempty"`
	Answer   string `json:"answer,omitempty"`
}

const (
	sideOpen  = "<side-session>"
	sideClose = "</side-session>"
	sideNote  = "This is a side conversation: a copy of the main session, made for a talk with the user. The main session goes on " +
		"with its work by itself, in the same files. So don't go on with that work here, or change files it may be working on, unless the user asks you to."
	sideAsked = "Before this, the user asked you a question on the side, and you answered. As JSON: "
)

// Note is what Claude is told before the first message of a side session.
func (s *Side) Note() string {
	text := sideOpen + sideNote
	if s.Question != "" {
		data, _ := json.Marshal(s) // (it escapes < and >)
		text += "\n" + sideAsked + string(data)
	}
	return text + sideClose + "\n\n"
}

// splitSide takes Note off a message; nil: it had none.
func splitSide(text string) (*Side, string) {
	note, found := strings.CutPrefix(strings.TrimSpace(text), sideOpen)
	note, rest, ok := strings.Cut(note, sideClose)
	if !found || !ok {
		return nil, text
	}
	s := &Side{}
	if _, asked, ok := strings.Cut(note, sideAsked); ok {
		json.Unmarshal([]byte(asked), s)
	}
	return s, strings.TrimSpace(rest)
}
