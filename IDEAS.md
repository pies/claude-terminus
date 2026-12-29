# Ideas

Ideas for later, from a comparison with similar apps (Herdr, Paradev, Orca, AgentsRoom, Conductor, crystl) on 2026-12-18. Not planned yet; a planned idea moves to TODO.md. Each says how much it is wanted: **wanted**, **to try** or **later**.

## Session trees

One idea that takes in several. Use it for a while before settling the details.

- **A main session with offshoots, in a tree** (to try). Like tab groups in a browser, but a tree, not a list. An offshoot can become a main session of its own. A tree can be folded, saved and opened again, so there are never a hundred tabs in sight.
- **Split off a side idea** (to try). Start an offshoot from a summary or a copy of the session; it stays open as its own conversation, and the main session goes on. This replaces `/btw`.
- **Sessions that start offshoots** (to try). Terminus MCP tools for a session to start and steer others, for work across repos or a check fanned out over several repos. They go into the same tree.

## Working in a session

- **Prompts sent later** (to try). A slash command that sends a prompt at a time or when the turn ends, such as `/later 9:00 …` or `/after …`. Not `/schedule`: Claude Code has that name.
- **A worktree for each session** (to try). Its own checkout and branch, so parallel sessions in one repo don't change each other's files. Claude Code can already make them; the app would make it one click and clean up. Not the same as a local copy of all company repos for searching, which is also wanted.
- **Diff review with comments** (to try). A special mode: select lines in a session's changes, write a note, and the session gets it; commit, push and the MR from there.

## Remote

- **Servers and clients** (wanted). A server on each of the user's computers runs Claude Code and does the work: it owns the sessions, keeps them going with no window open, and keeps their state (tabs, cards, To Do). Clients only show and drive them: Terminus on the desktop, an app on the phone. A client connects to the servers of all the computers at once, the local one too. The servers sync with each other (projects, To Do, settings, the list of sessions), and a session can move from one computer to another and go on there. A session moves with its worktree (its branch and uncommitted changes). The sync also takes what a session needs to work: worktrees, Claude Code's own files (memories, skills, CLAUDE.md files, settings, agents, commands, plugins, hooks), MCP servers (their settings and the secrets they use) and credentials (Claude logins, tokens), encrypted between the servers. What can't simply be copied is set up by the receiving server, as far as it can: it installs the programs an MCP server or a tool needs, compares the two computers and lists what is missing, and asks for what needs a person (a login in the browser, a key touch) in a client. A Claude session can do the rest.
  - **The security key.** It can stay in the laptop. AWS's temporary credentials work on any computer, and sessions already get theirs from the app's credential address (`AWS_CONTAINER_CREDENTIALS_FULL_URI` with a token), not from the key. A server elsewhere gets an SSH tunnel to the laptop's address, on its own `localhost` (AWS's tools only take plain http from `localhost`). The touch prompt shows in the client the user is at. The laptop must be on when credentials run out (every 12 hours); a second key is the fallback. The other computer needs the company's NetBird VPN too, for whatever only allows company addresses.
  The two ideas below are both this.
- **Sessions on a second machine** (wanted). They look and work exactly like local ones: tabs, cards, To Do. Herdr does it with a headless core that owns the sessions, and the app attaches over SSH.
- **Add a computer through SSH** (wanted). Type `user@host` on the main server, and it does the rest: copies `terminus-server` there, installs it, and links the two. SSH already proves who both are, so no codes to type. It has to pick the right build (Linux or Mac, processor), and Claude Code may have to be installed too.
- **Phone access** (wanted). See an open tab, answer cards and questions, write a prompt. Over SSH for security; Tailscale or a similar private network would make it work safely away from home too.

## Automation

- **Automations and triggers, in Inbox** (wanted). Sessions that start on a schedule or on an event (a failing pipeline, an MR comment, a Sentry issue) and leave a session to review.

## Other agents

- **Agents other than Claude Code** (later). Codex, Gemini and others, and switching agent in a session.
- **Race or compare** (later). One prompt to 2–4 sessions or models, each in its own worktree; compare the changes.
- **Usage for all accounts and agents at once** (later).

## Not wanted

- A browser in the app with a design mode
- Dictation
- A list of the files each session read and wrote
- Saved pane layouts
