# What's New

## 1.2.4

- Sessions open faster, above all after a restart: the window no longer stands still for a second or more for each. The history is read in the background, pictures show a moment later, and the end of a long conversation shows first, with the rest coming in above it.
- Sending a prompt is instant again. The To Do list was drawn anew each time any session started or finished a turn, and when you went to another tab: most of a second with many tasks. Now only the task's dot or highlight changes.
- `terminus debug` shows what the running app uses memory and CPU for: `status` (also the tabs with their size, and when the window froze), `cpu`, `heap`, `widgets`, `stacks` and `gtk`. It answers while the window is frozen, too. The log notes each time the window stands still for more than a quarter of a second, and what it was doing (not on a Mac).
- Much less memory in long runs (it could reach 4 GB in days). Each redraw of To Do kept the old rows, about 1 MB with 70 tasks; closed tabs, tool calls and pictures were kept too, and each picture in a conversation was held at full size for its thumbnail. All of that is freed now, and free memory goes back to the system. The log has the app's memory once an hour.
- Going to a tab with a long conversation is fast again: with 1,700 messages it took half a second to a second, now about 50 ms. A tab shows the latest 150 to 200 messages; "Show earlier messages" at the top brings back more, and Ctrl+F searches all of them.
- Tool windows: the places to move one to have clearer names ("Right Sidebar, Lower" and "Bottom Panel, Right" were "Right Bottom" and "Bottom Right"), and a small picture of each.
- New is for catching up now, not a list of events. What is about the same thing is one card, whatever it came through: a short description of where it stands, who it is from, and how many are new. Open a card to see the things themselves; several messages from one person, or similar Jira events, are one line there (×3), which opens too. Cards are under Just in, Needs you and Good to know. ☆, ＋ and Archive work on a whole card, on a line, or on one thing. Claude (Haiku) sorts them after each look that finds something.
- To Do: less room between the themes, so more fits.
- When Claude Code was updated outside the app (it also does that by itself), the header says "Claude Code was updated" while sessions still run the old version. A click reloads those: at once if they are idle, else once Claude is done in them.
- When a newer Claude Code is out, a notice says so and "Update Claude Code" shows in the header: it runs `claude update`, then reloads the sessions Claude Code runs in, so they use the new version: at once if they are idle, else once Claude is done in them. New models, such as Opus 5.6 and Sonnet 5.6, are in the model menu once Claude Code knows them. It looks at start and every 6 hours, on the channel set in Claude Code (`autoUpdatesChannel`).
- Mac: typing that comes very fast, as from tools that type for you, no longer comes out garbled ("/color" was "/cccoo"). Our GTK is patched: keys sent within one millisecond were each taken for the first of them.
- Alt+P opens the model menu and Alt+T turns thinking off or on, as in Claude Code. With thinking off, the bar says "No thinking"; click it to turn thinking on again. Opus 5.5, Fable 5.2, Sonnet 5.5 and Haiku 5.5 always think, so on them Alt+T only says so.
- After a model switch, the bar shows the new model at once, not the old one until Claude's next answer.
- Ctrl+F searches in the conversation or file, or in To Do when the focus is there (Ctrl+Shift+F still does). In the prompt, the Right arrow moves a character on.
- Ctrl+W closes the tab (Ctrl+Shift+W still does), or a picture or dialog that is open over the window. In the prompt, Alt+Backspace deletes a word. (On a Mac, ⌘W, as before.)
- Ctrl+Shift+R or F5 reloads the session. While Claude works, it waits until Claude is done; press it again to stop Claude and reload now. Split Right, which had Ctrl+Shift+R, is on Ctrl+\\ now.
- To Do: Not now, on each task in What's Next, puts it back until tomorrow morning, or until what it waits for happens. It goes to a folded section further down, where Now takes it up again.
- To Do: a Default order: the themes from A to Z, the tasks in them in the order they came. It replaces Newest as the order lists start with; Newest is still in the menu.
- To Do: a task's session shows the task at its top: a tick for done, its title, theme and details as they are in the list now, and a button that opens To Do at it (unfolding what hides it, and lighting it up).
- To Do: at most 8 themes, with groups of tasks in them. A theme that gets long is no longer split into more themes: its tasks go into groups, which can hold groups too. The first update after this sorts out the whole list (⋮ → Undo Last Update goes back).
- To Do: tasks have kinds: Reply, To judge, To test, Waiting and Later. Claude sets them; right-click a task to change one. Tasks for later aren't counted.
- To Do: What's Next, in the sort menu, lists the tasks by what they need instead of by theme.
- To Do: fewer tasks. "Does it work" checks are for the sessions that build things, not for you; follow-ups go into the details of their task. What you were to judge or test is closed as "not tried" after 14 days untouched, and tasks untouched for a month are shown to keep or drop.
- Open a Session is on Ctrl+O now (it was Ctrl+Shift+O), and it also finds open tabs: sessions and files, in all windows and projects, closed projects too. Choosing one goes to its tab, and opens its project if that is closed. The tabs used last are listed before you search; what fits the search best is on top.
- Lists with a search: Enter right after typing takes what you typed, not what was on top before.
- To Do: an update no longer fails with "a line that isn't an item" when Claude indents tasks with `&nbsp;` or other hard spaces.
- Tabs: Claude (Haiku) can choose a tab's icon to fit its title, as in Claude Terminal. Set Icon… → Choose Automatically does it for one tab, and again after /clear. Preferences → Icons for tabs does it for every tab without an icon (off by default).
- Sessions: when part of an answer shows and your prompt for it doesn't, the prompt is at the top of the session, one line. Click it to go to it.
- To Do: a closed task you reopen tells Claude its old theme, so it goes back there.
- New: with every source off, it says to turn one on in ⋮ (it said ⚙, which is gone).
- To Do: drag a task (with its subtasks) or a theme's heading (with its tasks) onto a session, anywhere on its conversation or on its tab, to work on it there. That session gets the same message as a double click, and the task is linked to it.
- To Do: subtasks. Right-click a task and choose "Add Subtask…". A task with subtasks shows how many are done ("1/3"); click it to fold them. Subtasks keep their order whatever the sort. Claude keeps the ones you add under their task, and the Terminus MCP's `todo_add` (and `terminus todo add --parent ID`) can add them too.
- Tool windows: in "Show in Header", drag a row by its ⠿ handle to change the order of the header. Each window keeps the order. To Do's name can be moved among its buttons too.
- To Do New: the search works as To Do's. It is a field in the header when there is room, and a 🔍 button with the field in a pop-up when New is narrow. It no longer opens a row of its own.
- To Do: when the pane is narrow, the search is a 🔍 button in the header, with the field in a pop-up (Ctrl+F opens it). When there is room, it is a field in the header. It no longer takes a row of its own.
- Tool windows: the layout menu has "Show in Header", with a tickbox for each thing in the header. To Do: name, themes, add, sort, search, options. New: name, count, look now, archive all, search, options. Each window keeps what you hide.
- Tool windows: the header's search field is a little shorter, and its buttons are the same height as the search field.
- To Do: the themes button shows or hides the list of themes at the left of the list. The list no longer comes and goes with the pane's width, and it is kept with the list's view. Pointing at the button for a second, while that list is hidden, shows the themes in a pop-up: click one to go there.
- To Do: Open | All moved from the header to the ⋮ menu, as "Show Done Tasks". The layout button of tool windows is less dimmed.
- Tool windows: one header row with the name and the buttons. To Do's buttons (themes, add, sort, Open/All, search, ⋮) moved up beside its name. The layout button is dimmed until you point at it.
- Tool windows: the header's menu is only about layout (Move to …, Hide). Its icon now shows where the window is: left, right or bottom. Each window's own options are in its ⋮: To Do's (Update Now, Open My Notes, Undo Last Update) are in its bar again, and New's ⚙ is now a ⋮.
- Tool windows: the — (hide) button in their headers is gone. The icon in the edge bar and Hide in the ⋮ menu do the same.
- Tool windows: a side's width (and the split between its halves) is kept again. It used to be cut to fit while the window was still opening, and the cut width was saved as if you had chosen it. Now only a drag of a divider is saved, and a kept width waits until the window has room for it. A side saved at the minimum width (220) starts at its default again.
- Tool windows: you can drop a dragged icon or header onto the panes, at the side where the window should go, and a frame shows where it lands. To Do has one ⋮ menu, in its header, with Update Now, Open My Notes and Undo Last Update above Move to. New's status ("Looked at 14:05") moved to a line under its header, so the header has room. The agent you were watching comes back after a restart, if its session is still open.
- Tool windows, as in JetBrains' IDEs. To Do, New and Agent can each go in six places: the top or bottom half of the left or right side, or the left or right half of the bottom. Thin bars at the window's edges have an icon for each. A click shows or hides it, and dragging an icon to another part of a bar moves it. Each tool window has a header with ⋮ (Move to …, Hide) and —, and a right-click on an icon gives the same menu. Each window keeps the places, which tool windows show, and their sizes; the sidebar's old setup carries over. The To Do and 🔔 buttons in the header are replaced by the icons in the bars.
- To Do New: it counts when new things come, by day of the week and hour, and looks more often at the busy hours: every 5 minutes where 2 or more come in an hour, every 10 where one comes every hour or two, else every 15 minutes as before. ⚙ shows the busy hours. The counts start from what the feed and its archive already have.
- To Do: the sessions that check tasks (did the event happen, is the task done) run on Sonnet, not the account's default model. They come often and don't need more.
- To Do New: 🔍 opens a search field over the list. It finds things by title, detail, who and source; Esc closes it.
- To Do New: a thing you archive or add as a task goes from the list at once, without waiting for the next refresh.
- To Do: the To Do and 🔔 (New) buttons are independent. The sidebar shows the list, New, or both, and each window keeps what it shows.
- To Do New: the number next to New counts only what came since you last clicked it, and those things show in bold. A click on it marks them all seen.
- To Do New: with no source connected, it no longer says "Failed: no source to read". It says what it is for and how to connect a source. The 🔔 button next to the To Do button shows or hides it, and the window keeps the setting.
- To Do New: ⚙ says what it shows. It lists the account's connected sources (its MCP servers and claude.ai connectors: Gmail, Slack, Atlassian, Meetings, …) by name, each with a tick, and for Slack (direct messages; mentions and thread replies) and Jira (issues given to you; comments and changes) what in them; then the sources it could read that need a login, and known ones that aren't connected; and a line in your own words. A source that is off isn't read at all. Meetings (recorded meetings) brings meetings with action items for you; Google Calendar, new invitations and moved or cancelled meetings. Slack direct messages now come in: it lists your direct and group conversations and reads the new messages, rather than relying on search. A thing's title is still a link, but no longer orange and underlined, and the count next to New is a small badge.
- Agents: what an agent does shows in a sidebar at the right: its prompt, its tool calls and its texts, from the transcript Claude Code writes for it, updated each second while it works. A click on "2 agents" in the session's bar lists the running ones; one opens there. An Agent call in the conversation has an 👁 button that opens its agent, also once it is done.
- To Do: the sidebar has a second part, **New**, under the list: what is new for you in your mail, Slack, Jira and other such sources. Every 15 minutes a Haiku session reads them through the account's connectors and MCP servers, using only their reading tools. ＋ makes a task of one (with who it is from and through what), ☆ stars it (starred things stay on top, and Archive All leaves them), and the archive button takes it off the list; ↻ looks now. Archived things, and those made tasks, are kept in todo.db (feed_archive) and never come back. Drag the line between the two parts to size them.
- To Do: when the tab that shows is a task's session, the task is highlighted in the list (an accent bar at its left), and the list scrolls to it if it is out of sight.
- To Do: what Claude asks or checks about a task (the orange cards) is no longer at the top of the list but with the task, in one frame with it, the task at its top. Only what is about no task in sight (or in a folded theme) stays at the top, under Needs you.
- Keys as in a browser: **Ctrl+T** starts a new session (it was Ctrl+Shift+T), and **Ctrl+Shift+T** opens the tab closed last again, where it was. It goes back through the last 50 closed tabs, also after a restart; a new session with nothing in it is not kept.
- To Do: **Start a Session for This** shows the task and its field and **Start Session** button in one frame, the task at its top, and scrolls it to the top of the list.
- To Do: fixed a crash when the list was redrawn after a right click on a task's selectable text (such as its from/via line).
- Tabs: **Only Messages** in a tab's menu hides the tool calls, so only your prompts and Claude's answers show. It is kept for each tab; choose it again to see the tool calls.
- To Do: the search is a field in the bar again, in the room that is left; Ctrl+F goes to it. It also finds a task by who it is from and through what (from Marek via Slack). When the sidebar is narrow, Open | All and the search are on a second row under the bar.
- To Do: a task can wait for a reply to an email (its subject, who it went to and when, or a link): **Wait For…** has a field for it, and the Terminus MCP's `todo_wait` takes `email`. A hidden session looks in your mail every half hour, with the claude.ai Gmail connector (its search and read tools are allowed for that check, so it doesn't stop to ask) or another email tool it has, and only reads. Without any, it says it has no email access.
- To Do: tasks and themes can have a priority, P1 (the most urgent) to P5, shown as a coloured chip. Set it in a task's menu, by a right click on a theme's heading, in the Edit dialog, or through the Terminus MCP (`priority`). With any sort, what has a priority comes first, P1 before P2; a theme counts by its own priority, else its most urgent open task's.
- To Do: when the sidebar is too narrow for its list of themes, a button first in its bar shows them in a popover; a click goes to one.
- To Do is a sidebar now, not a tab: the ☑ button in the header (Ctrl+Shift+K) shows and hides it, its ⋮ menu moves it to the left or right and hides it, and you can drag it wider. A window keeps its side, width, and whether it shows. A To Do tab from before opens the sidebar, and a pane that only had that tab doesn't come back empty. Should a pane be left without tabs, it has a Close Pane button.
- To Do: what the app keeps about each task (when it was first seen, when it was last checked, why it is not done) is in the list's database now, not in `state.json`. It moves there by itself.
- To Do: each task has a history: what changed, when, and who did it (you, a session, the list's update, a check). **History…** in its menu shows it, and the Terminus MCP's new `todo_get` gives a session all there is about one task, its history too.
- To Do: **Edit…** in a task's menu changes its title and details, moves it to another theme, and sets who it is from, how it came and the link to it.
- To Do: a task can wait for another task to be done first: **Wait For…** has a list of the open tasks, and the Terminus MCP's `todo_wait` takes `after` (a task's ID). When that task is ticked, you are told, and the waiting task comes up in green.
- To Do: where a task came from can have a link (the Slack message, the email): the Terminus MCP's `link`, and a click on "from … via …" opens it.
- To Do: the update links tasks to their Jira tasks and merge requests. A task with a Jira key gets your MRs whose title or branch has that key, and a task with an MR gets the keys in its title or branch. Claude also matches tasks to Jira tasks and MRs that are clearly about the same work.
- To Do: a session started for a task, or a task sent to a session, is told its ID ("Work on the task ^k3f9 …"), and its subitems' IDs, for the Terminus MCP's tools.
- To Do: a click on a task's "not done" line, or on its ! button, checks again whether it is done (the ! button started a session; a double click on the task still does).
- To Do: a theme clicked in the side list is the one it marks, also near the end of the list, where the page can't bring it to the top (it marked the theme at the top).
- README: the Terminus MCP and its tools.
- To Do: a task can say who it is from and how it came ("from Marek via Slack"): sessions set it with the Terminus MCP's `todo_add` and `todo_update` (`from`, `via`), `todo_list` shows it, and the list shows it under the task.
- Tabs: with split panes, the active pane's selected tab stands on the line under its tab bar, as a real tab, and the line has its colour; all other tabs still float.
- Terminus MCP: when the app is updated, each session's server starts again on the new program and tells Claude its tools changed, so running sessions get new tools (like `todo_wait`) without a restart. `todo_update` now tells sessions to use `todo_wait` when a task waits for something.
- To Do: a task can **wait for an event**: a time ("2026-12-16 09:00", "16.12", "09:00"), or something that happens elsewhere, like "odyssey-go 1.10.0 on prod", or both (checked from that time on). **Wait For…** in the task's menu sets it, and sessions do with the Terminus MCP's new `todo_wait`. The task shows what it waits for; a time is watched by the app, the rest is looked into by a hidden session every half hour (**Check If It Happened** checks now). When it happens you get a notification, and the task shows it, highlighted in green, on top of its theme, until you click its ✕. The event and a "not done" check result each take one short line under the task; hover for the details. **Stop Waiting** takes the event away.
- To Do: a task's Jira tasks and merge requests are in a line under it, after its details, not in a column at its right; the task's text has the whole width.
- To Do: the line at the top shows the Terminus MCP live: how many sessions have it now, and its calls today with the last one ("MCP: 3 sessions, 12 calls today, last changed “Fix totals” 2 min ago"). Hover it for the sessions and the calls.
- To Do: the "Show done" switch is now **Open | All**: the open items only, or the done ones and those closed in the last 7 days too.
- To Do: the bar has ＋ (add a task), the sort and Open | All at the left, and the search and the menu at the right. **Update Now** is in the menu; while the list updates, a spinner shows at the start of the line under the bar. Adding a task is a small button that opens its field in a popover below it. The sort is a dropdown that shows the order chosen (Newest, Oldest, Smallest, Biggest). ＋, the sort and Open | All look alike: small grey buttons. Enter adds the task.
- **The Terminus MCP**: every session the app starts has the app's own MCP server, `terminus`, with tools for the To Do list of its project: `todo_list`, `todo_add` (under a theme), `todo_update` and `todo_done`. They need no permission, and the list shows changes at once. No rules in CLAUDE.md about which list or file to use are needed any more.
- To Do: a session started from a task (or a theme) is that task's session. The session knows its task: Claude is asked to keep its details current as the work moves on and to tick it when it is finished. A double click on the task (or its ▶ or "!") goes back to that session, also after a restart, instead of starting another; the box for details still starts a new one. While its session is open, the task shows a dot: blue while Claude works, yellow when it waits for you, grey otherwise. Click it to go there. A theme's session shows one by its heading. Sessions are told to tick their task as soon as it is finished (a theme's session, each of its tasks). When the session ends a turn without changing its task itself, a quick call (Haiku) gives the task new details from what was said: where it stands and what comes next; and ticks it when what was said shows all of it is finished (not a step of it, nor work waiting for a review or a release).
- **New Session Here** (and its shortcut) starts the session in the project's folder, not in the folder of the tab you are in; without a project, still in that tab's.
- To Do: a task Claude adds after a theme's last task goes in that theme, not under "Other tasks", and each update moves tasks from "Other tasks" into the theme of their project or work.
- To Do: the spinner that takes the update button's place while the list updates is as wide as the button, so the search and the switch next to it no longer move.
- **Reload Session** in a tab's menu (right click) starts Claude again for the session, which goes on where it was, with its settings, MCP servers, skills and CLAUDE.md files read again.
- To Do keeps Claude's list in a database (SQLite) of its own, not in the Markdown file notes-claude.md, so it can keep more about each task later. At the first start the app takes the tasks from the file and renames it to notes-claude.md.imported. You and scripts can change it with `terminus todo` (`list`, `add [--under THEME] TEXT`, `edit ID TEXT`, `done ID`); it picks the list of the project whose folder `--dir` gives (else the current folder). install.sh adds the `terminus` command next to `claude-terminus`.
- To Do: tasks and their details start with a capital letter, as a sentence does (names like "iPhone" and file names stay as they are). Claude writes them so too.
- To Do: a task Claude adds between a theme and its tasks without an indent goes in among them; it no longer splits the theme and takes its tasks.
- To Do: tasks without a theme are together under "Other tasks", sorted like a theme.
- To Do: a theme's heading takes one line at most; a longer one ends in "…", with all of it on hover. Claude names themes in at most 3 words, and shortens the longer ones there are.
- To Do: double-click a task to start a session for it at once, without the box for details; the "!" of a task a check found not done does the same. Double-click a theme's heading to start one session for all its tasks. The session is asked "What should I do next?" ("…first?" for a theme).
- After you switch to another project with the selector at the top left, the window you left keeps its focus where it was (in the prompt), not on the selector.
- A session started from a To Do task opens in another pane of the window, or in a new one next to the list, not over it.
- The app tells GNOME which of its windows is which as soon as a window is on the screen, so the Claude Terminal extension puts it back on its screen after a restart (it opened where the pointer was).
- To Do checks by itself whether a task is done when it names a Jira task and merge requests. Once its merge requests are merged and its Jira task has moved past you (or left your list), a session finds out, without asking and only by looking, whether the change is on production, works there, and is done in Jira. The task is ticked when it is. One task at a time, each at most once a day; a task that isn't done yet gets a line under it that says why ("Checked 12 Dec, not done: …"). A check shows as a card only while it runs or when it needs you. **Check If It's Done** in a task's menu (right click) runs that check on it now, in the background, for any task that names a Jira task or an MR. The ▶ button of such a task does the same; other tasks have none (the menu still starts a session for any task). While a check runs, a spinner takes its place; when it found the task not done, a "!" that starts a session for it, told what the check found.
- A new or short conversation starts at the bottom, by the prompt, as in a chat, not at the top.

## 1.2.3

- To Do has a sort button next to the search: newest first (the default), oldest first, or the themes with the fewest or the most tasks first. Claude no longer ranks the themes at each update, which makes updates a bit quicker.
- To Do: each line of Claude's list ends with a short ID (" ^k3f9", an Obsidian block ID), so the app knows a task while its text changes. The app adds them, also to lines other sessions write, and the tab doesn't show them.
- To Do updates are quicker: Claude sends only what changes in the list, by line, not the whole list again (it still can, when most of it changes).
- To Do: every task has a short title, with its details smaller and dimmer under it (two lines; all of them on hover). Claude writes new tasks this way, and gives the long ones there are a title in calls of their own after an update, a batch at a time.
- Web addresses in your messages are links.
- Text is drawn as the desktop's font settings say, hinting included. Thin strokes no longer fall between pixels, where a "=" looked like a long dash.
- **/mcp** lists the MCP servers with their state (connected, needs you to log in, failed) and tools. Click one to log in to it in the browser, connect it again, or turn it off or on.
- Your messages in the conversation show `*bold*`, `_italic_` and `` `code` `` as a chat does, without the marks. The prompt you type in shows them as plain text again.

## 1.2.2

- A selected prompt of yours no longer stays selected after a click (GTK 4.22 kept the highlight in the prompt's text).
- The Ninozaur project icon is no longer striped in the header (GTK 4.22 draws its pixels with seams between them).
- **Ctrl+Shift+V** in the prompt pastes the text as it is: all of a long one, not a "[Pasted text]" in its place, and never a picture.
- Up and Down in the prompt go through this session's prompts only. **Ctrl+R** searches the whole project's, with this session's on top.

## 1.2.1

- Text in the conversation can be selected across paragraphs, lists, code, tables and messages, yours and Claude's: drag from one into the next, and all of it is copied, with empty lines between the paragraphs. A click anywhere ends the selection.
- After a restart, the window you used last is on top again.
- Code blocks, command output and files in their tab stay lined up when they have characters the font lacks, such as "→" in Ubuntu Sans Mono: each one takes one character's width (two for wide ones, as in a terminal).
- To Do: a session that looks something up for a question starts in the mode new tabs start in (Preferences' **Default permission mode**), not in plan mode. It is still told to only look and report.
- A small "Copied to clipboard" note shows for a second whenever something is copied: selected text, `/copy`, a task, a session's ID or a problem report.

## 1.2.0

- The first start of a new version offers its notes. **What's New** in the main menu shows them all.
- To Do: the switch that hides done items is labelled **Show done**. "Add a task" and Search are small, and the one you use takes the room.
- To Do: tasks without a theme no longer have an empty line above them; a thin line sets them apart.
- To Do: themes start with a capital letter, also names written in lowercase ("Vipserv"), but not ones such as "iPhone".
- Claude's messages show the time they came. Work items such as Bash and Read show theirs when you point at them.
- To Do: in a narrow pane, the bar no longer cuts off the right edge of the list.
- The project menu and the prompt's color grid open in line with their button, not partly out of the window.
- Preferences: "Mode of new tabs" is now called **Default permission mode**, with a shorter note above it.
- Closing a window warns as **Restart to Update** does: also about agents, shells and monitors in the background, with what runs kept up to date, and with **Close When Done**.
- Preferences and Project Settings have half the room at their sides.
- Permission requests have a smaller title and smaller text on their buttons.
- Markdown files can be edited: **Edit** in their tab shows the text as it is written, and what you type is saved as you go.

## 1.1.1

- Mac: an open menu in the menu bar no longer makes the app report that it stopped responding.
- Mac: problem reports name the macOS version, not Linux.
- Mac: tooltips and Preferences show the Mac's keys, such as ⇧⌘K, not Ctrl.
- Open a Session says when the only sessions there are already open in tabs, not "No sessions found".
- The To Do key (Ctrl+Shift+K) without a to-do file says so, with a button to Preferences, instead of doing nothing.

## 1.1.0

- **The Mac app**: `claude-terminus-macos-arm64.zip` on Releases, for Apple Silicon and macOS 14 or later, with GTK and libadwaita inside. Shortcuts use ⌘, the menus are in the menu bar, and it follows the system's dark mode. It is not signed by Apple yet: see the README for the first start.
- A `!` command in Claude's text, such as `! git status`, is a link: a click puts it into the prompt. What you had typed is put aside, as with Ctrl+S.
- A desktop notification when Claude is done comes only with a full answer (the ones with an orange dot), and shows its start. Questions and stops still notify.

## 1.0.0

The first release, with builds to download.

### Get it

- Builds for x86-64 and ARM64 on [Releases](https://github.com/pies/claude-terminus/releases): unpack, then run `./install.sh`. They run on any Linux with GTK 4.21 and libadwaita 1.9 or later.
- At the first start the app checks that it has what it needs: `claude`, and also `git` and `xdg-terminal-exec`. **Check Setup…** in the main menu checks again.
- Claude Terminal's projects and accounts come over once, at the first start.

### Sessions

- New tabs start in Claude Code's default mode (`permissions.defaultMode` in its settings). Preferences can set another one.
- `/color` has 24 colors, in a grid that also opens with a click on the ❯. **Custom…** gives any other color.
- The prompt shows `*bold*`, `_underline_` and `` `code` `` as they will look.
- Claude's text comes in paragraph by paragraph.
- A button at the bottom scrolls down, and says when new messages are there.
- Selecting text copies it.
- A click on the text of an opened tool call closes it.
- A click on "1 shell" in the session bar shows what runs.
- Pictures you have not sent yet are kept after a restart.

### Pictures and tables

- Pictures in the conversation are half as big.
- An enlarged picture is as big as the window, less a margin. A click next to it closes it, and Left and Right go to the session's other pictures.
- An enlarged picture from a file is shown again when the file changes.
- Wide tables have a scrollbar below them.

### The app

- **Restart to Update** can wait until what runs is done, and shows what runs.
- Choose the browser for links in Preferences, and per project in Project Settings.
- To-do checks run in the background. Their short result stays in the list until you dismiss it.
