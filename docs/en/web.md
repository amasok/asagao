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

Open `!` in the TUI and press `P` in the "awaiting approval" or the "not sent" section: the passkey screen opens ([Awaiting approval](tui.md#awaiting-approval)).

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

- `--print-url` prints a URL (one use, 60 seconds) instead of opening the browser, and goes on running.
- There is one `asagao web` per user. While one runs, `asagao web` listens on nothing new: it opens the running one's list and ends.
- It stops after 15 minutes with nothing done (the list's refresh every 5 seconds does not count). When it stops, it drops every screen, challenge, token and cookie session.
- It may run together with the TUI; what is sent goes one at a time.

## `asagao web open`

```
$ asagao web open apv_k3m9x2b7q4h8d1w6c5ra --print-url
http://localhost:53122/a/apv_k3m9x2b7q4h8d1w6c5ra?t=Zk3…
```

`asagao web open [<approval_id>]` opens the list of the running `asagao web` (or that approval, given its ID) and ends at once. When none runs, it starts one in the background first.

- The URL works once, for 60 seconds, for that path only. The token is kept in memory only, never written to a file.
- `--print-url` prints the URL on one line of the standard output instead of opening the browser.
- It talks to the running `asagao web` over a UNIX socket only you can use (`$XDG_RUNTIME_DIR/asagao/web.sock`, else `~/.local/state/asagao/web.sock`; the folder is 0700, the socket 0600). The other end must be the same user. A folder that is a symbolic link, someone else's, or open to others is not used.
- It starts on the same conditions as `asagao web` (exit code 2 otherwise).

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

## Safari

Whether Safari can use a passkey on an `http://localhost` page has not been checked yet. If it does not work, print the URL with `asagao web open --print-url` and open it in Chrome or Firefox.
