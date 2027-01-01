# asagao web (approve with a passkey)

When the AI's writes wait for your approval ([Approve the writes before they are sent](agents.md#approve-the-writes-before-they-are-sent-write-approval)), you can approve them in the browser too, besides the TUI. `asagao web` is a small web server that runs only inside this computer, and approving needs a passkey (Touch ID and the like). Nothing is approved unless you touch it.

- It is a human entry point. Agents have no way to approve, register or remove a key (no MCP tool, no agent CLI command).
- It runs on unix (macOS, Linux) only.

## Turn it on

```toml
# ~/.config/asagao/config.toml
[web_approval]
enabled = true   # false by default
```

When any of these is missing, `asagao web` listens on nothing, prints why and ends with exit code 2.

1. `[web_approval] enabled = true`. A settings file that cannot be read, is wrong, or that others can write turns it off.
2. At least one passkey is registered ("Register" below).
3. The approval key (`approval.key`) passes its checks. The TUI makes it when you register.
4. The system is unix.

## Register (TUI)

Press `space w` in the TUI: the passkey screen opens ([Awaiting approval](tui.md#awaiting-approval)).

1. `a` opens a registration page in the browser. Register with Touch ID or the like.
2. The TUI shows the first 8 characters of the key's id and asks whether the system's Touch ID (fingerprint) dialog appeared and you touched it. Press `y` only if so, else `n`.
3. To remove a key, choose it on that screen and press `x`.

- While registering, turn off browser automation extensions and remote debugging: what can drive the browser can plug in a virtual authenticator.
- Any other request to the registration page (a second registration, a token used again, a request without the cookie, …) cancels that registration.

## `asagao web`

```
$ asagao web
```

It opens the list of the approvals (`/`). Open their contents, choose the ones to approve, check once with your passkey, and the chosen ones are approved and sent together. The values before are read again from Asana, and one that changed after you opened it is not approved.

- **Opening a content from the list does not choose it.** Choose it with "Choose this approval" on its screen, or with its check in the list. Only when you open the URL of one approval directly (`asagao web open <approval ID>`, for example) is that one chosen from the start.
- Before the passkey, the dialog shows, for each approval chosen, its summary and how each of its writes starts (a comment's text, a field's new value), a line each (up to 5 for one approval). It tells apart approvals with the same summary, such as two comments on one task.

- `--print-url` prints a URL (one use, 60 seconds) instead of opening the browser, and goes on running.
- There is one `asagao web` per user. While one runs, `asagao web` listens on nothing new: it opens the running one's list and ends.
- It stops after 15 minutes with nothing done (the list's refresh every 5 seconds does not count). When it stops, it drops every screen, challenge, token and cookie session.
- It may run together with the TUI; what is sent goes one at a time.

### Filter by lane

When agents labelled their approvals with a lane (`asagao mcp --lane <lane>`, `ASAGAO_LANE`, `--lane`), the list's rows show the lane, and "Filter by lane" above the list shows that lane's approvals only (`/l/<lane>`; what lanes are is in [Telling projects' approvals apart by lane](agents.md#telling-projects-approvals-apart-by-lane-lane)). `(no lane)` shows those with no lane only.

- While filtered, "Filtered by lane X (2) · 3 more not shown" and "See all" are shown. "See all" always shows the hidden ones again.
- Changing the filter lets go of the approvals you chose (checked), so that none you did not look at is approved together.
- An approval's screen shows its lane in its heading too. "← List" goes back to the list you came from (`/l/<lane>` or `/`).
- A lane is a mark the agent gives itself; asagao does not check it, and it does not prove where a request came from. Approving (the passkey) is the same whatever the filter.

## Change it before approving

Open an approval's content and press "Change": each write gets inputs for its fields (what the TUI's table of `e` does. Texts and dates are typed; for a person, a project, a section, a task, a tag or an option, type its gid or pick it from "Options").

1. Change a field's value, mark a field "Do not send", add a field or a write with "+ Add a field or a write" (a tag, a follower, a project, a dependency, a custom field, a parent, a move), or take a write out with "Take this write out".
2. "Check the changes" shows the fields that change (before → after) and the writes taken out (those of the same group, and those that name what one taken out makes (a task, a section, an option, …), and those that set a value of a custom field one taken out adds to the project, go with them). Of a long text, only the parts that differ and what is around them are shown; when the differences are too long to show, it says so. Nothing changes yet.
3. "Save with a passkey" and your touch save all the changes at once. If one is refused, nothing changes.
4. Once saved, the approval's screen is made again. **It is not approved yet.** Look at the new content (`✎` and the AI values) and approve it with a passkey as usual.

- A change needs a passkey's answer with your touch (UV), as an approval does. The change's challenge is bound to the approval's screen, to what is changed and to this browser's session, and works once, for 2 minutes. An approval's challenge does not change anything, and a change's challenge does not approve.
- The options are those of the approval's workspace only. A gid that is not among them is taken if it passes the checks.
- If the TUI or an agent changes the same approval or the same task after you checked, saving is refused with "its content changed". Open the content again.
- The record keeps the writer `user:web` (`edited_by` of `approval show`, and the history of the changes). A write that may have reached Asana cannot be changed.
- A change's request is up to 256 KiB.

## `asagao web open`

```
$ asagao web open apv_k3m9x2b7q4h8d1w6c5ra --print-url
http://localhost:53122/a/apv_k3m9x2b7q4h8d1w6c5ra?t=Zk3…
```

`asagao web open [<approval_id>]` opens the list of the running `asagao web` (or that approval, given its ID) and ends at once. When none runs, it starts one in the background first. To open an approval in the running TUI, use `asagao open --approval <approval_id>` ([Handing the running TUI a place to open](tui.md#handing-the-running-tui-a-place-to-open)).

"Your turn" of [the Chrome extension](chrome.md) shows this command for each approval, to copy, when `[web_approval]` is on. You cannot approve in the extension.

- The URL works once, for 60 seconds, for that path only. The token is kept in memory only, never written to a file.
- `--print-url` prints the URL on one line of the standard output instead of opening the browser.
- It talks to the running `asagao web` over a UNIX socket only you can use (`$XDG_RUNTIME_DIR/asagao/web.sock`, else `~/.local/state/asagao/web.sock`; the folder is 0700, the socket 0600). The other end must be the same user. A folder that is a symbolic link, someone else's, or open to others is not used. Nor is one below a folder that is neither yours nor root's, or that others (its group too) can write to without the sticky bit (when `$XDG_RUNTIME_DIR` is such a place, `~/.local/state` is used; when that is too, it is an error; `chmod go-w` takes the write permission away).
- It starts on the same conditions as `asagao web` (exit code 2 otherwise).
- `--lane <lane>` opens the list filtered by that lane (`/l/<lane>`). It cannot be given with an approval ID. A value not of a lane's form (a letter or a digit first, then letters, digits, `-`, `_` and `.`, at most 64) makes no URL and ends with exit code 1.

```
$ asagao web open --lane prj-security --print-url
http://localhost:53122/l/prj-security?t=Zk3…
```

## From a dashboard

The items of `asagao approval list --json` and MCP's `list_approvals` (and of `approval show` and `get_approval`) that await approval, are held or failed have `web_path` (`/a/<approval_id>`), whatever the settings say. Treat a dashboard by where it runs:

- **A dashboard the agent can rewrite** (code inside the sandbox): only show `web_path`. You run `asagao web open <id>` in a terminal. Do not let the dashboard's server call `web open`: if it can, it is a process of the same OS user outside the sandbox, outside what is protected.
- **A dashboard the agent cannot write** (it runs on the host, and you own its code): when its button is pressed, its server runs `asagao web open --print-url <id>` and moves the same tab to the URL printed.

Either way the dashboard touches neither the passkey's answer nor the contents: the page it moves to is asagao's, which the dashboard's JS does not reach (another origin).

## What it protects, and what is left

- An approval needs a passkey's answer with your touch (UV), made on this server's origin. The token, cookie, CSRF, Origin and Host checks keep the other pages of the browser out.
- Another page (a dashboard, …) that calls the passkey and gets your touch is refused: its origin differs. A challenge works once, for 2 minutes.

What is left:

1. A process of the agent's OS user outside the sandbox can write `config.toml`, `web-credentials.json`, `approval.key` and the store, so it can register its own key (as in what [Approve the writes before they are sent](agents.md#approve-the-writes-before-they-are-sent-write-approval) cannot protect).
2. An agent that can drive the browser can plug in a virtual authenticator while you register. Approving after that needs the registered key, so it does not pass.
3. An agent can open an approval's page in your browser with `web open`. Its contents are asagao's own, and nothing passes without your touch. **Do not touch a Touch ID dialog you did not start.**
4. The token in `open <URL>`'s argument shows in `ps`. Used first by someone else, its contents can be read and you get a 403. Approving needs your touch, so the token is not what protects.
5. The browser also sends asagao web's cookie to a server on **another port of the same localhost** that you open in it (cookies are not kept apart by port). The process running that server can use the cookie to read the list of approvals, their contents, and the names offered when rewriting (people, projects and so on). A script in a page of another port can read neither the cookie nor the approvals. Approving, and saving a rewrite, need your touch, so neither gets through that way. While you use asagao web, do not open a server you do not trust on localhost. Once asagao web stops, the cookie no longer works; but while that process keeps using the cookie, it does not stop after 15 minutes.

## Safari

Whether Safari can use a passkey on an `http://localhost` page has not been checked yet. If it does not work, print the URL with `asagao web open --print-url` and open it in Chrome or Firefox.
