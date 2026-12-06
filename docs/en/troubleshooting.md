# Troubleshooting

For each symptom, the likely cause and where to read more. Pages marked (Japanese) are in Japanese only.

## Installing and starting

### macOS says the developer cannot be verified

The binary is not signed. The Homebrew cask removes the quarantine attribute when it installs, so it is not stopped. If you installed with `go install` or a release binary, remove the attribute ([Getting started](getting-started.md#1-install)):

```sh
xattr -d com.apple.quarantine "$(command -v asagao)"
```

### After updating asagao, syncs or writes fail

A new version moves the local store to its new format the first time it starts. An MCP server or a TUI that was running before the update is still the old version: restart it ([After updating asagao](sync.md#after-updating-asagao)). To go back to the earlier version, see [Going back to an earlier version after updating](setup.md#going-back-to-an-earlier-version-after-updating).

### Moving from the old name asana-tui

Nothing to move by hand. The settings, the data and the login are taken over under the name `asagao` when it starts ([From the old name asana-tui](setup.md#from-the-old-name-asana-tui)).

## Logging in

### Not logged in, or the token has expired

Check the account you are logged in as and where the token is saved with `asagao auth status`. When the token was revoked or has expired, log in again with `asagao auth login --pat`; the changes not sent yet are then sent as they are ([Log in](getting-started.md#3-log-in)). Without a keychain, see [When there is no keychain](getting-started.md#when-there-is-no-keychain). OAuth, 1Password and the `ASANA_TOKEN` environment variable are in [Setup](setup.md).

### Syncing stopped after logging in with another account

To protect the local data, asagao stops syncing when you log in with a different account than before. To use the new account, clear the local data with `asagao reset` (`space I` in the TUI), then sync. Local-only tasks are not removed ([コマンドのそのほか](../cli.md#そのほか), Japanese).

## Syncing

### Syncing is slow, or a project's tasks do not show

A sync fetches the tasks of only some projects; the others are fetched when you open the project ([A project's tasks are fetched when you open it](sync.md#a-projects-tasks-are-fetched-when-you-open-it)). To find tasks the cache lacks, type words after `/` in the TUI and press `space g`, or use `asagao search <words> --remote` in the CLI; both search Asana too ([Finding tasks the cache lacks](sync.md#finding-tasks-the-cache-lacks)).

### Changes are not sent, or a conflict is shown

Offline changes are queued as "changes not sent yet" (the outbox) and sent on the next sync. When the same thing also changed in Asana, that is a conflict, and you choose which to keep. See them with `!` in the TUI, or `asagao outbox list` in the CLI ([Offline edits](sync.md#offline-edits); [未送信の変更・競合](../tui.md#未送信の変更競合), Japanese).

### Asana refuses a change because of the plan or permissions

Some changes, such as adding an option to a custom field, are refused by Asana depending on the workspace's plan or your permissions. A change that could not be sent stays in the outbox with the reason ([When the plan or permissions do not allow sending](sync.md#when-the-plan-or-permissions-do-not-allow-sending)).

## Local-only tasks

### A local-only task is missing or gone

Local-only tasks are not removed by a sync, a reset, switching accounts or logging out ([Keeping data safe](local.md#keeping-data-safe)). A deleted one can be brought back: press `enter` on its delete line in the TUI's "⌂ 手元の動き" (local activity) ([Deleting and restoring](local.md#deleting-and-restoring)). If one you sent to Asana came back to local, see [Common questions](local.md#common-questions).

## GitHub

### PRs or Projects cannot be fetched

In the TUI, the reason is shown to the right of the "プルリクエスト" (pull requests) heading in the task detail ([What is shown when PRs cannot be fetched](github.md#what-is-shown-when-prs-cannot-be-fetched)). For Projects, see [When Projects cannot be fetched](github.md#when-projects-cannot-be-fetched): permissions, SSO, numbers.

### A mismatch between the PR field and the linked PRs is shown

asagao tells you when the URLs in the task's PR field (a custom field in Asana) and the PRs it linked to the task do not agree ([Mismatch with the PR field](github.md#mismatch-with-the-pr-field)).

## AI agents

### Asking an agent (`space .`, `asagao task ask`) does not work

When it says `[agent] がありません` (there is no `[agent]`), write `command` or `exchange_dir` under `[agent]` in the config file ([Settings](agents.md#settings)). Timeouts and stopping are in [Stopping](agents.md#stopping). The settings are read at startup: restart asagao after changing them.

## Starting over

To rebuild the local cache, run `asagao reset`. It keeps the login and the local-only tasks, and the next `asagao sync` fetches everything again. With changes not sent yet it needs `--force`, and writes them out before removing them ([コマンドのそのほか](../cli.md#そのほか), Japanese).
