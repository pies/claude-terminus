# Ideas

Ideas for later, from a comparison with similar apps (Herdr, Paradev, Orca, AgentsRoom, Conductor, crystl and others) on 2026-12-18. Not planned yet. When one is planned, it moves to TODO.md.

## Wanted

- **Remote sessions on a second machine.** Sessions that run on another computer and look and work exactly like local ones: same tabs, cards, To Do. The user is getting a second machine for this. Herdr does it with a headless core that owns the sessions, and the app attaches to it over SSH.
- **Phone access.** A view into an open tab: read it, answer permission cards and questions, write a prompt. Security matters, so SSH is probably the way to connect (Herdr's phone app does this, with no relay and no account). Open question: whether it can work from anywhere or only on the home network (Tailscale or a similar private network could make "anywhere" safe).
- **Automations and triggers, as part of New.** Sessions that start by themselves on a schedule or on an event, such as a failing pipeline, a new MR comment or a Sentry issue, and leave a session to review. "Send a failing pipeline or review comment to a session" is the same idea.

## To try

- **A worktree for each session.** A session gets its own checkout and branch of the repo, so sessions that work in parallel in one repo don't change each other's files. Claude Code can already make worktrees itself. This is separate from the user's other wish: a local copy of all the company's repos, for quick searching and reading.
- **Ask on the side:** a read-only copy of the session answers a question in a panel while the session works (like `/btw`, but it stays open).
- **Tab groups, as in Chrome and Firefox:** name a group of tabs, fold it, save it and open it again later.
- **A better Open a Session window (Ctrl+Shift+O):** it also finds open tabs, in all windows and projects, and goes to them. A better shortcut, such as Ctrl+K.
- **Prompts sent later,** with a slash command: at a time, or when the turn ends. Not `/schedule`: that name is Claude Code's own (cloud scheduled tasks). Something like `/later 9:00 …` or `/after …`.
- **Side sessions instead of `/btw`:** a new session that starts from a summary of the current one, for a side topic, and stays open as its own conversation. The first session goes on as it was.
- **Diff review with comments**, as a special mode. Select lines in a session's changes, write a note, and the session gets it. Commit, push and the MR from there. Unclear how it fits into the app; the user is happy to test it.

## Maybe later

- **Sessions that start and steer other sessions** (Terminus MCP tools), for work across repos or fanning out a check to several repos. The UI must keep this tidy: no hundred tabs. For example, child sessions folded under their parent tab, or shown only in a list until opened.
- **Race or compare:** the same prompt to 2–4 sessions or models, each in its own worktree, then compare the changes.
- **Other agents than Claude Code** (Codex, Gemini and others), and switching to another agent in a session. With them: usage and reset times for all accounts and agents at once.

## Not discussed yet

- None

## Not wanted

- A browser in the app, with a design mode that sends a clicked element to the session
- Dictation into the prompt
- A list of the files each session read and wrote
- Saved pane layouts
