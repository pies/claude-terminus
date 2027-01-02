# What's New

## 2.1.0

- **Groups of tabs.** Drop a tab on the middle of another, or right-click it and choose Group With. The first tab is the title, and a click on it, once it is open, folds the others. Drag it to move them all.
- **New Child Session in a tab's menu.** Works beside the main session, in its own Git worktree and branch. When it's done, it asks the main one to merge. In a child's own menu it is New Sibling Session.
- **Sessions know of each other.** Each is told which others work in the same project, on what, and which files they changed. Two that change the same file at once are warned right away.
- **Side sessions: `/btw` without a question.** Opens a copy of the session in a tab beside it, in one group, while the main one works on. Send to Main puts a summary in the main one's prompt.
- **Continue a `/btw` answer in a tab.** The button below the answer opens a side session that goes on from it.
- **Show Tool Calls in a tab's menu.** It was Only Messages; untick it to hide them.
- **Phone: child and side sessions.** Start them from a session's menu or with `/btw`, go to the main one, ask it to merge, or send it a summary. Groups show in the list, and sessions can be closed.
- **Phone: more of the to-do list.** Answer Claude's questions, see what its checks found, say what a task waits for, move it, and reopen what was done.
- **Phone: notification history.** Under the bell, and a reminder now opens its task.
- **Phone: more commands.** `/rewind`, `/branch`, `/fork`, `/mcp`, `/skills`, `/effort`, `/tasks`, `/copy`, `/resume` and others work there too.
- **Phone: new sessions on another computer.** Choose where it runs in Open a Session.
- **Fix: long sessions opened slowly on the phone.** It got every picture and output the session ever had. Now it gets those of a step when you open it, and switching back is instant.
- **Fix: a tab closed right after it opened could come back.** The server's news of the tab arrived after you had closed it.
- **Fix: no cursor in the prompt after closing a picture.** You can type on right away.
- **Fix: Running missed some of a session's programs.** Those it started detached (`nohup`) or as a service (`systemd-run`) now count too, with their CPU and memory.
- **See when the server waits to update.** A button in the header names the sessions it waits for, and can restart it now.
- **Tabs look like tabs.** The selected one is joined to what it shows, also in a window without splits.

## 2.0.1

- **An app for Android phones.** See your projects, sessions and their progress. Send prompts, `/` and `!` commands, answer questions, and search. Pair it with a QR code; it updates itself from your computer.
- **To Do and Inbox on the phone.** Three tabs at the bottom: Sessions, To-do and Inbox. Tick, add and edit tasks, or start a session for one. Star or archive what is new, or make a task of it.
- **Open closed sessions on the phone.** Open a Session lists those of the project, and its search finds all others. Or start a new one, in any folder you used before.
- **Choose a project at the top of each tab.** On the phone, it applies to Sessions, To-do and Inbox alike. The projects you used last have a button, the rest are under More.
- **Choose what each project's Inbox reads.** In Preferences > Inbox, or the gear in Inbox, from any of your Claude accounts. A new project starts with nothing. Which account does the work for To Do and Inbox is a setting there too.
- **See all your notifications.** The bell in the window's header counts the new ones, and lists what you were told before. Click one to go to its session or task. Closing the list clears the new ones.
- **New is called Inbox now.** It works as before, and keeps its place in the window.
- **Your prompt is at the top only when you scroll up.** At the end of the conversation it no longer covers a line of the answer.
- **Notifications come where you last used a session.** Send a prompt from your phone, and its notifications come there. Use it on the desktop again, and they come back.
- **Scroll up to read a session from its start.** Earlier messages load as you get near them. Before, a long session said “Earlier messages are not shown”.
- **Fix: a reminder's notification stayed for good.** A click on it now shows the task in To Do. It goes away once you have seen or ticked the task, and old ones go when the app starts.
- **Fix: AWS Vault asked again and again.** It asks for your YubiKey once. If you miss it, it waits until you press Try Again, or Unlock Now in the header.
- **Fix: asked for AWS Vault after its sessions were closed.** It now stops with the last session that uses AWS. Programs left running by a closed session no longer make it ask either.
- **Fix: selecting code missed the first characters.** In a code block, the selection started one or two characters to the right of the pointer, and sometimes a line too low.
- **Fix: Inbox kept showing sources you turned off.** What they brought in before now goes too, except what you starred. It comes back when you turn them on.
- **Fix: tabs failed to open while the server restarted.** The app gave up too early, and froze meanwhile. Now it waits, and the sessions go on.
- **Fix: To Do stopped updating over how Claude wrote a line.** It now reads other bullets, spaces and checkboxes as what they mean, and skips what means nothing. If an answer is no use, it asks again.

## 2.0.0

- **The app is called Terminus now.** It was Claude Terminus. The command is `terminus`. Your settings, tabs and accounts come along, and the old command and folders still work.
- **Sessions keep running.** They go on when you close the app, if you have its server installed: the app asks when none is running. Else the server ends with the app.
- **See all running sessions.** The new Running tool window lists them by computer and app, with memory, CPU, AWS vault and processes. Or as a flat list. Pause, continue or close one there.
- **Use the sessions of your other computers.** Pair them in Preferences, on the same network. Their sessions are listed with yours in Running and in Open a Session. Pair with one main server to reach all behind it.
- **Computers find each other.** A new one offers to connect to the main server on your network. You type the code of each on the other, so nobody else can join.
- **Choose what each added computer is for.** A Mini Host only runs sessions, and gets nothing from yours. A Full Host shares To Do, AWS Vault and skills.
- **Log in to Claude once.** Hosts can use your login. They get a token for Claude only, not the login itself.
- **Other computers can't run code on yours.** Changes to skills and hooks made there wait for your OK, and so do checks of tasks written there.
- **Move a session to another computer.** In the tab's menu. The conversation goes on there, in the folder you choose. It tells you which changes are not committed or pushed.
- **One AWS Vault login for all computers.** Unlock it on the main server, and sessions on Full Hosts have access too. Keys and passphrase stay there.
- **The same skills and settings on all computers.** CLAUDE.md, skills, hooks, plugins, MCP servers, settings and memory: turn it on in Preferences > Server, for Full Hosts.
- **To Do and New go on with the app closed.** The main server keeps them up to date. Sessions on your Full Hosts use the same list.
- **To-do checks run in auto mode.** They no longer wait for hours for a permission. None starts by itself while the server waits to restart.
- **The server keeps your projects.** With their tabs and unsent prompts, so that every app you connect shows the same.
- **Notifications come with the app closed too.** Click one to open the session, or press Allow. It goes away once you answer elsewhere.
- **Update Claude Code on all computers at once.** One button for them all, also those without a screen. Or `terminus-server claude update` in a terminal.
- **To Do works without a file.** Just add tasks. A file with your own notes is optional, and you can change or remove it without losing the list.
- **Install only the server on a computer without a screen.** `terminus-server install` sets it up in a terminal and shows the link to pair with.
- **Choose your own shortcuts.** They are in the new tabs of Preferences, and the same on all your paired computers.
- **Fix: a finished answer was shown as “Stopped”.** It showed a second time, in red.
- **Fix: New closed after a restart.** It happened when Agent had the same place.

## 1.3.0

### Highlights

- **To Do, New and Agent are tool windows.** Put each at the left, right or bottom of the window. Icons at the edges show and hide them.
- **Catch up in New.** What came in by mail, Slack, Jira and other sources, sorted by topic, with a short summary of each.
- **Sessions work with your To Do list.** They add tasks, keep them current, and tick them when done.
- **Tasks can wait.** For a time, an event, an email reply or another task. You are told when it happens.
- **Much faster, with far less memory.** Long runs could take 4 GB before.

### Speed

- **Sessions open quickly.** Also after a restart. The latest messages come first.
- **Long conversations are quick to go to.** They show the latest 150 to 200 messages. "Show earlier messages" at the top brings back more.
- **Prompts are sent at once.** They no longer wait for the To Do list to be drawn again.
- **Less waiting elsewhere.** Text size, search, pictures and reloading respond sooner.
- **See what takes time or memory.** Run `terminus debug` in a terminal.

### Sessions and tabs

- **Update Claude Code from the header.** The button shows when a newer version is out. Sessions reload once they are idle.
- **Reload a session.** Ctrl+Shift+R or F5 starts Claude again, and you go on where you were. If Claude is working, it waits; press again to reload now.
- **Open a Session finds open tabs.** Files too, in all projects.
- **Reopen closed tabs.** Ctrl+Shift+T, also after a restart.
- **Show only messages.** Only Messages in a tab's menu hides the tool calls.
- **Your prompt stays in sight.** While you read a long answer, it is at the top. Click it to go to it.
- **Watch an agent work.** Click "2 agents" in the session's bar, or 👁 on an Agent call.
- **Automatic tab icons.** Claude can choose them. Turn it on in Preferences, or for one tab with Set Icon.
- **New sessions start in the project's folder.** Not in that of the tab you are in.

### Shortcuts

- **Ctrl+T: new session**
- **Ctrl+O: open a session**
- **Ctrl+W: close the tab.** Or the picture or dialog that is open.
- **Ctrl+F: search.** In the conversation, file or To Do.
- **Alt+P: model menu**
- **Alt+T: thinking on or off.** For models where it can be turned off.
- **Ctrl+\: split right.** It was Ctrl+Shift+R.
- **Alt+Backspace: delete a word in the prompt**

### To Do

- **What's Next.** A new order, by what each task needs from you. Not now puts a task back until tomorrow.
- **Kinds of tasks.** Reply, To judge, To test, Waiting and Later. Right-click a task to change its kind.
- **Priorities.** P1 to P5. The most urgent come first in any order.
- **Subtasks.** Right-click a task and choose Add Subtask.
- **Groups in themes.** They keep long themes tidy. There are at most 8 themes.
- **Fewer tasks.** Follow-ups go into their task's details, and old tasks are shown to keep or drop.
- **Start a session from a task.** Double-click it, or drag it onto an open session. Themes work too. A dot shows what the session is doing.
- **A session shows its task.** At the top, with its details and a tick for done.
- **Tasks are checked by themselves.** One with a Jira issue and merge requests is ticked when the work is live.
- **Edit and History.** In a task's menu: change it, or see who changed what.
- **Where a task came from.** Who asked for it, through what, with a link. Search finds it too.
- **Your list is in a database now.** The old file comes over by itself. `terminus todo` reads and changes the list from a terminal.

### New

- **One card for each topic.** Under Just in, Needs you and Good to know. Open a card for the messages themselves.
- **Star, archive, or make a task.** For a card, or for anything in it.
- **Choose the sources.** In the ⋮ menu. New only reads them.
- **It learns your busy hours.** It looks every 5 minutes then, else every 10 to 15.

### Tool windows

- **Move them.** Drag the icon or header, or use the layout menu in the header.
- **Choose what the header shows.** And in what order, under Show in Header.
- **Each window keeps its own layout.**

### Fixes

- **Mac: garbled text.** When other tools typed very fast.
- **Windows on the wrong screen after a restart.** With the GNOME extension.
- **The old model's name after a switch.** The bar now changes at once.
- **Enter in a search list.** It takes what you typed, not what was on top before.

## 1.2.3

### To Do

- **Sort To Do.** By newest, oldest, or the size of the themes.
- **Tasks have short titles.** The details are dimmer, under them.
- **Faster To Do updates.** Claude sends only what changes.

### Sessions

- **MCP servers.** `/mcp` lists them with their tools. Click one to log in, connect it again, or turn it off.
- **Links in your messages.** Web addresses can be clicked.
- **Bold, italic and code in your messages.** They show as in a chat.
- **Sharper text.** It follows the desktop's font settings, hinting included.

## 1.2.2

- **Paste as plain text.** Ctrl+Shift+V pastes all of a long text, and never a picture.
- **Prompt history.** Up and Down go through this session's prompts. Ctrl+R searches the whole project's.
- **Fixed: a prompt stayed selected after a click**
- **Fixed: stripes in a pixel-art project icon**

## 1.2.1

- **Select across messages.** Drag from one paragraph, table or message into the next, and all of it is copied.
- **A note when something is copied**
- **The window you used last is on top after a restart**
- **Code stays lined up.** Also with characters the font lacks, such as "→".
- **To Do lookups use your default permission mode.** Not plan mode.

## 1.2.0

### Sessions and files

- **Edit Markdown files.** In their tab. What you type is saved as you go.
- **Message times.** Claude's messages show when they came. Point at a tool call to see its time.
- **Closing a window is safer.** It warns about agents, shells and monitors that still run, and can close when they are done.

### The app

- **What's New.** The first start of a new version offers its notes. They are also in the main menu.
- **Default permission mode.** The new name of "Mode of new tabs" in Preferences.
- **To Do in narrow panes.** The bar fits, and has a Show done switch.
- **Smaller dialogs.** Preferences and permission requests take less room.

## 1.1.1

- **Mac: no false reports.** An open menu no longer counts as the app not responding.
- **Mac: the right keys.** Shortcuts show as ⇧⌘K, not Ctrl.
- **Mac: problem reports name the macOS version**
- **Open a Session says when all sessions are open**
- **To Do without a file says so.** With a button to Preferences.

## 1.1.0

- **The Mac app.** For Apple Silicon and macOS 14 or later. It is not signed by Apple yet: see the README for the first start.
- **Clickable commands.** Click a `!` command in Claude's text to put it into the prompt.
- **Fewer notifications.** Only full answers, questions and stops notify.

## 1.0.0

The first release, with builds to download.

### Get it

- **Builds for x86-64 and ARM64.** On [Releases](https://github.com/pies/claude-terminus/releases): unpack, then run `./install.sh`. They need GTK 4.21 and libadwaita 1.9 or later.
- **Check Setup.** Makes sure the app has what it needs. It also runs at the first start.
- **Coming from Claude Terminal.** Its projects and accounts come over at the first start.

### Sessions

- **Permission mode.** New tabs start in Claude Code's default mode, or the one set in Preferences.
- **Session colors.** `/color` has 24, and Custom… for any other.
- **Formatting in the prompt.** Bold, underline and code show as you type.
- **Selecting text copies it**
- **See what runs.** Click "1 shell" in the session bar.
- **Unsent pictures are kept after a restart**

### Pictures and tables

- **Large pictures.** They fill the window. Left and Right go to the session's other pictures.
- **Pictures from files stay current.** They show again when the file changes.
- **Wide tables have a scrollbar**

### The app

- **Restart to Update can wait.** Until what runs is done.
- **Choose the browser for links.** Also for each project.
- **To-do checks run in the background**
