# The Chrome extension (beside Asana)

While you have Asana open in Chrome, a side panel shows what is only on this computer (the subtasks and conversations of [local-only tasks](local.md), and linked PRs) and what waits for your reply or approval. In the detail of a task, above the list of a project and in the sidebar, a "Local" section shows [inside Asana's page](#inside-asanas-page) too. The extension only calls the asagao on the same computer, and has no Asana token.

![The side panel. On the left, "This page": the local subtasks, conversation and PR of the task that is open. On the right, "Your turn": what awaits a reply, an answer and what awaits approval, oldest first](../images/en/chrome-panel.png)

<sub>The projects, tasks and people in the picture are made up.</sub>

- It is for looking. All it can write is [a comment in the local conversation](#writing-in-the-local-conversation) of the Asana task that is open, and nothing of it is sent to Asana (there is also ["Get this task"](#getting-a-task-that-is-not-synced-yet), which reads from Asana, and only when you press it).
- It works in Google Chrome, Chromium and Chrome for Testing (130 or later) on macOS and Linux. It does not work in Incognito windows.
- It is not in the Chrome Web Store. You load the extension that comes with asagao by hand.

[Install](#install) / [What it shows](#what-it-shows) / [Hide](#hide) / [Settings](#settings) / [Update](#update) / [Remove](#remove) / [Safety](#safety) / [When it does not connect](#when-it-does-not-connect)

## Install

```sh
asagao chrome install                      # Google Chrome
asagao chrome install --browser chromium   # or chrome-for-testing
```

1. Note the folder the command prints after "Extension:" (usually `~/.local/share/asagao/chrome/extension`).
2. Open `chrome://extensions` in Chrome and turn on "Developer mode". Leave it on: the extension stops without it.
3. Choose the folder of step 1 with "Load unpacked". In the macOS dialog, press ⌘⇧G and paste the path.
4. Press asagao's icon in the toolbar: the panel opens. If you do not see the icon, pin it from the puzzle-piece button.

On macOS, ⌃⇧A is set to open it too. No key is set on other systems. Either can be changed in `chrome://extensions/shortcuts`.

- If asagao has not synced yet, go through [Getting started](getting-started.md) first.
- "Errors" in `chrome://extensions` may have a note on `externally_connectable`. It comes with the way other extensions are kept from connecting, and needs nothing done.

## What it shows

### This page

It follows the page that is open.

| Open | Shown |
|---|---|
| An Asana task | Its local subtasks, its local conversation (the newest 10), linked PRs (when you use [GitHub](github.md)) |
| An Asana project | The local tasks placed in it, and the Asana tasks with something local |
| Another page | Nothing. "Local" and "Your turn" still work |

The time since the last sync is at the bottom. Names and the like are as of that sync, and may differ from Asana now.

### Inside Asana's page

When you open the detail of a task in Asana, a "Local" section shows between the subtasks and the comments. You notice that there is something local without opening the panel, and "Write in the panel" lets you [write in the local conversation](#writing-in-the-local-conversation) in the panel.

```
│ Subtasks                                                │ ← Asana
│  ○ The English screen                                   │
│ ┃ ⌂ Local  [Only you see this]      See all in the panel │ ← the extension
│ ┃ ○ Take screenshots of the English screen            AI │
│ ┃ (AI) AI claude  15:01  [Awaiting reply]                │
│ ┃      May I make them all "Sign in"?                    │
│ ┃ [Write in the panel]                                  │
│ Comments                                                │ ← Asana
```

- It lists 5 subtasks, those not done first, and the last 3 of the conversation (oldest first, 6 lines each). Of the rest it says how many ("4 more"), and "See in the panel" opens the panel. Of linked PRs it says how many.
- Pressing a subtask opens that task in the panel. "Write in the panel" below the conversation opens the panel at the task, with the cursor in the box to [write in the local conversation](#writing-in-the-local-conversation).
- **What is in the section is in a frame of the extension, which Asana's page cannot read.** The pink band and "Only you see this" tell it from the comments, which go to Asana. All Asana's side can see is that the frame is there, and how high it is ([Safety](#safety)).
- A task that has nothing local has only one line: "Local  Nothing yet  [Write in the panel]". With "Show one line also when there is nothing local" off in the [settings](#settings), nothing is put there. Nothing is put in a task that is not synced yet, either way.
- It is read again when you move to another page, every minute, and, while the panel is open, when something local changes.
- It follows Asana's light and dark themes.

**The page of a project** has a section above its list (below the toolbar), only when [local tasks are placed](local.md#placing-in-an-asana-project) in that project.

```
│ + Add task                                  Filter  Sort │ ← Asana
│ ┃ ▾ ⌂ Local [Only you see this] 3 local tasks placed in this project  See all in the panel │
│ ┃ ○ Put the texts in a table                Doing · You │
│ ┃ ○ Find where it is too narrow  [Awaiting reply] Doing · AI │
│ ┃ ○ Write the release steps           To do · Unassigned │
│ ▾ Doing                                                  │ ← Asana's list
```

- The first 5 that are not done (in the panel's order), with the section and who has it on the right. Of the rest it says how many ("2 more"). Pressing a line opens that task in the panel.
- The list is that much lower. The `▾` of the heading folds the section to the one line of its heading, and it stays folded in every project (press it again to unfold).
- While a task of the list is open, it goes on showing what is of the project of the list behind it. A page whose URL names no project, such as the inbox or My Tasks, has none.
- What is local on the project's Asana tasks (subtasks, conversations) is not listed here. The panel's "This page" has it.

**The sidebar** has a section below Asana's projects, only when there are local projects.

```
│ Projects              │ ← Asana
│  ■ Website            │
│  ■ Hiring 2027        │
│ ┃ ⌂ Local    Only you │ ← the extension
│ ┃ ▫ Notes          6  │
│ ┃ ▫ Blog drafts    3  │
```

- Up to 8, with the number of tasks not done on the right (subtasks count too). Of the rest it says how many ("2 more"); pressing that opens the panel's "Local".
- Pressing a project opens the panel's "Local" with that project chosen. Asana's page does not move.
- While the sidebar is folded and narrow, the section does not show.

**The counts in the lists** show only when "Show counts in the lists" is turned on in the [settings](#settings) (off by default). In the list view of a project, the row of a task with something local on it has the count after the name.

```
│ ○ Fix the wording of the login screen   ⌂ 4      Hanako Sato   Today │
```

- The number is the incomplete local subtasks plus the comments of the local conversation (up to `99+`). Pointing at the mark says "4 local". Pressing the mark does what pressing the row does.
- **This count is written directly into Asana's page, not in a frame.** Asana's side can see it, which is why it is off by default. Only the number is written: no name and no text.
- At most 100 tasks of one project. It shows in the list view of a project only, not in the board, the calendar, "My tasks" and so on. When Asana's screen was built differently and the rows cannot be told, nothing is shown (the panel does not say so).
- The numbers are read again when you move to another project, when the panel notices that something local changed, and when the screen changes after about a minute. Opening a task within the same project does not read them again.

What is in either section is in a frame of the extension, which Asana's page cannot read. When no place is found for one (Asana's screen was built differently), nothing is put in the page. When it could not be put in the list or the board of a project, the panel says so.

When it does not show:

| The panel says, at the top | What to do |
|---|---|
| "Load the Asana page again to see this inside the page too." | The page was open before the extension was added or loaded again. Load the Asana page again |
| "The section could not be put in this page. Asana's screen seems to have changed. You can see what is in it here." | Asana's screen is built differently, and the place was not found. Nothing is put anywhere it could be mistaken. What it has is in the panel. "Don't show" turns the [setting](#settings) off, and this line goes too |

**An extension that drives the browser cannot work in a tab of Asana that shows any of the sections.** Chrome refuses to let an extension drive a tab that holds a page of another one (the error is `Cannot access a chrome-extension:// URL of different extension`). Your own use of Asana is not affected, nor is an agent that works with Asana through the MCP server or the CLI of asagao. To let an agent drive a tab of Asana, turn off all the sections, of the task, the project and the sidebar, in the [settings](#settings). With one of them left, it is still refused.

### Writing in the local conversation

You can add a comment to the [local conversation](local.md#attaching-to-an-asana-task) of the Asana task that is open, from the panel. It is for replying to an agent's question without going back to the TUI. **It is not sent to Asana.**

```
┃ (AI) AI claude  15:01  [Awaiting reply]                        ┃
┃      May I make the password reset screen "Sign in" too?       ┃
┃ To the local conversation of "Fix the wording of the login"    ┃
┃ ┌──────────────────────────────────────────────────────┐   ┃
┃ │ Yes, make them the same.                             │   ┃
┃ └──────────────────────────────────────────────────────┘   ┃
┃ [Keep locally ⌘⏎] [Cancel]                 Not sent to Asana ┃
```

- Press "+ Write locally" below the conversation in "This page" of the panel, and a box opens. "Write in the panel" in the section inside Asana's page opens the same box (also when the panel is closed or shows something else; what you had begun to write is there again). "Keep locally" or `⌘⏎` (`Ctrl+Enter` outside macOS) keeps it. `Enter` is a new line, `Esc` closes the box (what you wrote stays).
- It is added only to the local conversation on this computer. The writer shows as "Chrome" (`by` is `chrome` in the records). So that you do not take it for Asana's comment box, the name of the task it goes to is above the box.
- Writing takes away [Awaiting reply](local.md#awaiting-reply), and wakes [an agent that waits](agents.md#noticing-the-users-writes).
- A comment is 2,000 characters at most. Characters without a width, such as U+200B, are left out before it is written. You can write 10 a minute and 60 an hour.
- **Edit and delete in the TUI.** What was written from Chrome can be deleted in the TUI but not edited (only the writer can edit). To rewrite, delete and write again.
- You cannot write to a task that is not synced yet (["Get this task"](#getting-a-task-that-is-not-synced-yet) first). Writing in the conversation of a local-only task, and adding subtasks, is done in the TUI.
- **What you have written so far** stays when Asana makes the screen again, and when you look at another task and come back (the newest 5). It goes when you keep it, on "Cancel", on ["Hide"](#hide), after an hour, and when Chrome is closed.
- **The section inside Asana's page has no box to write in.** The page could put something over the section, or make it see-through, and have you write without noticing (Asana itself always lays a clear sheet over the detail). It can put nothing over the panel.

When it could not be kept, what you wrote is still there.

| What it says | What to do |
|---|---|
| "You wrote a lot in a short time. Please wait a little" | The limit on how often. Wait a little |
| "The local conversation is full" | A conversation holds 500 comments. Delete old ones in the TUI |
| "The conversation changed, so nothing was kept. Check it, and press again" | After it was read, a comment written from Chrome was added or deleted (you wrote in another window, deleted in the TUI, and so on). Check the conversation shown again, and press again |
| "The page changed, so nothing was kept" | The tab went to another page before it was kept. Go back to the task: what you wrote is there |
| "A Chrome started by an agent cannot write. Quit Chrome and open it yourself" | The Chrome was started by an agent such as Claude Code ([Safety](#safety)). Quit Chrome and open it yourself |
| "Could not keep it", "Could not check whether it was kept" | asagao did not answer. Press again. If the earlier one was in fact written, the same text does not become two. If it goes on, see the guide at the top of the panel |

### Local

The local projects, their incomplete tasks, and the last 10 local changes. A task you press opens in the panel (the Asana page does not move).

The number of incomplete tasks beside a project counts subtasks too, so it may differ from the number of tasks listed below.

### Your turn

What waits for you, oldest first. The total is on the tab and on the icon too.

| Kind | What to do |
|---|---|
| Awaiting reply ([Awaiting reply](local.md#awaiting-reply)) | "Open" to see it. In an Asana task you can [write the reply](#writing-in-the-local-conversation) right there. Reply to a local-only task in the TUI |
| Answered, returned or expired (what you [asked an agent](agents.md#asking-an-agent-that-is-watching) with `@` in the TUI) | "Read the answer" ("Read why" for one returned or expired), in the panel |
| Awaiting approval, held or failed ([Approve the writes before they are sent](agents.md#approve-the-writes-before-they-are-sent-write-approval)) | Copy the command and run it in a terminal |

- **"Open"** opens the Asana page too, for an Asana task: in the tab you look at when that is Asana, and in a new tab when it is another site.
- **An answer you read** leaves the list and the numbers; read it again under "Answers read" below the list. **The mark is kept in the extension only, so the number of answers in the TUI does not go down until you open them there.** Removing the extension removes the marks too.
- **You cannot approve in the panel.** The command is `asagao web open <id>` when [asagao web](web.md) is on, and `asagao open --approval <id>` (which opens it in the running TUI) when it is not.

### Getting a task that is not synced yet

When the open task is not synced yet, there is "Get this task". It reads that one task (with its subtasks and comments) from Asana with your asagao login, and keeps it on this computer. Nothing is written to Asana. Unless you press it, the extension never asks Asana for anything.

- **The task may be gone after the next full sync**, when it is in no project that is synced ([Sync and offline](sync.md)). The local subtasks and conversations you attached are not deleted, and stay in the panel. You can get the task again.
- The place your login is kept in (the keychain or 1Password) may open a window that asks for permission or a password. **When you stop the getting, by "Hide" or by closing the panel, the macOS password window may stay.** Close it then.
- **`ASANA_TOKEN` and `HTTPS_PROXY` usually do not reach it.** Variables set in your shell are not passed to a Chrome started from the desktop, nor to the asagao it starts. If you log in with `ASANA_TOKEN`, or need a proxy, copy the `asagao task show <gid>` in the panel and run it in a terminal: it gets the same task, and the panel shows it.
- It waits up to 60 seconds to read the login and 10 seconds for Asana. It does not try again by itself.

## Hide

Press "Hide" at the top of the panel, when you share your screen for example. The contents, the counts and the number on the icon go from every window. They stay hidden until you press "Show again", even when Chrome is restarted, and asagao is not called meanwhile. The section inside Asana's pages is taken out of every open tab too.

## Settings

Open them from asagao's "Details" in `chrome://extensions`, "Extension options" (or right-click the icon and choose "Options").

- **Whether it is connected**, and asagao's version.
- **Show how much awaits you by the icon**: on by default. asagao is called once a minute to keep it right while the panel is closed. When off, the number goes, and asagao is not called while the panel is closed. The number in the panel stays.
- **Show in the detail of a task**, **Show in the page of a project**, **Show in the sidebar** ("Inside Asana's pages"): each on by default, and turned off by itself. When off, nothing is put at that place [inside Asana's page](#inside-asanas-page). It goes from the open pages at once.
- **Show one line also when there is nothing local** (under "Show in the detail of a task"): on by default. The detail of a task with nothing local yet also has the one line with ["Write in the panel"](#writing-in-the-local-conversation). When off, only tasks with something local have the section (you can still open the panel and write).
- **Show counts in the lists** ("Inside Asana's pages"): **off** by default. When on, the rows of the list of a project show [how much is local](#inside-asanas-page) on their task. The count is written directly into Asana's page, so Asana's side can see it. No name and no text is shown. When turned off, it goes from the open pages at once.
- **The shortcut**: the key it has now, and a button that opens Chrome's settings.

## Update

After you upgrade asagao, open the panel again. When it says "A newer extension is available":

1. Run `asagao chrome install` again (with the `--browser` you installed it with).
2. Press "Reload" in the panel. The panel closes: press the icon to open it again.

The contents are still shown meanwhile.

After the extension is loaded again, load the open Asana pages again too (until then the section inside the page does not show; the panel says so).

**When you upgrade asagao only, and the extension is the one of before, the panel goes on working** (it says "A newer extension is available"). The sections in the page of a project and in the sidebar show once the extension is updated too. The other way round, a newer extension says that asagao is old: upgrade asagao.

**Coming from an extension that did not have it, a section now shows inside Asana's pages too.** The permission Chrome asks for is the same as before (read and change your data on `app.asana.com`), so it asks nothing new, but the extension does more. Turn it off in the [settings](#settings) if you do not want it. Chrome must be 130 or later.

## Remove

```sh
asagao chrome uninstall   # with the --browser you installed it with
```

Chrome cannot call asagao any more, and the extension's files that asagao wrote are deleted. The extension itself stays: press "Remove" in `chrome://extensions` (until then, the panel says the file could not be accessed). Your local tasks and conversations are not deleted.

When `XDG_DATA_HOME` is not what it was for the install, the earlier folder is not deleted, and a line says where it is.

## Safety

- **The extension is not given your token.** All it gets from asagao is what it shows.
- **Web pages and other extensions cannot call it.** asagao answers this extension only (its ID is `phllaladfgfloaplakgfjpcifjhepdjb`). All the extension reads of Asana's pages is the tab's URL (those of `https://app.asana.com/` only) and how the screen is built, to find the place for the section (whether certain marks are there). It reads no task names or texts.
- **The extension sends nothing anywhere.** It keeps in Chrome only whether it is hidden, the settings (whether to show the number, where to show inside Asana's pages, whether the section of a project is folded), and the marks of the answers read; and, until Chrome is closed, the counts, the number, outcome and time of what you asked, the number of each tab where the section could be put and the name of the place, a number that says something local changed, and where the panel is to go when you press in the section (the window's number, the time, the kind of screen, the number of the local task or project; for "Write in the panel", the URL of the page you pressed it on). It keeps no task names or conversations. The one exception is [what you have written so far](#writing-in-the-local-conversation) (only in memory until Chrome is closed, the newest 5, for an hour at most; Asana's page and the extension's script inside the page cannot read it, and "Hide" removes it).
- **It can write two things only.** "Get this task" (reads one task from Asana and puts it on this computer), and ["Write locally"](#writing-in-the-local-conversation) (adds one comment to the local conversation of the Asana task that is open). Apart from these, it changes neither the local data nor Asana, and asks nothing of Asana or GitHub.
- **"Write locally" sends nothing to Asana.** A comment added that way does not stand for an approval to send either: sending to Asana and approving still take the TUI or [asagao web](web.md). The text written is only what you typed in the box; Asana's page cannot pass a text in. It is written only when the task of the tab's URL and the task the panel showed are the same. **Only the panel can write; the section inside Asana's page cannot.**
- **All it puts in Asana's page is an empty frame (but for the counts in the lists, when you chose them in the settings).** What is local (names, texts, who wrote them, times) shows only in pages of the extension (in the frame and in the panel). The frame is a page of the extension that runs in another process: the scripts of Asana's page cannot read into it. The extension's own script in the page is given nothing of it either, only "where a frame may be", "whether there is something to show" and "how high". What is shown is decided by the extension from the tab's URL, not by what the page says.
  - What Asana's page can see: **that the frame is there, where, and how high** (which tells whether there is something local, and roughly how much; the height stops at 640px and the counts and lines are cut, so nothing finer), and that you pressed in it. **A script of the page can also find out, gid by gid, whether there is something local on a task you have not opened, from whether the frame is there and how high it is** (names and texts cannot be read). How often it tries is not limited. Turn it off in the [settings](#settings) if you mind.
  - The frame can only be put in pages of `app.asana.com`; no other site can load it.
  - Only when "Show counts in the lists" is on, the extension's own script in the page is given the numbers of the tasks of the open project that have something local on them, and how much each, and writes the count into the row. **Asana's page can then see which task has how much that is local.** Names, texts and whether a reply is awaited are not given. It is off by default, and nothing is given while hidden.

What it cannot guard against:

- **A program that runs as you on this computer can start what the extension calls (`asagao chrome host`) directly.** It can read the local contents, and **it can run "Get this task" without you pressing the button.** By changing the gid it can bring any number of the tasks your login can see onto this computer. A keychain window may appear when you do not expect it, and your Asana API limit may be used up. asagao has no way to check that the button was really pressed.
  - In the same way, **it can write in a local conversation as a comment from Chrome (writer `chrome`).** An agent reads that as your reply.
  - Still, it cannot write or delete in Asana, send the changes that are not sent yet, change the local data other than by adding a comment, or get the token.
  - Such a program could already run `asagao task show <gid>`, write a comment with `asagao local comment`, and read the data file. The extension gives it nothing new.
- **An agent that drives Chrome from outside (an extension that operates the browser, the debugging port, operating the screen) can press "Write locally" and write.** It cannot be told from you pressing. From a Chrome the agent started itself, it is refused with "A Chrome started by an agent cannot write", but that is to prevent mix-ups, not a guard (it passes when Chrome is started without the mark). When you leave something important to an agent, do not rely on a reply from Chrome alone: use [approving before sending](agents.md#approve-the-writes-before-they-are-sent-write-approval).
- **Other extensions with a strong permission such as `<all_urls>`, and programs that drive the browser from outside, can read into the frame too.** What it guards against is a script that got into Asana's page.
- The description and comments of a task you get are what other people wrote. Once on this computer, agents that use MCP or the CLI can read them too (as with a task got by `task show`).

## When it does not connect

First run the command that looks for the cause. It changes nothing.

```sh
asagao chrome status   # with the --browser you installed it with
```

| The panel says | What to do |
|---|---|
| The asagao on this computer cannot be reached | Run `asagao chrome install` and press "Try again". If that does not help, see the policies below |
| asagao has not synced yet | Start `asagao` in a terminal and log in. If you use `XDG_DATA_HOME`, run `install` again in a shell that sets it |
| asagao's data is of an earlier version | Start `asagao` once in a terminal |
| This asagao is too old | Upgrade asagao |
| This extension is too old | [Update](#update) |
| asagao's settings file has a mistake | Fix it where `asagao chrome status` says |

### When your company's Chrome does not allow it

A Chrome that your company manages may stop it by policy. Open `chrome://policy` and look for these names. **A policy that is not in the list does not stop it.**

| Policy | Value that stops it | What happens |
|---|---|---|
| `ExtensionInstallBlocklist` | has `*`, or this extension's ID | The extension cannot be loaded. With `*`, an extension loaded by hand is stopped even when its ID is in `ExtensionInstallAllowlist` |
| `ExtensionSettings` | `installation_mode` of `*` or of this extension's ID is `blocked` or `removed`, or `blocked_permissions` has one of this extension's permissions, such as `nativeMessaging` | The extension cannot be loaded |
| `ExtensionDeveloperModeSettings` | `1` | "Developer mode" cannot be turned on (since Chrome 128) |
| `DeveloperToolsAvailability` | `2` | The same. `ExtensionDeveloperModeSettings` decides instead when it is set |
| `NativeMessagingBlocklist` | has `*` or `io.github.amasok.asagao` | The extension loads but cannot call asagao, unless `NativeMessagingAllowlist` has `io.github.amasok.asagao` |
| `NativeMessagingUserLevelHosts` | `false` | The same: what a user installed cannot be called. The panel says the same as when `install` was not run |

If one stops it, ask whoever manages your Chrome, and give them the ID above and the name `io.github.amasok.asagao`. What the values mean is in the [Chrome Enterprise policy list](https://chromeenterprise.google/policies/).
