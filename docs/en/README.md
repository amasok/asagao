# asagao documentation (English)

These pages are in English. The design documents are in Japanese only, in [docs/README.md](../README.md) (Japanese).

The Japanese pages are the originals; these are translations kept in step with them. The screens and messages are quoted as asagao shows them in English ([Display language](setup.md#display-language)).

## Start here

- [Getting started](getting-started.md): install, log in, the first sync, the TUI, adding asagao to Claude Code

## Ways in

- [TUI](tui.md): the screens, marks and colors, keys (the space menu), quick add, the editor, images, themes and key settings
- [CLI](cli.md): the commands and filters, git integration, calling the API directly. `asagao <command> --help` covers the same in English.
- [asagao web](web.md): approve AI's writes in the browser with a passkey (Touch ID), `web open`, from a dashboard
- [The Chrome extension](chrome.md): a side panel beside Asana with the local tasks and conversations, and what awaits your reply, an answer or your approval. How to install it, hide it, and what to do when your company's Chrome does not allow it

## For AI agents

- [MCP server](mcp.md): the tools and prompts, local-only tasks, the full instructions, permission settings, upload folders, Docker Sandboxes (sbx)
- [Using asagao from AI agents](agents.md): `.asana.json`, `--dry-run`, local-only tasks as working notes, appending to custom fields and confirm tokens, redacting people's names, asking an `[agent]`, the block to paste into CLAUDE.md

## Using asagao

- [Setup](setup.md): OAuth, the config file, environment variables, where data is kept, going back to an earlier version, moving from the old name
- [Sync and offline](sync.md): what is synced and when, offline changes and conflicts, finding tasks the cache lacks
- [Local-only tasks](local.md): projects and tasks never sent to Asana
- [GitHub PRs and Projects](github.md): PR review states, the PR field mismatch, reading and writing GitHub Projects
- [Other features](features.md): custom types, time tracking, templates, saved searches

## When something goes wrong

- [Troubleshooting](troubleshooting.md): symptom, cause, and where to read more

## In Japanese only

- [Design](../design/README.md) (Japanese)
