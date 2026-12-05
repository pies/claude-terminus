# Claude Terminus

A GNOME app for [Claude Code](https://claude.com/claude-code) without a terminal: tabs, splits and projects full of conversations. Written in Go with GTK 4 and libadwaita. It runs the `claude` you have installed, with your settings, skills, MCP servers and login.

![A conversation](docs/conversation.png)

## What it does

- **Conversations**: answers as they come, with tables and coloured diffs. Tool calls fold open. Permission requests, questions and plans are cards that you answer with a click or with 1, 2, 3.
- **A prompt like the terminal's**: history, Ctrl+R, the line editing keys, `/` commands, `@` files, pasted and dropped pictures, Shift+Tab for the mode.
- **`!` commands** show their output as it comes, with a line for what they ask. No full-screen programs.
- **Tabs and splits** that come back after a restart. The marks on them say whether Claude works, waits for you or has finished. You get a notification when you are elsewhere.
- **Projects**: windows with a name, an icon, a folder and a Claude account of their own.
- **Files** named in a conversation open in a tab, at their line. Pictures open over the window, and can move to one of their own.
- **Usage limits** in the header, for the account of the current tab.
- **Crashes cost little**: the app starts again with your tabs and unsent prompts. It writes a report that you can check, copy, or open as an issue. Nothing is sent by itself.
- **AWS Vault** (optional): sessions get access to AWS through [aws-vault](https://github.com/ByteNess/aws-vault). Nothing waits for it to start. The app asks for your YubiKey or passphrase in a strip under the header, when Claude needs it and you are there.
- **All of Claude Code's commands**, also those that it only has in a terminal: `/rewind`, `/branch`, `/diff`, `/btw`, `/export` and so on are the app's own, and screens such as `/permissions` open in a terminal. `/help` lists them.
- **To Do** (optional): a list that Claude keeps up to date from your own notes, your sessions, Jira and GitLab.

All shortcuts are in the main menu (Ctrl+?).

## Install

You need Linux with GTK 4 and libadwaita (it is made with 4.22 and 1.9), Go 1.27, a C compiler and `claude`.

    ./install.sh

This builds the app and adds it to your app grid. It runs from this folder. The first build compiles the GTK bindings and takes several minutes. On Ubuntu and Debian, `build.sh` gets the headers into this folder when the development packages aren't installed.

## Set up

Most settings are in Preferences (Ctrl+,) and in a project's settings.

**AWS Vault** needs a command in Preferences, the one you would put before a program:

    AWS_SESSION_TOKEN_TTL=12h aws-vault exec --prompt ykman my-profile

The app runs `aws-vault export` with the same options and profile. Sessions get an address on this computer to ask for credentials, not the credentials themselves. The app keeps your passphrase in memory until you quit.

**To Do** needs a file: choose your own list, such as `todo.md`, in Preferences. It is only read. Claude's version is `todo-claude.md` next to it. When it offers to check something for you, a session does that in the background. The short result stays in the list until you dismiss it, and **Show Session** opens the session in a tab.

A project can have another file, in its settings. Its list is made from that file and the project's own sessions and memories, without the sources below.

The rest of the app's list is set up in `~/.config/claude-terminus/todo.json`. Only `target` is required:

```json
{
 "target": "~/work/todo-claude.md",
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
| `target` | Claude's list, the only one of these files that the app writes |
| `source` | your own list, which is only read |
| `folder` | where you work: the sessions and memories of this folder count |
| `vault` | a folder with other notes in Markdown |
| `about` | who you are, for Claude |
| `gitlab` | read your merge requests, with `glab` |
| `open_tasks`, `finished_tasks` | Jira queries, read with `twg` |
| `not_mine` | Jira statuses that leave you nothing to do |

The open items of your projects' `TODO.md` files are in the list too: those in `folder`, up to two levels below it, and where you had sessions in the last week. They are only read.

The list is updated while its tab is open, by a Claude without any tools. What is in these sources is sent to it.

## Where things are

| | |
|---|---|
| `~/.local/state/claude-terminus` | open tabs, settings, the to-do list's state, aws-vault's log |
| `~/.config/claude-terminus` | `todo.json` |
| `~/.claude` | Claude Code's own: sessions, settings, login |
| `~/.local/share/claude-terminus/accounts` | more Claude accounts (moved from Claude Terminal's folder on the first start; a link stays there) |

The tabs' states are on D-Bus (`local.pies.ClaudeTerminus`, `/local/pies/ClaudeTerminus/Status`), for example for a top bar extension.

## License

MIT
