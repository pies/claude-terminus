# Ideas

Ideas for later, from a comparison with similar apps (Herdr, Paradev, Orca, AgentsRoom, Conductor, crystl and others) on 2026-12-18. Not planned yet. When one is planned, it moves to TODO.md.

## Wanted

- **Remote sessions on a second machine.** Sessions that run on another computer and look and work exactly like local ones: same tabs, cards, To Do. The user is getting a second machine for this. Herdr does it with a headless core that owns the sessions, and the app attaches to it over SSH.
- **Phone access.** A view into an open tab: read it, answer permission cards and questions, write a prompt. Security matters, so SSH is probably the way to connect (Herdr's phone app does this, with no relay and no account). Open question: whether it can work from anywhere or only on the home network (Tailscale or a similar private network could make "anywhere" safe).
- **Automations and triggers, as part of New.** Sessions that start by themselves on a schedule or on an event, such as a failing pipeline, a new MR comment or a Sentry issue, and leave a session to review. "Send a failing pipeline or review comment to a session" is the same idea.

## To try

- **A worktree for each session.** A session gets its own checkout and branch of the repo, so sessions that work in parallel in one repo don't change each other's files. Claude Code can already make worktrees itself. This is separate from the user's other wish: a local copy of all the company's repos, for quick searching and reading.
- **Diff review with comments**, as a special mode. Select lines in a session's changes, write a note, and the session gets it. Commit, push and the MR from there. Unclear how it fits into the app; the user is happy to test it.

## Maybe later

- **Race or compare:** the same prompt to 2–4 sessions or models, each in its own worktree, then compare the changes.
- **Other agents than Claude Code** (Codex, Gemini and others), and switching to another agent in a session.

## Not discussed yet

- Usage and reset times for all accounts at once
- Jump to any session or tab in any project
- Ask on the side: a read-only copy of the session answers while it works (like `/btw`, in a panel)
- Dictation into the prompt
- Prompts that are sent at a time, or when the session finishes
- Which files each session read and wrote
- Saved pane and tab layouts
- Hand over: continue in a new session with a summary when the context is long
- MCP tools for sessions to start and steer other tabs

## Not wanted

- A browser in the app, with a design mode that sends a clicked element to the session
