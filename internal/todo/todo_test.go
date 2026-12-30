package todo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"terminus/internal/claude"
)

const sample = `- Releases - this week
  - shop 1.2 to production - ABC-1
    + stage
  + web 3

- Ideas
  - dark mode

- buy a cable
`

func TestParse(t *testing.T) {
	items := Parse(sample)
	if len(items) != 3 || len(items[0].Children) != 2 || items[0].Children[0].Children[0].Text != "stage" || !items[0].Children[1].Done || items[2].Line != 8 {
		t.Fatalf("%+v", items)
	}
	if n := OpenCount(items); n != 3 {
		t.Error("open", n)
	}
	moved := "- new\n\n" + sample
	text, ok := toggle(moved, items[0].Children[0])
	if !ok || !strings.Contains(text, "  + shop 1.2 to") || strings.Count(text, "+") != 3 {
		t.Error(text)
	}
	if _, ok := toggle(sample, &Item{Text: "gone"}); ok {
		t.Error("ticked nothing")
	}
}

func TestCheckFile(t *testing.T) {
	if got, err := checkFile("\n- a\n\n\n\n-\tb\n", "", 2); err != nil || got != "- a\n\n- b\n" {
		t.Errorf("%q %v", got, err)
	}
	if got, err := checkFile("- a  \n\n\n\n- b\n", "", 2); err != nil || got != "- a\n\n- b\n" {
		t.Errorf("%q %v", got, err)
	}
	if _, err := checkFile("- a\n", strings.Repeat("- x\n", 11), 2); err == nil {
		t.Error("lost too much")
	}
	if _, err := checkFile(" ", "", 2); err == nil {
		t.Error("empty")
	}
}

const link = "https://gitlab.com/example/shop/-/merge_requests/"

func TestLinks(t *testing.T) {
	got := closeMerged("- shop MR open - "+link+"12\n    - MR still open - "+link+"12\n- MR open - "+link+"12 "+link+"13\n",
		map[string]MergeRequest{"example/shop!12": {State: "merged"}, "example/shop!13": {State: "opened"}})
	want := "- shop MR merged - " + link + "12\n    + MR merged - " + link + "12\n- MR open - " + link + "12 " + link + "13\n"
	if got != want {
		t.Errorf("%s", got)
	}
	if got := dropUnknownLinks("- a - "+link+"1 "+link+"2\n  - b - "+link+"3\n", "see "+link+"2#note"); got != "- a - "+link+"2\n  - b\n" {
		t.Errorf("%q", got)
	}
	if got := withStates("x "+link+"1.", map[string]string{"example/shop!1": "merged"}); !strings.Contains(got, "[now: merged]") {
		t.Error(got)
	}
}

func TestParseAnswer(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.Local)
	got := parseClosed("2026-12-03 Releases: shop 1.2\n- 2026-12-04 a thing: with a colon\n2026-11-01 old\n2026-12-02 KNOWN  thing\nnone", []Entry{{Text: "known thing"}}, now)
	if len(got) != 2 || got[0].Theme != "Releases" || got[0].Text != "shop 1.2" || got[1].At != stamp(now) {
		t.Errorf("%+v", got)
	}
	qs := parseQuestions(`[{"kind":"question","text":"Still wanted?","options":["a","b","c","d","e"]},{"kind":"run","text":"no prompt"},{"kind":"run","text":"Look","prompt":"do"},{"kind":"question","text":7}]`, map[string]bool{})
	if len(qs) != 2 || len(qs[0].Options) != 4 || qs[1].Label != "Run" {
		t.Errorf("%+v", qs)
	}
	if got := changedLines("a\nb\nc\n", "a\nc\nd\n"); got != "-b\n+d" {
		t.Errorf("%q", got)
	}
}

func TestCompile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	t.Setenv("PATH", "/nonexistent") // no twg, glab or claude
	claude.Home, claude.ProjectsDir = home, filepath.Join(home, "projects")
	write := func(path, text string) string {
		path = filepath.Join(home, path)
		os.MkdirAll(filepath.Dir(path), 0o755)
		os.WriteFile(path, []byte(text), 0o600)
		return path
	}
	now := time.Now().UTC().Format(time.RFC3339)
	write("projects/-work/s1.jsonl", `{"type":"user","cwd":"`+home+`/work","timestamp":"`+now+`","message":{"role":"user","content":"deploy the shop"}}
{"type":"assistant","cwd":"`+home+`/work","timestamp":"`+now+`","message":{"role":"assistant","id":"m","content":[{"type":"text","text":"Deployed."}]}}
`)
	write("projects/-play/s2.jsonl", `{"type":"user","cwd":"`+home+`/play","timestamp":"`+now+`","message":{"role":"user","content":"secret game"}}
`)
	write("vault/note.md", "a note in the vault")
	write("work/shop/TODO.md", "# Shop\n\n- [ ] sell more\n- [x] open the door\n  with a key\n\n## Done\n\n- painted it\n\n### 2025\n- built it\n\n## Ideas\n\n1. a cafe\n")
	write("work/shop/node_modules/TODO.md", "- [ ] not ours")
	write("play/TODO.md", "- [ ] win the game")
	posts := make(chan func(), 20)
	c := NewCompiler(&Config{Folder: filepath.Join(home, "work"), Source: write("notes.md", "- shop\n- cable\n"),
		Target: write("claude.md", sample), Vault: filepath.Join(home, "vault")})
	c.Post = func(f func()) { posts <- f }
	c.After = func(time.Duration, func()) {}
	c.Changed = func() {}
	c.Scope = func() Scope { return Scope{} }
	var message string
	answer := "<file>\n- Releases\n  - shop 1.3 [now: open]\n\n- Ideas\n  - dark mode\n</file>\n<changes>\n- Shop is out\n</changes><closed>\n" +
		time.Now().Format("2006-01-02") + ` Releases: shop 1.2
</closed><questions>[{"kind":"question","about":"Ideas","text":"Still?","options":["Yes"]}]</questions>`
	tick := false
	c.ask = func(m string) (string, error) {
		message = m
		if tick {
			c.write("- changed meanwhile\n")
		}
		return answer, nil
	}
	c.compile()
	(<-posts)()
	if c.Error != "" || c.busy || noIDs(c.Text()) != "- Releases\n  - shop 1.3\n\n- Ideas\n  - dark mode\n" {
		t.Fatalf("%s %s", c.Error, c.Text())
	}
	if !strings.Contains(message, "L1 - Releases - this week") {
		t.Errorf("the list isn't numbered: %s", message)
	}
	for _, s := range []string{"Engineer: deploy the shop\nClaude: Deployed.", "a note in the vault", "- cable", "- buy a cable", "# Shop\n- [ ] sell more\n## Ideas\n1. a cafe\n"} {
		if !strings.Contains(message, s) {
			t.Errorf("no %q in %s", s, message)
		}
	}
	for _, s := range []string{"secret game", "win the game", "not ours", "with a key", "painted", "built it"} {
		if strings.Contains(message, s) {
			t.Errorf("%q in %s", s, message)
		}
	}
	if got := c.listsOf(filepath.Join(home, "play", "deep")); len(got) != 1 {
		t.Error(got)
	}
	if len(c.Closed()) != 1 || len(c.State.Questions) != 1 || c.State.Changes[0] != "Shop is out" || c.State.Offsets["s1"] == 0 {
		t.Errorf("%+v", c.State)
	}
	c.Settle(c.State.Questions[0], "answered", "No")
	if c.pokedAt.IsZero() || !strings.Contains(c.message("", ""), ", answered, NEW] Ideas: Still? → No") {
		t.Error(c.message("", ""))
	}
	// Another start has it all; undo goes back.
	closed := *c.State.Closed
	c.State.Closed = &[]Entry{}
	c.save()
	if NewCompiler(c.Config).State.Closed == nil {
		t.Error("nothing closed is like never compiled")
	}
	c.State.Closed = &closed
	c.save()
	d := NewCompiler(c.Config)
	d.Changed = func() {}
	if len(d.State.Answers) != 1 || !d.CanUndo() {
		t.Errorf("%+v", d.State)
	}
	d.Undo()
	if noIDs(d.Text()) != sample {
		t.Error(d.Text())
	}
	// A change meanwhile wins.
	tick = true
	c.compile()
	(<-posts)()
	if noIDs(c.Text()) != "- changed meanwhile\n" || !c.forced || c.Error != "" {
		t.Error(c.Text(), c.forced, c.Error)
	}
	// An answer without a list: again at once, then later, and the user hears of the third.
	tick, answer, c.forced = false, "Sorry.", false
	for n := 1; n <= badAnswers; n++ {
		c.compile()
		(<-posts)()
		if (c.Error != "") != (n == badAnswers) || c.forced != (n == 1) || c.retryAt.IsZero() != (n == 1) || noIDs(c.Text()) != "- changed meanwhile\n" {
			t.Errorf("bad answer %d: %q %v %v", n, c.Error, c.forced, c.retryAt)
		}
	}
	// While the other app runs, nothing is compiled.
	c.Other = func() bool { return true }
	c.retryAt, c.pokedAt = time.Time{}, time.Now().Add(-time.Hour)
	c.Refresh()
	c.Look()
	if c.Busy() {
		t.Error("busy while paused")
	}
}

func TestShownThere(t *testing.T) {
	c := &Config{PausedState: filepath.Join(t.TempDir(), "state.json")}
	for text, want := range map[string]bool{"": true, `{"windows":[{"todo":true},{}]}`: true, `{"windows":[{"jira":true}]}`: false, `{"windows":[]}`: false} {
		if err := os.WriteFile(c.PausedState, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if c.ShownThere() != want {
			t.Error(text)
		}
	}
}

func TestFiles(t *testing.T) {
	for in, want := range map[string][2]string{
		"/a/todo.md":        {"/a/todo.md", "/a/todo-claude.md"},
		"/a/todo-claude.md": {"/a/todo.md", "/a/todo-claude.md"},
		"/a.b/todo":         {"/a.b/todo", "/a.b/todo-claude"},
	} {
		if s, c := Files(in); s != want[0] || c != want[1] {
			t.Error(in, s, c)
		}
	}
}

func TestSetFile(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	write := func(text string) { claude.WriteFile(configFile(), []byte(text), 0o600) }
	write(`{"target":"/w/a-claude.md","source":"/w/a.md","gitlab":true,"paused_by":"x.y","import":"/i"}`)
	if c := LoadConfig(); c.PausedBy != "x.y" || c.Import != "/i" {
		t.Fatalf("%+v", c)
	}
	if err := SetFile("/w/b.md"); err != nil {
		t.Fatal(err)
	}
	if c := LoadConfig(); c.Source != "/w/b.md" || c.Target != "/w/a-claude.md" || !c.GitLab || c.PausedBy != "x.y" || c.Import != "/i" {
		t.Errorf("%+v", c)
	}
	if p := LoadConfig().ForProject("A", "/w", "/w/a.md"); p.PausedBy != "x.y" {
		t.Error("two apps would write a project's list")
	}
	if p := LoadConfig().ForProject("C", "/w", "/w/c.md"); p.PausedBy != "" {
		t.Error("nothing else keeps this one")
	}
	SetFile("")
	if c := LoadConfig(); c.Source != "" || c.Target != "/w/a-claude.md" || !c.GitLab {
		t.Errorf("%+v", c)
	}
	write(`{"target": oops`)
	if SetFile("/w/b.md") == nil || read(configFile()) != `{"target": oops` {
		t.Error("a file with a mistake in it was replaced")
	}
}

func TestOwnList(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := claude.WriteFile(filepath.Join(dir(), "state.json"), []byte(`{"compiled_at":5}`), 0o600); err != nil {
		t.Fatal(err)
	}
	app := &Config{Target: "/w/a-claude.md", About: "a cook", Model: "haiku", GitLab: true, OpenTasks: "x"}
	own := app.ForProject("Pies", "/p", "/p/todo.md")
	if c := NewCompiler(own); c.State.Compiled != 0 || own.GitLab || own.OpenTasks != "" || own.Model != "haiku" ||
		!strings.Contains(c.prompt(), `project, "Pies"`) || strings.Contains(c.prompt(), "personal projects") {
		t.Errorf("%+v", own)
	}
	if c := NewCompiler(app); c.State.Compiled != 5 || !strings.Contains(c.prompt(), "personal projects (apps, home)") {
		t.Error("the app's list lost its state")
	}
	if c := NewCompiler(app); c.State.Compiled != 5 {
		t.Error("the second time")
	}
}

func TestChecks(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	cfg := &Config{Target: filepath.Join(t.TempDir(), "x-claude.md")}
	c := NewCompiler(cfg)
	c.Changed, c.After = func() {}, func(time.Duration, func()) {}
	q := Question{ID: "q", Kind: "run", About: "Nodes", Text: "Are they there?", Label: "Check", Prompt: "Look."}
	c.State.Questions = []Question{q}
	c.StartCheck(q, "s1")
	if len(c.State.Questions) != 0 || c.Check("s1").State != "running" || !c.State.Answers[0].Used {
		t.Fatalf("%+v", c.State)
	}
	if d := NewCompiler(cfg); d.Check("s1").State != "failed" {
		t.Error("it ran when the app ended")
	}
	c.SetCheck("s1", "failed", "no")
	c.StartCheck(q, "s2")
	c.SetCheck("s2", "done", "All three are there.")
	if len(c.State.Checks) != 1 || len(c.State.Answers) != 1 || c.pokedAt.IsZero() ||
		!strings.Contains(c.message("", ""), "checked by a session, NEW] Nodes: Are they there? → All three are there.") {
		t.Errorf("%+v %s", c.State, c.message("", ""))
	}
	if d := NewCompiler(cfg); d.Check("s2").Result != "All three are there." {
		t.Error("the result did not stay")
	}
	c.DropCheck("s2")
	if len(c.State.Checks) != 0 || len(c.State.Answers) != 1 {
		t.Errorf("%+v", c.State)
	}
}

func TestShortResult(t *testing.T) {
	for in, want := range map[string]string{
		"Long story.\n\nResult: it is fine.":             "it is fine.",
		"Result: no\n\n**Result:** yes, and\nit is open": "yes, and\nit is open",
		"I looked.\n\nIt is there.":                      "It is there.",
		"The result: many. But":                          "The result: many. But",
	} {
		if got := ShortResult(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestPlainSpaces(t *testing.T) {
	for in, want := range map[string]string{
		"- Shop\n&nbsp;&nbsp;- fix | merged":  "- Shop\n  - fix | merged",
		"- Shop\n &nbsp;+ done":               "- Shop\n  + done",
		"L7 + &nbsp;&nbsp;- a toggle":         "L7 +   - a toggle",
		"- Shop\n  - fix":                     "- Shop\n  - fix",
		"- Shop\n  - show &nbsp;- as a space": "- Shop\n  - show &nbsp;- as a space",
	} {
		if got := plainSpaces(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestOneDash(t *testing.T) {
	for in, want := range map[string]string{
		"L7 + -   - Seasons:":               "L7 +   - Seasons:",
		"L7 = - - fix":                      "L7 = - fix",
		"L7 + - + done":                     "L7 + + done",
		"L7 + - fix - the rest | a - b":     "L7 + - fix - the rest | a - b",
		"L7 x":                              "L7 x",
		"- Shop\n    -   - Seasons:\n  - a": "- Shop\n    - Seasons:\n  - a",
		"- Shop\n  - -5 degrees\n  - b":     "- Shop\n  - -5 degrees\n  - b",
	} {
		if got := oneDash(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	// All the way: the group is in its theme, with its task.
	list, err := applyEdits("- Shop\n  - fix\n", oneDash("L2 + -   - Seasons:\nL2 +     - block"))
	if err == nil {
		list, err = checkFile(list, "", 2)
	}
	if want := "- Shop\n  - fix\n  - Seasons:\n    - block\n"; err != nil || list != want {
		t.Errorf("%v %q", err, list)
	}
}

func TestListWithoutNotes(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	first := LoadConfig()
	if first.Target == "" || first.Source != "" || first.PausedBy != "" {
		t.Fatalf("%+v", first)
	}
	c := quiet(NewCompiler(first))
	c.Add("Buy tea")
	if c.started() {
		t.Error("it would be updated though nobody asked")
	}
	// Notes are read for the same list, and taking them away takes no tasks away.
	if err := SetFile(filepath.Join(dir, "notes.md")); err != nil {
		t.Fatal(err)
	}
	with := quiet(NewCompiler(LoadConfig()))
	if with.Source == "" || !strings.Contains(with.Text(), "Buy tea") || !with.started() {
		t.Errorf("%+v, %q", with.Config, with.Text())
	}
	notes := "- Buy tea"
	with.State.Notes, with.State.NotesFile = &notes, with.Source
	if m := with.message("- Buy milk", with.Text()); !strings.Contains(m, "changes since") {
		t.Error("no changes of the notes")
	}
	with.Source = ""
	if m := with.message("", with.Text()); strings.Contains(m, "changes since") || !strings.Contains(m, "keeps no such list") {
		t.Error("the notes look emptied")
	}
}
