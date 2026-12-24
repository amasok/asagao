# The Chrome extension (beside Asana)

While you have Asana open in Chrome, a side panel shows what is only on this computer (the subtasks and conversations of [local-only tasks](local.md), and linked PRs) and what waits for your reply or approval. The extension only calls the asagao on the same computer, and has no Asana token.

![The side panel. On the left, "This page": the local subtasks, conversation and PR of the task that is open. On the right, "Your turn": what awaits a reply, an answer and what awaits approval, oldest first](../images/en/chrome-panel.png)

<sub>The projects, tasks and people in the picture are made up.</sub>

- It is for looking. Nothing can be written from the panel (the one exception is ["Get this task"](#getting-a-task-that-is-not-synced-yet), which reads from Asana, and only when you press it).
- It works in Google Chrome, Chromium and Chrome for Testing (120 or later) on macOS and Linux. It does not work in Incognito windows.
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

### Local

The local projects, their incomplete tasks, and the last 10 local changes. A task you press opens in the panel (the Asana page does not move).

The number of incomplete tasks beside a project counts subtasks too, so it may differ from the number of tasks listed below.

### Your turn

What waits for you, oldest first. The total is on the tab and on the icon too.

| Kind | What to do |
|---|---|
| Awaiting reply ([Awaiting reply](local.md#awaiting-reply)) | "Open" to see it; write the reply in the TUI |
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

Press "Hide" at the top of the panel, when you share your screen for example. The contents, the counts and the number on the icon go from every window. They stay hidden until you press "Show again", even when Chrome is restarted, and asagao is not called meanwhile.

## Settings

Open them from asagao's "Details" in `chrome://extensions`, "Extension options" (or right-click the icon and choose "Options").

- **Whether it is connected**, and asagao's version.
- **Show how much awaits you by the icon**: on by default. asagao is called once a minute to keep it right while the panel is closed. When off, the number goes, and asagao is not called while the panel is closed. The number in the panel stays.
- **The shortcut**: the key it has now, and a button that opens Chrome's settings.

## Update

After you upgrade asagao, open the panel again. When it says "A newer extension is available":

1. Run `asagao chrome install` again (with the `--browser` you installed it with).
2. Press "Reload" in the panel. The panel closes: press the icon to open it again.

The contents are still shown meanwhile.

## Remove

```sh
asagao chrome uninstall   # with the --browser you installed it with
```

Chrome cannot call asagao any more, and the extension's files that asagao wrote are deleted. The extension itself stays: press "Remove" in `chrome://extensions` (until then, the panel says the file could not be accessed). Your local tasks and conversations are not deleted.

When `XDG_DATA_HOME` is not what it was for the install, the earlier folder is not deleted, and a line says where it is.

## Safety

- **The extension is not given your token.** All it gets from asagao is what it shows.
- **Web pages and other extensions cannot call it.** asagao answers this extension only (its ID is `phllaladfgfloaplakgfjpcifjhepdjb`). The extension writes nothing in Asana's pages; all it looks at is the tab's URL, and it can read those of `https://app.asana.com/` only.
- **The extension sends nothing anywhere.** It keeps in Chrome only whether it is hidden, whether to show the number, and the marks of the answers read; and, until Chrome is closed, the counts and the number, outcome and time of what you asked. It keeps no task names or conversations.
- **It only reads.** Apart from "Get this task", it changes neither the local data nor Asana, and asks nothing of Asana or GitHub.

What it cannot guard against:

- **A program that runs as you on this computer can start what the extension calls (`asagao chrome host`) directly.** It can read the local contents, and **it can run "Get this task" without you pressing the button.** By changing the gid it can bring any number of the tasks your login can see onto this computer. A keychain window may appear when you do not expect it, and your Asana API limit may be used up. asagao has no way to check that the button was really pressed.
  - Still, it cannot write or delete in Asana, send the changes that are not sent yet, change the local data, or get the token.
  - Such a program could already run `asagao task show <gid>`, and read the data file. The extension gives it nothing new.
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
