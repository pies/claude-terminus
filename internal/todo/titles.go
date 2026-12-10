package todo

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Long tasks without a title get one, in a call of their own after an update: an update keeps
// the list's wording, and rewriting every task there makes it slow.

const (
	titleFrom  = 60 // characters: shorter tasks are fine as they are
	titleBatch = 80 // tasks per call
)

const titlePrompt = `You give the tasks of a to-do list short titles. Each line of the message is one task, after its number. Answer with one line for each, and nothing else:
L<number> = <title> | <details>
The title is what is to be done, or what the task is about, in at most 6 words, so it reads at a glance: no numbers, versions, times or reasons. It starts with a small letter, like the tasks do, unless its first word is a name. The details are the status and what matters next, at most about 20 words: keep what matters, drop the log of what happened (times, sizes, counts). Plain and lower-key, in short phrases joined by ";" rather than full sentences. Leave out Jira keys and links: the app keeps them.`

// untitled are the long tasks without a title, by line number (from 1).
func untitled(text string) map[int]string {
	out := map[int]string{}
	for n, l := range lines(text) {
		m := lineRE.FindStringSubmatch(tidy(l))
		if m == nil || m[1] == "" || strings.Contains(m[3], " | ") || len([]rune(m[3])) < titleFrom {
			continue
		}
		out[n+1] = m[3]
	}
	return out
}

var titledRE = regexp.MustCompile(`^\s*L(\d+)\s*=\s*(?:[-+]\s+)?(.+?)\s*$`)

// withTitles puts the titles Claude gave into the list. A task keeps its indent, its mark, and
// its Jira keys and merge request links, at the end.
func withTitles(text, said string, asked map[int]string) string {
	all := lines(text)
	for _, l := range lines(said) {
		m := titledRE.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		old, ok := asked[n]
		title, details := Split(m[2])
		if !ok || title == "" || n > len(all) {
			continue
		}
		line := tidy(all[n-1])
		lm := lineRE.FindStringSubmatch(line)
		if lm == nil || lm[3] != old {
			continue
		}
		var refs []string
		for _, k := range Key.FindAllString(old, -1) {
			if !strings.Contains(title+details, k) {
				refs = append(refs, k)
			}
		}
		for _, u := range MR.FindAllString(old, -1) {
			if !strings.Contains(title+details, u) {
				refs = append(refs, u)
			}
		}
		new := title
		if details != "" {
			new += " | " + details
		}
		if len(refs) > 0 {
			new += " - " + strings.Join(refs, " ")
		}
		all[n-1] = lm[1] + lm[2] + " " + new + idTail(lm[4])
	}
	return strings.Join(all, "\n") + "\n"
}

// giveTitles asks Claude for the titles of some long tasks, and puts them in the list if it
// wasn't changed meanwhile. More are asked for after, until all have one.
func (t *Compiler) giveTitles() {
	if t.titling || t.busy || t.check() {
		return
	}
	text := t.Text()
	todo := untitled(text)
	if len(todo) == 0 {
		return
	}
	asked := map[int]string{}
	var b strings.Builder
	for n := 1; n <= len(lines(text)) && len(asked) < titleBatch; n++ {
		if task, ok := todo[n]; ok {
			asked[n] = task
			fmt.Fprintf(&b, "L%d %s\n", n, task)
		}
	}
	t.titling, t.titlesAt = true, time.Now()
	go func() {
		said, err := t.runClaude(t.Model, titlePrompt, b.String(), timeout)
		t.Post(func() {
			t.titling = false
			switch {
			case err != nil:
				fmt.Fprintln(os.Stderr, "claude-terminus: To Do titles:", err) // again in 10 minutes
				return
			case t.Text() != text || t.busy: // the list changed meanwhile: again once it is still
				t.After(5*time.Second, t.giveTitles)
				return
			}
			if new := withTitles(text, said, asked); new != text {
				t.backup(text)
				t.write(new)
				t.Changed()
				if len(untitled(new)) < len(todo) { // it got on: the next ones
					t.After(2*time.Second, t.giveTitles)
				}
			}
		})
	}()
}
