# Claude Terminus

A GNOME app, also for the Mac, for [Claude Code](https://claude.com/claude-code) without a terminal: tabs, splits and projects full of conversations. Written in Go with GTK 4 and libadwaita. It runs the `claude` you have installed, with your settings, skills, MCP servers and login.

![A conversation, with the To Do list beside it](docs/conversation.png)

## What it does

- **Conversations**: answers as they come, with tables and coloured diffs. Tool calls fold open. Permission requests, questions and plans are cards that you answer with a click or with 1, 2, 3. While part of an answer shows without your prompt for it, the prompt stays at the top; a click goes back to it.
- **A prompt like the terminal's**: history, Ctrl+R, the line editing keys, `/` commands, `@` files, pasted and dropped pictures, Shift+Tab for the mode, Alt+P for the model, Alt+T for thinking. A click on the ❯ (or `/color`) gives the prompt one of 24 colors, or any other.
- **New tabs start in Claude Code's default mode** (`permissions.defaultMode` in its settings), or in the one set in Preferences. Shift+Tab changes the mode; tabs that come back after a restart keep their own.
- **`!` commands** show their output as it comes, with a line for what they ask. No full-screen programs.
- **Tabs and splits** that come back after a restart. The marks on them say whether Claude works, waits for you or has finished. You get a notification when you are elsewhere; also when the app is closed: click it to open the session, or press Allow. A tab can have an icon: your own, or one that Claude (Haiku) chooses for its title (Set Icon… → Choose Automatically, or for every tab in Preferences). The server keeps the icons, and a session has the same one on every computer. Ctrl+O opens a session, or goes to a tab in any window or project.
- **Projects**: windows with a name, an icon, a folder and a Claude account of their own.
- **Files** named in a conversation open in a tab, at their line. Pictures open over the window, and can move to one of their own.
- **Usage limits** in the header, for the account of the current tab, as Claude Code reports them with each answer.
- **Crashes cost little**: the app starts again with your tabs and unsent prompts. It writes a report that you can check, copy, or open as an issue. Nothing is sent by itself.
- **AWS Vault** (optional): sessions get access to AWS through [aws-vault](https://github.com/ByteNess/aws-vault). Nothing waits for it to start. The app asks for your YubiKey or passphrase in a strip under the header, when Claude needs it and you are there.
- **All of Claude Code's commands**, also those that it only has in a terminal: `/rewind`, `/branch`, `/diff`, `/btw`, `/export` and so on are the app's own, and screens such as `/permissions` open in a terminal. `/help` lists them.
- **To Do** (optional): a tool window with a list that Claude keeps up to date from your own notes, your sessions, and optionally Jira and GitLab.

![Project settings, Preferences, a permission request, usage limits and the project menu](docs/features.png)

All shortcuts are in the main menu (Ctrl+?). Change any of them in Preferences, under Shortcuts. The server keeps them, so paired computers have the same ones.

## Install

What each version brings is in [What's New](CHANGELOG.md).

You need [Claude Code](https://claude.com/claude-code) logged in, and Linux with GTK 4.21 or later and libadwaita 1.9 or later (Ubuntu 26.04, Fedora 44, Arch and newer), or a Mac with Apple Silicon and macOS 14 or later.

### Mac

Get `claude-terminus-macos-arm64.zip` from [Releases](https://github.com/pies/claude-terminus/releases), open it, and move **Claude Terminus** to Applications. GTK and libadwaita are inside the app.

The app is not signed by Apple, so macOS stops it the first time. Open it once, then go to System Settings → Privacy & Security and click **Open Anyway**. Or, in Terminal:

    xattr -dr com.apple.quarantine "/Applications/Claude Terminus.app"

The shortcuts use ⌘ where Linux uses Ctrl, and the app follows the system's dark mode. It gets your `PATH` from your login shell, so it finds `claude` where Terminal does.

### Linux download

Get `claude-terminus-linux-x86_64.tar.gz` (or `aarch64` for ARM) from [Releases](https://github.com/pies/claude-terminus/releases): **latest** is built from every change, and a version such as v1.0.0 stays as it is. Then:

    tar xzf claude-terminus-linux-x86_64.tar.gz
    cd claude-terminus-linux-x86_64
    ./install.sh

The same file works on every distribution that has those GTK and libadwaita versions. Put the folder where it can stay first: the app runs from it. At the first start, it checks for `claude` and the other programs it runs; **Check Setup…** in the main menu does that again.

### Build on Linux

You also need Go 1.27 or later and a C compiler.

    sudo apt install gcc libgtk-4-dev libadwaita-1-dev libgirepository-1.0-dev       # Debian, Ubuntu
    sudo dnf install gcc gtk4-devel libadwaita-devel gobject-introspection-devel      # Fedora
    sudo pacman -S gcc gtk4 libadwaita gobject-introspection                         # Arch

    git clone https://github.com/pies/claude-terminus
    cd claude-terminus
    ./install.sh

This builds the app and adds it to your app grid. The first build compiles the GTK bindings and takes several minutes. On Debian and Ubuntu, `build.sh` can also get the libadwaita and GObject Introspection headers into this folder without root.

The app runs from this folder: if you move or delete it, the launcher stops working. Run `./install.sh` again from the new place.

## Set up

Most settings are in Preferences (Ctrl+,) and in a project's settings.

**AWS Vault** needs a command in Preferences, the one you would put before a program:

    AWS_SESSION_TOKEN_TTL=12h aws-vault exec --prompt ykman my-profile

The app runs `aws-vault export` with the same options and profile. Sessions get an address on this computer to ask for credentials, not the credentials themselves. Your passphrase is kept in memory only. All this runs in the server, so sessions keep their access while the app is closed, and any connected app or computer with a tab of such a session can answer what aws-vault asks (the YubiKey is touched at the computer that runs aws-vault).

**To Do** needs no setup: add tasks, or let sessions add them. Claude updates the list from your sessions after the first **Update Now** (in its ⋮ menu), and New is read by itself after you first refreshed it. If you keep notes of your own, such as `todo.md`, choose the file in Preferences: Claude reads them too, starts by itself, and never changes them. When it offers to check something for you, a session does that in the background, in auto mode, so that it seldom has to ask you for permission. The short result stays in the list until you dismiss it, and **Show Session** opens the session in a tab.

A task can have **subtasks**, its steps: right-click it and choose **Add Subtask…**. Claude keeps yours under their task, and may give a bigger task steps of its own. A task with subtasks shows how many are done ("1/3"); click that to fold them away. Drag a task, or a theme's heading, onto a session (its conversation or its tab) to work on it there: it gets the same message as a double click. The session of a task shows it at its top, with a tick for done and a button that finds it in the list.

The list has at most 8 **themes**, the broad areas of your work, with **groups** in them (and in each other) where there would be more than about 6 tasks in one place. A click on a heading folds it.

A task can be of a **kind**: Reply (someone waits for your answer), To judge (it needs your opinion), To test (only you can test it, as in your car), Waiting, or Later (not counted). Claude sets them, and so can you: right-click the task. **What's Next**, in the list's sort menu, lists the tasks by what they need instead of by theme: first what is urgent or someone waits for. **Not now**, on each task there, puts it back until the next morning.

The list also gets shorter by itself. Sessions test what they build, so that is no task for you. What you were to judge or test is closed as "not tried" after 14 days untouched, and tasks that nothing happened to for a month are shown once a week at most, to keep or drop. Both stay with the closed tasks for 7 days (⋮ → Show Done Tasks), where a click brings them back.

A project can have another file, in its settings. Its list is made from that file and the project's own sessions and memories, without the sources below.

The rest of the app's list is set up in `~/.config/claude-terminus/todo.json`. All of it is optional:

```json
{
 "source": "~/work/todo.md",
 "folder": "~/work",
 "vault": "~/notes",
 "about": "a back-end engineer at a web shop",
 "model": "sonnet",
 "gitlab": true,
 "open_tasks": "assignee = currentUser() AND statusCategory != Done",
 "finished_tasks": "assignee = currentUser() AND status CHANGED AFTER -7d AND statusCategory = Done",
 "not_mine": ["Ready to test"]
}
```

| Setting | |
|---|---|
| `target` | the name of the list, from before it was apart from your notes. Another name is another list |
| `source` | your own notes, which are only read |
| `folder` | where you work: the sessions and memories of this folder count |
| `vault` | a folder with other notes in Markdown |
| `about` | who you are, for Claude |
| `gitlab` | read your merge requests, with `glab` |
| `open_tasks`, `finished_tasks` | Jira queries, read with `twg`, a command-line Jira client (leave them out without one) |
| `not_mine` | Jira statuses that leave you nothing to do |

The open items of your projects' `TODO.md` files are in the list too: those in `folder`, up to two levels below it, and where you had sessions in the last week. They are only read.

**Tool windows**: To Do, New, Agent and Running are tool windows, laid out as in JetBrains' IDEs. Each has a place: the top or bottom half of the left or right side, or the left or right half of the bottom. A place shows one at a time. The bars at the window's edges have an icon for each: a click shows or hides it, and dragging the icon (or the header) to another part of a bar, or onto the panes at the side where it should go, moves it there; a frame shows where. The layout button at the end of a tool window's header (its icon shows the side it is at), or a right-click on its icon, moves it too, or hides it, and its "Show in Header" ticks choose what its header shows; drag a row by ⠿ to change the order. A ⋮ in a tool window has its own options: To Do's (Show Done Tasks, Update Now, Open My Notes, Undo Last Update), New's (what to show). Each window keeps where they are, which show, their sizes, and the agent it showed (if its session is still open).

To Do starts at the left (Ctrl+Shift+K shows and hides it). The list is updated once it was opened, also while it is hidden, by a Claude without any tools. What is in these sources is sent to it.

**New** is the sidebar's lower part: what is new for you in your mail, chat, Jira and the like. Every 15 minutes, or every 5 or 10 at the hours of the week when new things usually come (it counts when they come, by day and hour, in `todo.db`), a Claude session (Haiku) reads them through the MCP servers and claude.ai connectors of the account. It may use only the tools of those servers whose names start with a reading verb (search, read, get, list, …); the others are denied. What it finds is then sorted by a second, short question to Haiku: things about the same matter become one card with a short description, and similar ones in it (messages from one person, Jira events of one kind) become one line. Cards are under Just in, Needs you and Good to know; click one to open it. A card, a line or a single thing can become a task (＋, with who it is from and through what), be starred (it stays on top), or be archived: it goes from the list, but stays in `todo.db` (`feed_archive`), and is not shown again. The line above it says when it last looked, and ↻ looks now. Without such a connector, it says what it is for and how to connect one (claude.ai, Settings → Connectors, or `/mcp`). The number next to New counts the things found since you last clicked it (they show in bold); a click marks them all seen. 🔍 searches it (titles, details, who and where from). New is a tool window of its own, under To Do unless you move it; its 🔔 icon shows or hides it.

**Agents**: a click on "N agents" in a session's bar lists its running agents, and the 👁 button of an Agent call opens one; what it does shows in the Agent tool window (at the right unless moved), updated while it works.

**Running**: every Claude Code session that runs on this computer, as a tree: the computer, the app (Terminus Desktop or Server, Claude Desktop, a terminal or an editor, a background job), the session. The list button in its header shows only the sessions instead, the newest first, each with its computer and app. It shows the memory and CPU each uses together with what it started, and whether it has the credentials of an AWS vault. The arrow before a session shows its processes. ⏸ stops what Claude does now, as Esc does, and ▶ then sends “continue”, also after a restart. The cross closes the session (and its tab), and asks first if it works or runs in another app; its conversation is kept. A session of another app has the cross only. A click goes to its tab, or opens one in the window of its project. “To-do” marks the sessions your to-do list started to look into a task. It is read every three seconds while it shows. (On a Mac, the AWS mark can be missing: macOS hides the environment of some programs.)

**The server**: sessions run in a server, not in the app itself. When the app starts and finds no server running, it asks: **Install and Start** has it run all the time, or **Start for Now** has it end with the app (after a few seconds, so that an update of the app stops nothing). Installed, it starts with the computer, also before anyone logs in (a systemd user service, `terminus-server.service`; for that, your user services keep running while you are logged out). Preferences > Server > **Run all the time** changes it later. On a Mac the app's server always ends with the app. Only your own programs on this computer reach it, by a local socket, unless you turn on **Let other devices connect**. The server also keeps your projects, with their tabs and unsent prompts, so that every app connected to it has the same ones; how a window is split stays the app's own. It keeps To Do and New too: they are updated, and tasks are checked, while the app is closed. What happened meanwhile you are told when you open it.

**Other computers**: use the Claude sessions of another computer on your network. There, in the Preferences, turn on **Let other devices connect**, choose **Pair a Device…** and copy the link. Here, choose **Add a Computer…** in the Preferences and paste it. Its sessions are then in Running, and in Open a Session, which lists and searches those of all computers together (choose one next to the search to see only its own, or to start a session there). A tab of one says which computer it is on. What you do in it shows on both. **Move Session to Computer…** in a tab's menu has the session go on there, or back here: choose the folder there, and it says what stays behind (changes that are not committed or pushed). Only the conversation moves, once Claude is idle; what was here is kept in `~/.local/state/claude-terminus/moved`. Both computers need this version.

**Only the server**: a computer without a screen, or without GTK, needs just `terminus-server`: one file, for any Linux (x86-64, ARM64) or Mac. Get `terminus-server-<system>-<processor>` from [Releases](https://github.com/pies/claude-terminus/releases), or build it with `./build-server.sh`, which needs Go only. Claude Code has to be installed there, and logged in. Then, there, without `sudo`:

    chmod +x terminus-server-linux-x86_64
    ./terminus-server-linux-x86_64 install

This copies it to `~/.local/bin/terminus-server`, starts it now and with the computer (a systemd user service; on a Mac, when you log in), and shows the link to paste in **Add a Computer…**. `install` of a newer file updates it. `terminus-server vault 'aws-vault exec my-profile'` gives its sessions access to AWS. Until it is added to a main server, it has a To Do list of its own: `terminus-server todo` shows and changes it. `terminus-server pair` makes another link; `devices`, `remove`, `status` and `uninstall` do what they say.

After an update (a new file in the place of the program), the server starts again with the new version by itself, once no session has been working for a minute. Sessions stay open and go on with your next message.

**One main server**: make one computer the main one, best one that is always on, and add the others to it only: with **Add a Computer…** there, or `terminus-server add 'LINK'` with the link that `terminus-server pair` shows on each. Then pair every device with the main one: it reaches all the computers through it. The main server passes the connection on, and removing a device from it cuts the device off from all of them. While the main server is off, the sessions on the others go on, but can't be reached through it. `terminus-server computers` lists them, and `forget NAME` removes one.

**Connecting a computer without a link**: when the app starts and its server has no main one, it looks for others on the local network and asks: **Connect to** one, or **Run as Its Own Main Server** (Preferences > Server > **Main server** later; in a terminal, `terminus-server install` asks too, and `terminus-server join`). Only servers with **Let other devices connect** on answer, and a firewall has to let port 47821 in for TCP and UDP (`sudo ufw allow 47821`). The main server then shows a notification, or `terminus-server allow`. Type the code that the new computer shows there, and then the code of the main server on the new computer. The codes are made of the keys of both servers, so nothing in between can pass for one of them. From then on, each connection between the two needs those keys.

**What a computer is for**: you choose it on the main server, when you add the computer or with its ⚙ in Preferences (`terminus-server use NAME work`, or `claude`).

- **Only runs Claude** (the default): the main server uses its sessions, and gives it nothing: no To Do, New, AWS access, skills, settings or shortcuts. It can't be paired as a device of the main server. Its Claude login is its own, or yours (see below), and it knows what is said in its own sessions.
- **Work computer**: it gets the To Do list, AWS Vault, and what you turn on under **The Same on All Computers**. What it changes in skills, hooks, settings or memory comes to the main server only after your OK, and Claude checks a task that was written there only after you allow it.
- **Trust what comes from it** ends these two questions. Who takes over such a computer can run programs on the main server.

The main server can do everything on the others, and so can every device paired with it. AWS credentials that a work computer already has go on until they end.

**Your Claude login on computers that only run Claude**: choose **Claude login: Yours** when you add one, or with its ⚙, so that you don't have to log in there. The app asks once for a token, which `claude setup-token` makes (in a terminal: `terminus-server token`, then `terminus-server login NAME mine`, or `own`). Your login itself stays on the main server. The token is good for Claude only, for a year, without the connectors of claude.ai such as mail or Slack. The main server keeps it in a file that only you can read; the other computer has it in memory only, while connected. But who controls that computer can read it there, and use Claude at your cost until it ends: choose this for computers you trust that far.

**Updates of Claude Code**: when a newer one is out, **Update Claude Code** in the header installs it on this computer and on those behind its server; sessions go on with it once Claude is done in them. In a terminal, `terminus-server claude` shows what each has, and `terminus-server claude update` updates them.

AWS Vault is the main server's too: you set it up and unlock it there once, and sessions on all work computers get access to AWS, with the settings of the main server's projects (for the same folders, counted from the home folder). The others get only credentials that end after a while; the keys, the passphrase and the aws-vault command stay on the main server. While that one is off, sessions go on with the credentials they have until those end. If the main server has no aws-vault command, each computer uses its own.

**The Same on All Computers** (Preferences > Server, on the main server) keeps CLAUDE.md, skills, hooks, agents, commands, output styles, rules, plugins, MCP servers, the settings of Claude Code and its memory of your projects the same on the computers you turn it on for. First it shows what would go where. After that, what you change or remove on the main server goes to all, a few seconds later. What you change on another computer waits for your OK on the main server, one by one or with **Take all changes**, and then goes to all; from a trusted computer it comes by itself. If an item was changed on two, neither is touched until you choose. What gets replaced or removed is kept in `~/.local/state/claude-terminus/shared-before`. A skill that is a link stays one, and changes go to the folder it leads to. Memory belongs to a project: the one with the same path from the home folder, or the same git repository in another folder. If a trusted computer and the main server both added to a memory's index (`MEMORY.md`), the two are put together. Plugins and MCP servers go over by name and address only: each computer installs its own, and what needs a login or a key gets it once there. Not shared: logins, `env` and other settings that hold keys or name a program (such as the status line), MCP servers that run on one computer or use its files, and plugins from a local folder. The ⓘ of a computer lists what stays its own. A hook that runs a program from outside `~/.claude/hooks` needs that program on each computer.

There is one To Do list, with New, on the main server. Work computers keep none (one that only runs Claude has its own, as before): their sessions get the Terminus MCP, which works on the main server's list (while that one is off, its tools say so). To Do in the desktop app of such a computer says where the list is. A list it had before stays in its files, and shows again when the main server forgets the computer.

- Closing such a tab leaves the session as it is; **✕** in Running closes it. If the connection is lost, the session goes on there, and the tab catches up later.
- The files stay there: names of files are no links here, and `/memory`, `/login` and what opens a terminal work only on the computer itself. A session you start from here gets the AWS vault that is set there, or the main server's.
- A paired device can do what you can do there, commands too. The connection is encrypted (TLS), and each side knows the other by what they exchanged when they were paired. Only addresses of local networks and VPNs get an answer.
- A firewall has to let the port in: 47821, or the one the Preferences show. With `ufw`: `sudo ufw allow from 192.168.0.0/16 to any port 47821 proto tcp`.

**The Terminus MCP**: each session the app starts gets the `terminus` MCP server (`terminus mcp`), with tools for the To Do list of its project. A session started for a task (from the list) knows that task: it keeps its details current and ticks it when the work is done.

| Tool | |
|---|---|
| `todo_list` | the list: themes, their tasks, each with its ID (`^k3f9`), and who it is from |
| `todo_add` | adds a task, `text` ("title \| details"), under a `theme` (or a group), with its `kind` if it isn't plain work, or a subtask under a `parent` task (its ID); `from` (who asked for it), `via` (Slack, email, a meeting), `link` (to the message) and `priority` (P1–P5) |
| `todo_update` | new `details` or a whole new `text`, and `from`, `via`, `link` and `priority` (`""` takes one away); `id` can be left out for the session's own task |
| `todo_wait` | makes a task wait for a time (`until`, such as `2026-12-16 09:00`) or for something a check finds out (`for`, such as "odyssey-go 1.10.0 on production"), or both, or for another task to be done first (`after`, its ID), or for a reply to an email (`email`: its subject, or a link; the check needs an email tool, such as a Gmail connector); you get a notification when it happens |
| `todo_get` | all about one task: its theme, subitems, where it came from, what it waits for, and its history |
| `todo_done` | ticks a task |

When the app is updated, running sessions get the new tools without a restart. Outside the app, `terminus todo --dir <folder>` reads and changes the list of that folder's project: `list`, `add`, `edit`, `done` (`terminus todo` with no command shows how).

## Where things are

| | |
|---|---|
| `~/.local/state/claude-terminus` | open tabs, settings, the to-do list's state, aws-vault's log |
| `~/.config/claude-terminus` | `todo.json` |
| `~/.claude` | Claude Code's own: sessions, settings, login |
| `~/.local/share/claude-terminus/accounts` | more Claude accounts |
| `~/.cache/claude-terminus` | each account's last reported usage limits |

The tabs' states are on D-Bus (`local.pies.ClaudeTerminus`, `/local/pies/ClaudeTerminus/Status`), for example for a top bar extension (the author's own isn't published).

## When it is slow or big

`terminus debug` asks the running app what it uses memory and CPU for, also while its window is frozen:

| | |
|---|---|
| `terminus debug` | memory, CPU, the latest freezes of the window, and each tab with its number of rows and widgets |
| `terminus debug cpu 10` | where the time goes in the next 10 seconds: do what is slow meanwhile |
| `terminus debug heap` | what Go keeps in memory, by where it was made |
| `terminus debug widgets` | the GTK objects that Go keeps; start the app with `GOTK4_DEBUG=profile-objects` for it |
| `terminus debug stacks` | what all goroutines do now |
| `terminus debug gtk` | what the window's thread does now, in GTK too; needs `gdb` (on a Mac, it uses `sample`) |

The summaries of `cpu`, `heap` and `widgets` need Go. `~/.local/state/claude-terminus/reports/log` has the memory of each hour, and each time the window stood still for more than a tenth of a second (not on a Mac).

`TERMINUS_LEAKS=1 go test ./internal/ui -run TestLeaks -v` opens and closes tabs, tool calls, pictures and the To Do list many times, and fails if memory stays behind. It opens a window, and takes some minutes.

## License

MIT, see [LICENSE](LICENSE).
