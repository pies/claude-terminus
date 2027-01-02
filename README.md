# Terminus

A GNOME app, also for the Mac, for [Claude Code](https://claude.com/claude-code) without a terminal: tabs, splits and projects full of conversations. Written in Go with GTK 4 and libadwaita. It runs the `claude` you have installed, with your settings, skills, MCP servers and login.

![A conversation, with Inbox at its left, and To Do and Running at its right](docs/conversation.png)

## What it does

- **Conversations**: answers as they come, with tables and coloured diffs. Tool calls fold open. Permission requests, questions and plans are cards that you answer with a click or with 1, 2, 3. When you scroll up in an answer and your prompt for it is out of sight, the prompt shows at the top; a click goes back to it.
- **A prompt like the terminal's**: history, Ctrl+R, the line editing keys, `/` commands, `@` files, pasted and dropped pictures, Shift+Tab for the mode, Alt+P for the model, Alt+T for thinking. A click on the ❯ (or `/color`) gives the prompt one of 24 colors, or any other.
- **New tabs start in Claude Code's default mode** (`permissions.defaultMode` in its settings), or in the one set in Preferences. Shift+Tab changes the mode; tabs that come back after a restart keep their own.
- **`!` commands** show their output as it comes, with a line for what they ask. No full-screen programs.
- **Tabs and splits** that come back after a restart. The marks on them say whether a session works, waits for you or has finished. You get a notification when you are elsewhere; also when the app is closed: click it to open the session, or press Allow. The **bell** in the header counts what is new and keeps a history of the last 30 days: click a line to go to its session or task. Closing the list clears what was new. Tabs can be in **groups**: drop one on the middle of another, or right-click it and choose Group With. The first tab is the group's title; the others stand lower beside it, without icons. Its arrow folds them, as does a click on it when it is the open tab; dragging it moves them all. Right-click > Group has the colour and the rest. A new session goes after the group, not into it; a file joins the group of the session it was opened from. **New Child Session** in a tab's menu starts one in its folder, in one group with it. A tab can have an icon: your own, or one that Terminus chooses with a small model (Haiku) for its title (Set Icon… → Choose Automatically, or for every tab in Preferences). The server keeps the icons, and a session has the same one on every computer. Ctrl+O opens a session, or goes to a tab in any window or project.
- **Projects**: windows with a name, an icon, a folder and a Claude account of their own.
- **Files** named in a conversation open in a tab, at their line. Pictures open over the window, and can move to one of their own.
- **Usage limits** in the header, for the account of the current tab, as Claude Code reports them with each answer.
- **Crashes cost little**: the app starts again with your tabs and unsent prompts. It writes a report that you can check, copy, or open as an issue. Nothing is sent by itself.
- **AWS Vault** (optional): sessions get access to AWS through [aws-vault](https://github.com/ByteNess/aws-vault). The app asks for your YubiKey or passphrase in a strip under the header, when a session needs it and you are there. It asks once: if you miss it, press Try Again when it suits you.
- **Child sessions**: New Child Session in a tab's menu starts a session beside that one, in one group with it. In a Git repository it gets its own worktree (in `.claude/worktrees`) and branch, from the main session's last commit, so the two can't get in each other's way. When its work is committed, it asks the main session to merge the branch, or you press Ask to Merge in the bar at its top; the main session gets that as a message as soon as it is free. Closing the child removes the worktree and the branch once all of it is merged, with the files there that Git ignores. Work that isn't committed or merged stays. Without a Git repository, a child shares the main session's folder. In a child's menu, **New Sibling Session** starts another one of its main session.
- **Sessions know of each other**: with your message, a session hears which others work in the same project (the same Git repository or folder) or are in one group with it, what you asked them last and which files they changed. So it doesn't take their changes for a stranger's. It hears that again only when something is new, and you don't see it in the conversation. When two work at the same time and change the same file, both are warned at their next step.
- **Side sessions**: `/btw` alone, or Side Session with This History in the tab's menu, opens a copy of the session in a tab beside it, in one group with it, to talk something over while the main one works on. What they share is folded: a button shows it, and one beside "Side session" hides it again. **Send to Main** puts a summary in the main one's prompt, for you to check and send. `/btw` with a question gives a quick answer in place, and **Continue in a Tab** below it goes on from there.
- **All of Claude Code's commands**, also those that it only has in a terminal: `/rewind`, `/branch`, `/diff`, `/btw`, `/export` and so on are the app's own, and screens such as `/permissions` open in a terminal. `/help` lists them.
- **To Do** (optional): a list that Terminus keeps up to date from your sessions and your own notes, and optionally Jira and GitLab. **Inbox** sums up what came in by mail, chat and the like. See [To Do and Inbox](#to-do-and-inbox).
- **Running**: all Claude Code sessions on your computers, in any app, with their memory and CPU. Pause, continue or close them there.
- **Sessions go on without the app**: they run in a server, which can start with the computer.
- **Your other computers**: use their sessions as if they were here, or move one there. Add a computer as a Mini Host, which only runs sessions, or as a Full Host, which shares your To Do list, AWS Vault and skills. See [Other computers](#other-computers).

![A permission request, the project menu, Project Settings, Preferences, the prompt's colors and the usage limits](docs/features.png)

All shortcuts are in the main menu (Ctrl+?). Change any of them in Preferences, under Shortcuts. The server keeps them, so paired computers have the same ones.

## Install

What each version brings is in [What's New](CHANGELOG.md).

You need [Claude Code](https://claude.com/claude-code), logged in, and Linux with GTK 4.21 or later and libadwaita 1.9 or later (Ubuntu 26.04, Fedora 44, Arch and newer), or a Mac with Apple Silicon and macOS 14 or later.

### Mac

Get `terminus-macos-arm64.zip` from [Releases](https://github.com/pies/terminus/releases), open it, and move **Terminus** to Applications. GTK and libadwaita are inside the app.

The app is not signed by Apple, so macOS stops it the first time. Open it once, then go to System Settings → Privacy & Security and click **Open Anyway**. Or, in Terminal:

    xattr -dr com.apple.quarantine "/Applications/Terminus.app"

The shortcuts use ⌘ where Linux uses Ctrl, and the app follows the system's dark mode. It gets your `PATH` from your login shell, so it finds `claude` where Terminal does.

### Linux download

Get `terminus-linux-x86_64.tar.gz` (or `aarch64` for ARM) from [Releases](https://github.com/pies/terminus/releases): **latest** is built from every change, and a version such as v1.0.0 stays as it is. Then:

    tar xzf terminus-linux-x86_64.tar.gz
    cd terminus-linux-x86_64
    ./install.sh

The same file works on every distribution that has those GTK and libadwaita versions. Put the folder where it can stay first: the app runs from it. At the first start, it checks for `claude` and the other programs it runs; **Check Setup…** in the main menu does that again.

### Build on Linux

You also need Go 1.27 or later and a C compiler.

    sudo apt install gcc libgtk-4-dev libadwaita-1-dev libgirepository-1.0-dev       # Debian, Ubuntu
    sudo dnf install gcc gtk4-devel libadwaita-devel gobject-introspection-devel      # Fedora
    sudo pacman -S gcc gtk4 libadwaita gobject-introspection                         # Arch

    git clone https://github.com/pies/terminus
    cd terminus
    ./install.sh

This builds the app, and adds it to your app grid and the command `terminus` to `~/.local/bin`. The first build compiles the GTK bindings and takes several minutes. On Debian and Ubuntu, `build.sh` can also get the libadwaita and GObject Introspection headers into this folder without root.

The app runs from this folder: if you move or delete it, the launcher stops working. Run `./install.sh` again from the new place.

### Coming from Claude Terminus

That was its name before 2.0. Your settings, tabs and accounts come along: their folders get the new name at the first start, with links left in the old places. The old command still works.

## Set up

Most settings are in Preferences (Ctrl+,) and in a project's settings.

**AWS Vault** needs a command in Preferences, the one you would put before a program:

    AWS_SESSION_TOKEN_TTL=12h aws-vault exec --prompt ykman my-profile

The app runs `aws-vault export` with the same options and profile. Sessions get an address on this computer to ask for credentials, not the credentials themselves. Your passphrase is kept in memory only. All this runs in the server, so sessions keep their access while the app is closed, and any connected app or computer with a tab of such a session can answer what aws-vault asks (the YubiKey is touched at the computer that runs aws-vault).

## To Do and Inbox

**To Do** needs no setup: add tasks, or let sessions add them. Terminus updates the list from your sessions after the first **Update Now** (in its ⋮ menu), and Inbox is read by itself after you first refreshed it. If you keep notes of your own, such as `todo.md`, choose the file in Preferences: it reads them too, starts by itself, and never changes them. When it offers to check something for you, a session does that in the background, in auto mode, so that it seldom has to ask you for permission. The short result stays in the list until you dismiss it, and **Show Session** opens the session in a tab.

A task can have **subtasks**, its steps: right-click it and choose **Add Subtask…**. Terminus keeps yours under their task, and may give a bigger task steps of its own. A task with subtasks shows how many are done ("1/3"); click that to fold them away. Drag a task, or a theme's heading, onto a session (its conversation or its tab) to work on it there: it gets the same message as a double click. The session of a task shows it at its top, with a tick for done and a button that finds it in the list.

The list has at most 8 **themes**, the broad areas of your work, with **groups** in them (and in each other) where there would be more than about 6 tasks in one place. A click on a heading folds it.

A task can be of a **kind**: Reply (someone waits for your answer), To judge (it needs your opinion), To test (only you can test it, as in your car), Waiting, or Later (not counted). Terminus sets them, and so can you: right-click the task. **What's Next**, in the list's sort menu, lists the tasks by what they need instead of by theme: first what is urgent or someone waits for. **Not now**, on each task there, puts it back until the next morning.

The list also gets shorter by itself. Sessions test what they build, so that is no task for you. What you were to judge or test is closed as "not tried" after 14 days untouched, and tasks that nothing happened to for a month are shown once a week at most, to keep or drop. Both stay with the closed tasks for 7 days (⋮ → Show Done Tasks), where a click brings them back.

A project can have another file, in its settings. Its list is made from that file and the project's own sessions and memories, without the sources below.

The rest of the app's list is set up in `~/.config/terminus/todo.json`. All of it is optional:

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
| `about` | who you are, so that it knows what matters to you |
| `gitlab` | read your merge requests, with `glab` |
| `open_tasks`, `finished_tasks` | Jira queries, read with `twg`, a command-line Jira client (leave them out without one) |
| `not_mine` | Jira statuses that leave you nothing to do |

The open items of your projects' `TODO.md` files are in the list too: those in `folder`, up to two levels below it, and where you had sessions in the last week. They are only read.

To Do starts at the left (Ctrl+Shift+K shows and hides it). The list is updated once it was opened, also while it is hidden, by a Claude session without any tools. What is in these sources is sent to it.

**Inbox** is what is new for you in your mail, chat, Jira and the like. Every 15 minutes, or every 5 or 10 at the hours of the week when new things usually come (it counts when they come, by day and hour, in `todo.db`), a Claude session (Haiku) reads them through the MCP servers and claude.ai connectors you chose. It may use only the tools of those servers whose names start with a reading verb (search, read, get, list, …); the others are denied. What it finds is then sorted by a second, short question to Haiku: things about the same matter become one card with a short description, and similar ones in it (messages from one person, Jira events of one kind) become one line. Cards are under Just in, Needs you and Good to know; click one to open it. A card, a line or a single thing can become a task (＋, with who it is from and through what), be starred (it stays on top), or be archived: it goes from the list, but stays in `todo.db` (`feed_archive`), and is not shown again. The line above it says when it last looked, and ↻ looks now. Without such a connector, it says what it is for and how to connect one (claude.ai, Settings → Connectors, or `/mcp`). Each list chooses its own sources, in Preferences > Inbox (the gear in Inbox opens it), from all your Claude accounts, whatever account the project's sessions use. A new project's own list reads nothing until you choose; the main list reads everything its account has until you change that. A source is read by a session of the account that is logged in to it, so it counts towards that account's usage. Which account updates To Do, sorts Inbox and checks tasks is a setting of its own there. The number next to Inbox counts the things found since you last clicked it (they show in bold); a click marks them all seen. 🔍 searches it (titles, details, who and where from). Inbox is a tool window of its own, under To Do unless you move it; its icon shows or hides it.

## Tool windows

To Do, Inbox, Agent and Running are laid out as in JetBrains' IDEs. Each has a place: the top or bottom half of the left or right side, or the left or right half of the bottom. A place shows one at a time. The bars at the window's edges have an icon for each: a click shows or hides it, and dragging the icon (or the header) to another part of a bar, or onto the panes at the side where it should go, moves it there; a frame shows where. The layout button at the end of a tool window's header (its icon shows the side it is at), or a right-click on its icon, moves it too, or hides it, and its "Show in Header" ticks choose what its header shows; drag a row by ⠿ to change the order. A ⋮ in a tool window has its own options: To Do's (Show Done Tasks, Update Now, Open My Notes, Undo Last Update). Inbox's gear opens its settings. Each window keeps where they are, which show, their sizes, and the agent it showed (if its session is still open).

**Agent**: a click on "N agents" in a session's bar lists its running agents, and the 👁 button of an Agent call opens one. What it does shows in the Agent tool window, updated while it works.

**Running**: every Claude Code session that runs, as a tree: the computer, the app (Terminus Desktop or Server, Claude Desktop, a terminal or an editor, a background job), the session. The list button in its header shows only the sessions, the newest first. A session's memory and CPU are with the programs it started, also those that it detached (`nohup`) or started with `systemd-run` in its folder; installed services don't count.

- It shows the memory and CPU that each uses together with what it started, and whether it has access to AWS. The arrow before a session shows its processes. (On a Mac, the AWS mark can be missing: macOS hides the environment of some programs.)
- ⏸ stops what it does now, as Esc does, and ▶ then sends "continue", also after a restart. The cross closes the session and its tab, and asks first if it works or runs in another app. Its conversation is kept. A session of another app has the cross only.
- A click goes to its tab, or opens one in the window of its project. "To-do" marks the sessions that your to-do list started to look into a task.

## The server

Sessions run in a server, not in the app itself. It also keeps your projects with their tabs and unsent prompts, To Do and Inbox, and your shortcuts, so that every app connected to it has the same ones. How a window is split stays the app's own.

When the app starts and finds no server running, it asks. **Install and Start** has it run all the time: it starts with the computer, also before anyone logs in (a systemd user service, `terminus-server.service`). **Start for Now** has it end with the app. Preferences > Server > **Run all the time** changes it later. On a Mac, the app's server always ends with the app.

After an update, the server starts again with the new version by itself, once no session has been working for a minute. Sessions stay open and go on with your next message. If that takes long and the server itself has changed, not only the app, **Server Update Waits** in the app's header names the sessions it waits for, and can restart it at once.

Only your own programs on this computer reach it, by a local socket, unless you turn on **Let other devices connect**.

**Updates of Claude Code**: when a newer one is out, **Update Claude Code** in the header installs it on this computer and on its hosts. Sessions go on with it once they are done. In a terminal, `terminus-server claude` shows what each has, and `terminus-server claude update` updates them.

## Other computers

One computer has the **main server**, best one that is always on. The others are its **hosts**. You connect your apps to the main server, and reach the sessions of all hosts through it. While it is off, the sessions on the hosts go on, but can't be reached through it.

### Install a host

A host runs the app, or only the server: `terminus-server` is one file, for any Linux (x86-64, ARM64) or Mac, and needs no screen and no GTK. Get `terminus-server-<system>-<processor>` from [Releases](https://github.com/pies/terminus/releases), or build it with `./build-server.sh`, which needs Go only. Claude Code has to be installed there. Then, there, without `sudo`:

    chmod +x terminus-server-linux-x86_64
    ./terminus-server-linux-x86_64 install

This copies it to `~/.local/bin/terminus-server`, starts it now and with the computer (on a Mac, when you log in), and offers to connect it to a main server. `install` of a newer file updates it.

### Connect it

- **By the network**: the new computer looks for a main server on the local network when its app starts or `terminus-server install` runs, and asks whether to **connect to** it or to **run as its own main server**. (Later: Preferences > Server > **Main server**, or `terminus-server join`.) The main server then shows a notification; without a screen, run `terminus-server allow` there. Type the code that the new computer shows on the main server, and then the code of the main server on the new computer. The codes are made of the keys of both, so nothing in between can pass for one of them.
- **By a link**: on the host, turn on **Let other devices connect**, choose **Pair a Device…** and copy the link, or run `terminus-server pair`. On the main server, choose **Add a Host…** and paste it, or run `terminus-server add 'LINK'`.

To be found, the main server has to have **Let other devices connect** on. The firewalls of both have to let port 47821 in, or the one that the Preferences show: TCP, and UDP for finding each other. With `ufw`: `sudo ufw allow from 192.168.0.0/16 to any port 47821`.

### Mini Host or Full Host

You choose it when you add the computer, or with its ⚙ in Preferences (`terminus-server use NAME mini`, or `full`).

| | Mini Host (the default) | Full Host |
|---|---|---|
| Its sessions can be used from the main server | ✓ | ✓ |
| To Do and Inbox | its own | the main server's |
| AWS Vault | its own | the main server's |
| Skills, hooks, settings, memory | its own | the same, if you turn it on |
| Shortcuts | its own | the same: the last change goes to all |
| Claude login | its own, or yours | its own, or yours |

A Mini Host learns nothing from the main server but what is said in its own sessions, and can't be paired as a device of it.

What a Full Host changes in skills, hooks, settings or memory comes to the main server only after your OK, and a task that was written there is checked only after you allow it. **Trust what comes from it** ends these questions: who takes over such a computer can then run programs on the main server.

The main server can do everything on its hosts, and so can every device paired with it. The connection is encrypted (TLS), and each side has to prove its key. Only addresses of local networks and VPNs get an answer.

### Your Claude login

Choose **Claude login: Yours** for a host, so that you don't have to log in there. The app asks once for a token, which `claude setup-token` makes (in a terminal: `terminus-server token`, then `terminus-server login NAME mine`, or `own`). It is good for Claude only, for a year, without the connectors of claude.ai such as mail or Slack.

Your login itself stays on the main server, which keeps the token in a file that only you can read. The host has it in memory only, while connected. But who controls that computer can read it there, and use Claude at your cost until it ends: choose this for computers that you trust that far.

### AWS Vault

You set it up and unlock it on the main server once, and sessions on all Full Hosts get access to AWS, with the settings of the main server's projects (for the same folders, counted from the home folder). They get only credentials that end after a while; the keys, the passphrase and the aws-vault command stay on the main server. While that one is off, sessions go on with the credentials that they have. If the main server has no aws-vault command, each computer uses its own: `terminus-server vault 'aws-vault exec my-profile'` sets it without the app.

### The same skills and settings

**The Same on All Computers** (Preferences > Server, on the main server) keeps CLAUDE.md, skills, hooks, agents, commands, output styles, rules, plugins, MCP servers, the settings of Claude Code and its memory of your projects the same on the Full Hosts you turn it on for. First it shows what would go where.

- What you change or remove on the main server goes to all, a few seconds later. What you change on a host waits for your OK, one by one or with **Take all changes**, and then goes to all; from a trusted one it comes by itself.
- If an item was changed on two, neither is touched until you choose. What gets replaced or removed is kept in `~/.local/state/terminus/shared-before`.
- Memory belongs to a project: the one with the same path from the home folder, or the same git repository in another folder.
- Plugins and MCP servers go over by name and address only: each computer installs its own, and what needs a login or a key gets it once there.
- Not shared: logins, `env` and other settings that hold keys or name a program (such as the status line), MCP servers that run on one computer or use its files, and plugins from a local folder. The ⓘ of a host lists what stays its own. A hook that runs a program from outside `~/.claude/hooks` needs that program on each computer.

### Use and move their sessions

The sessions of hosts are in Running and in Open a Session, and a tab says which computer it is on. What you do in it shows on both.

- Closing such a tab leaves the session as it is; the cross in Running closes it. If the connection is lost, the session goes on there, and the tab catches up later.
- **Move to > Another Computer…** in a tab's menu has the session go on there, or back here. Choose the folder there; it says what stays behind, such as changes that are not committed or pushed. Only the conversation moves, once the session is idle. What was here is kept in `~/.local/state/terminus/moved`.
- The files stay there: names of files are no links here, and `/memory`, `/login` and what opens a terminal work only on the computer itself.

### In a terminal

| | |
|---|---|
| `terminus-server install`, `uninstall`, `status` | set it up, remove it, or see whether it runs |
| `terminus-server join`, `allow` | connect to a main server; on that one, let a computer in |
| `terminus-server pair`, `devices`, `remove NAME` | a link for another device, and the paired ones |
| `terminus-server add 'LINK'`, `computers`, `forget NAME` | add a host, list them, remove one |
| `terminus-server use NAME mini` or `full` | what kind of host it is |
| `terminus-server token`, `login NAME mine` or `own` | the Claude login that hosts get |
| `terminus-server vault`, `claude`, `todo` | the aws-vault command, Claude Code's version, the To Do list |

## On an Android phone

The app in [`android/`](android) shows your projects and sessions, and what Claude is doing in each. Read a conversation, send prompts with pictures, stop Claude, start a session, and answer its questions and permissions. The menu at the top has the mode, the model, your usage limits and your previous prompts. Pinch a conversation to change its text size. Start a prompt with `/` for a command or `!` for the shell. The search finds open and earlier sessions, or words in a conversation (of a step's output, its start). The same menu starts a child or a side session, and closes this one. In such a session, a bar leads back to the main one: **Ask to Merge** for a child's branch, **Send to Main** for a summary. In the list, the tabs of a group are under its first one. The bell shows what you were told lately. AWS Vault and Preferences stay on the desktop. It needs Android 10.

The tabs at the bottom are Sessions, To-do and Inbox. At the top of each you choose a project, or all: as many of those you used last as fit have a button, and the rest are under **More**. A project without a list of its own shows the main list. Sessions that need you always show. In To-do, tick, add and edit tasks, by area or by what's next. Tap a task for its steps and links, and to start a session for it or open the one it has, to say what it waits for, or to move it. On top are Claude's questions about the list and what sessions looked into, at the end what was done lately. In Inbox, tap a topic to see what is in it. Star it, archive it, or make a task of it. What you have seen there no longer counts as new, on the desktop too. **Open a Session** in Sessions starts one, in a project's folder or another you used before, or opens one that was closed: those of the chosen project, and its search finds all, open ones too. With more computers connected, choose where a new one runs. Updates of the list and Inbox's sources stay on the desktop.

1. Build it and install it over USB: `android/publish.sh --usb`. It needs the Android SDK and Java 21.
2. On the computer: Preferences > Server, turn on **Let other devices connect** and choose **Pair a Device…**.
3. Scan the code with the app. The phone has to be on the same network, or in the same VPN.

With **Notifications** on, in its menu, the app stays connected in the background and tells you when Claude needs you or has finished, in the sessions you last used on the phone. Permissions can be allowed from the notification, once the phone is unlocked. A reminder opens its task.

After a change, run `android/publish.sh`: the phone gets the new version from the paired computer and offers **Update**. No cable is needed. So a session on the phone can improve the app it is shown in.

## The Terminus MCP

Each session that Terminus starts gets the `terminus` MCP server (`terminus mcp`), with tools for the To Do list of its project. A session started for a task (from the list) knows that task: it keeps its details current and ticks it when the work is done.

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
| `~/.local/state/terminus` | open tabs, settings, the to-do list's state, aws-vault's log |
| `~/.config/terminus` | `todo.json` |
| `~/.claude` | Claude Code's own: sessions, settings, login |
| `~/.local/share/terminus/accounts` | more Claude accounts |
| `~/.cache/terminus` | each account's last reported usage limits |

The tabs' states are on D-Bus (`local.pies.Terminus`, `/local/pies/Terminus/Status`), for example for a top bar extension (the author's own isn't published).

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

The summaries of `cpu`, `heap` and `widgets` need Go. `~/.local/state/terminus/reports/log` has the memory of each hour, and each time the window stood still for more than a tenth of a second (not on a Mac).

`TERMINUS_LEAKS=1 go test ./internal/ui -run TestLeaks -v` opens and closes tabs, tool calls, pictures and the To Do list many times, and fails if memory stays behind. It opens a window, and takes some minutes.

## License

MIT, see [LICENSE](LICENSE).
