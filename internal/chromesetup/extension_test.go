package chromesetup

import (
	"encoding/json"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The extension's files (design.md 7.3): what it may do is written here once more, so that
// none of it grows unseen.

// manifestKeys are the only items the manifest has: optional_permissions and the like are
// not among them. content_scripts and web_accessible_resources are (Issue #436, ADR 0015),
// with the values below and no others: one script in Asana's pages, and one page those may
// have as a frame.
var manifestKeys = []string{
	"action", "background", "commands", "content_scripts", "content_security_policy", "default_locale", "description",
	"externally_connectable", "host_permissions", "icons", "incognito", "key", "manifest_version",
	"minimum_chrome_version", "name", "options_page", "permissions", "side_panel", "version",
	"web_accessible_resources",
}

func TestManifest(t *testing.T) {
	b, err := fs.ReadFile(Extension(), "manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var items map[string]json.RawMessage
	if err := json.Unmarshal(b, &items); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range items {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if !slices.Equal(keys, manifestKeys) {
		t.Errorf("items %q, want %q", keys, manifestKeys)
	}
	for k, want := range map[string]string{
		"manifest_version":        `3`,
		"permissions":             `["nativeMessaging","sidePanel","alarms","storage"]`,
		"host_permissions":        `["https://app.asana.com/*"]`,
		"incognito":               `"not_allowed"`,
		"minimum_chrome_version":  `"130"`, // (use_dynamic_url is read from 130 on)
		"externally_connectable":  `{"ids":[]}`,
		"content_security_policy": `{"extension_pages":"default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors https://app.asana.com"}`,
		// (all_frames is not there: the script is not in the frames of Asana's pages)
		"content_scripts":          `[{"matches":["https://app.asana.com/*"],"js":["inline.js"],"run_at":"document_idle"}]`,
		"web_accessible_resources": `[{"resources":["inline.html"],"matches":["https://app.asana.com/*"],"use_dynamic_url":true}]`,
	} {
		var got, exp any
		if json.Unmarshal(items[k], &got) != nil || json.Unmarshal([]byte(want), &exp) != nil {
			t.Fatal(k)
		}
		g, _ := json.Marshal(got)
		e, _ := json.Marshal(exp)
		if string(g) != string(e) {
			t.Errorf("%s: %s, want %s", k, g, e)
		}
	}
}

// forbidden are the ways of writing the extension does not use: those that make HTML or code
// of a text, that reach the network, or that put something in a page.
var forbidden = regexp.MustCompile(`(?i)innerHTML|outerHTML|insertAdjacentHTML|setHTML|parseFromString|createContextualFragment|document\.write|srcdoc|` +
	`\beval\b|new\s+Function|\bFunction\s*\(|\bimport\s*\(|\bfetch\b|XMLHttpRequest|WebSocket|WebTransport|EventSource|sendBeacon|RTCPeerConnection|\bWorker\s*\(|importScripts|` +
	`executeScript|insertCSS|registerContentScripts|userScripts|javascript:|\bset(Timeout|Interval)\s*\(\s*["'` + "`" + `]`)

// inHTML is what the pages do not have: a script or a style in them, and a handler.
var inHTML = regexp.MustCompile(`(?i)<script(?:\s+type="module")?>|<style|\sstyle=|\son\w+\s*=|<(?:iframe|object|embed|base|form)\b|https?:`)

func TestExtensionHasNothingForbidden(t *testing.T) {
	read := 0
	err := fs.WalkDir(Extension(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(Extension(), name)
		if err != nil {
			return err
		}
		read++
		switch path.Ext(name) {
		case ".js", ".html":
			if m := forbidden.FindString(string(b)); m != "" {
				t.Errorf("%s has %q", name, m)
			}
			if path.Ext(name) == ".html" {
				if m := inHTML.FindString(string(b)); m != "" {
					t.Errorf("%s has %q", name, m)
				}
			}
		case ".json", ".png", ".css":
		default:
			t.Errorf("%s is not a kind of file the extension has", name)
		}
		if strings.HasPrefix(path.Base(name), ".") {
			t.Errorf("%s is shipped", name)
		}
		return nil
	})
	if err != nil || read < 10 {
		t.Fatalf("%d files, %v", read, err)
	}
	for _, s := range []string{"el.innerHTML = x", "eval(x)", "new Function(x)", "fetch(u)", "new WebSocket(u)", "await import(x)", "setTimeout('x')", "document.write(x)"} {
		if !forbidden.MatchString(s) {
			t.Errorf("%q is let through", s)
		}
	}
	for _, s := range []string{`<script>x</script>`, `<p onclick="x">`, `<p style="x">`, `<iframe src="x">`} {
		if !inHTML.MatchString(s) {
			t.Errorf("%q is let through", s)
		}
	}
}

// inPage is what the content script (inline.js) does not use: it runs in Asana's pages, has
// nothing of what asagao has, and only talks with the service worker (design.md 3.5). A
// message to the window would reach Asana's own scripts.
var inPage = regexp.MustCompile(`chrome\s*\.\s*(?:storage|tabs|sidePanel|windows|scripting|alarms|action)\b|connectNative|sendNativeMessage|postMessage|\bimport\b|\bexport\b|localStorage|sessionStorage|indexedDB|document\s*\.\s*cookie|textContent|innerText|innerHTML|outerHTML|insertAdjacentHTML|insertAdjacentText|createTextNode|document\s*\.\s*write|\bprepend\b|\bnodeValue\b`)

// markText is the one text inline.js writes into Asana's page: the count of the mark of a
// row, which it makes from a number itself (ADR 0015, 7). Nothing else is appended.
const markText = "span.append(`\\u2302 ${n > 99 ? \"99+\" : n}`);"

func TestContentScriptStaysApart(t *testing.T) {
	b, err := fs.ReadFile(Extension(), "inline.js")
	if err != nil {
		t.Fatal(err)
	}
	if m := inPage.FindString(string(b)); m != "" {
		t.Errorf("inline.js has %q", m)
	}
	for _, s := range []string{"chrome.storage.local.get(k)", "chrome . tabs.query({})", "chrome.runtime.connectNative(h)", "window.postMessage(m)", "import x from 'y'", "e.textContent = name", "e.innerHTML = name", "e.insertAdjacentHTML('beforeend', name)", "document.createTextNode(name)", "e.prepend(name)"} {
		if !inPage.MatchString(s) {
			t.Errorf("%q is let through", s)
		}
	}
	if strings.Count(string(b), "append(") != 1 || !strings.Contains(string(b), markText) {
		t.Errorf("inline.js appends something else than the count of a mark (%d times)", strings.Count(string(b), "append("))
	}
	// it is the only script of the manifest, and the page of the frame brings its own
	html, err := fs.ReadFile(Extension(), "inline.html")
	if err != nil || !strings.Contains(string(html), `<script type="module" src="inline-page.js"></script>`) || strings.Contains(string(html), "style.css") {
		t.Errorf("inline.html: %s (%v)", html, err)
	}
}

// Nothing can be written from the frame inside Asana's page (ADR 0015, 6): what may be laid
// over it cannot be told there. Neither the frame nor what the service worker answers to it
// has the box to write in, or the command that writes.
func TestFrameCannotWrite(t *testing.T) {
	writes := regexp.MustCompile(`compose\.js|composer|add_comment|sendable`)
	for _, name := range []string{"inline.js", "inline-page.js", "inline-worker.js", "inline.html", "inline.css"} {
		b, err := fs.ReadFile(Extension(), name)
		if err != nil {
			t.Fatal(err)
		}
		// (a comment may say where it is written instead)
		code := regexp.MustCompile(`(?m)^\s*//.*$`).ReplaceAllString(string(b), "")
		if m := writes.FindString(code); m != "" {
			t.Errorf("%s has %q", name, m)
		}
	}
}

// The space beside each frame's box: none in the detail of a task, where Asana has it
// already (also for the one line of a task with nothing local), and its own at the others.
func TestFrameMargins(t *testing.T) {
	b, err := fs.ReadFile(Extension(), "inline.css")
	if err != nil {
		t.Fatal(err)
	}
	for selector, want := range map[string]string{".inline": "8px 0", ".inline.strip": "8px 24px", ".inline.side": "10px 8px 4px", ".inline.bare": ""} {
		rule := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(selector) + ` \{([^}]*)\}`).FindStringSubmatch(string(b))
		if rule == nil {
			t.Errorf("no rule of %s", selector)
			continue
		}
		got := ""
		if m := regexp.MustCompile(`\bmargin: ([^;]*);`).FindStringSubmatch(rule[1]); m != nil {
			got = m[1]
		}
		if got != want {
			t.Errorf("%s has the margin %q, want %q", selector, got, want)
		}
	}
}

// The files install writes: all of the repository's, with _locales; and a name of the
// extension that is nobody's in formerFiles.
func TestBundle(t *testing.T) {
	b := theBundle()
	for _, want := range []string{"manifest.json", "sw.js", "host.js", "panel.html", "setup.html", "inline.js", "inline.html", "inline-page.js", "inline-worker.js", "inline.css", "compose.js", "_locales/ja/messages.json", "_locales/en/messages.json", "icons/128.png"} {
		if !slices.Contains(b.names, want) {
			t.Errorf("no %s", want)
		}
	}
	if slices.Contains(b.names, buildFile) || len(b.hash) != 64 || b.hash != Hash() {
		t.Errorf("%q, hash %q", b.names, b.hash)
	}
	for _, f := range formerFiles {
		if slices.Contains(b.names, f) || !fs.ValidPath(f) {
			t.Errorf("formerFiles has %s", f)
		}
	}
	if js, err := fs.ReadFile(Extension(), buildFile); err != nil || !strings.Contains(string(js), `export const BUILD = "dev";`) {
		t.Errorf("%s %v", js, err)
	}
	js, err := fs.ReadFile(Extension(), "host.js")
	if err != nil || !strings.Contains(string(js), `export const HOST = "`+HostName+`";`) {
		t.Errorf("host.js does not call %s (%v)", HostName, err)
	}
}
