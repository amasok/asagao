package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/gid"
)

// ErrNotAsanaGID is the error for a request that would carry an id that is not Asana's: a
// local-only (desk:) gid, a local one not sent yet, an id of another service ("gh:…", or
// GitHub's own "PVTI_…"). Only what has the form of an Asana gid leaves this computer, so
// the client refuses the request before sending anything (Issue #99, generalized into an
// allow list by Issue #107).
var ErrNotAsanaGID = errors.New("asana: only Asana gids are sent to Asana (local-only and other ids never are)")

// apiRoot is the path of Asana's API under its host; CheckAsanaPath leaves it out of a full
// URL of it.
const apiRoot = "/api/1.0/"

// CheckAsanaPath returns ErrNotAsanaGID unless every id rawURL carries may go to Asana.
// rawURL is a path relative to the API ("/tasks/123?opt_fields=name", a batch action's
// relative_path) or a full URL of it ("https://app.asana.com/api/1.0/tasks/123").
//
//   - Each segment of the path, percent-decoded, is a gid or a word (gid.IsServer: "123",
//     "tasks", "time_tracking_entries", "me") or the name of an action ("addProject",
//     "markRead": camelWord). A prefix (':'), a '.', a '%', a space, an upper-case letter
//     first or with digits or '_' ("PVTI_…", "pVTI_x") is refused. The segment after
//     "custom_id" is a task's custom ID instead ("ENG-123": customID).
//   - Each value of the query (split at ',') is a Value: a gid-like word (gid.IsServer,
//     which also takes "true", "100", "modified_at", "me"), a date or a date-time; except
//     for the parameters that hold no id (noID): what the user typed (text, query), the
//     tokens of Asana's pages and events (offset, sync) and the fields asked (opt_fields).
//
// Any other parameter is looked at: the list is of what is let through, not of what is
// refused.
func CheckAsanaPath(rawURL string) error { return strict.path(rawURL) }

// CheckAsanaBody returns ErrNotAsanaGID unless every id the JSON body of a request carries
// may go to Asana (Issue #107): every string in it is a Value (a list joined with ',' is
// looked at item by item), except
//
//   - the text fields (freeTextKey: name, notes, text, title, description, html_*);
//   - the values of a task's custom_fields that are strings: a text field holds text (and
//     a single enum's option, a string too, cannot be told from it, so it is not looked
//     at either); their keys are gids, and a list of them (a multi-enum's options, a
//     people field's users) is of gids;
//   - a batch's options (the fields asked); its actions' relative_path is a path
//     (CheckAsanaPath).
//
// A body that is not JSON is refused.
func CheckAsanaBody(body []byte) error { return strict.body(body) }

// CheckRawRequest is the check of what `asagao api` sends (asana.Client.Raw): the path
// and the query of rawURL, and the JSON body (if any). There the user names the endpoint
// and writes the values, and Asana takes many that are not gids (an e-mail, a currency
// code, a URL, a label in any language), so only what names another place is refused
// (ForeignID: a prefixed id such as "desk:…" or "gh:…", or a GitHub node id such as
// "PVTI_…"), in the same places CheckAsanaPath and CheckAsanaBody look at. A body that is
// not JSON is sent as it is (Asana answers it).
func CheckRawRequest(rawURL string, body []byte) error {
	if err := lenient.path(rawURL); err != nil {
		return err
	}
	if len(body) == 0 || !json.Valid(body) {
		return nil
	}
	return lenient.body(body)
}

// rules are what may be sent: which segment of a path, and which value.
type rules struct {
	segment func(prev, seg string) bool
	value   func(s string) bool
}

// strict is what asagao itself sends: Asana's gids and words only (an allow list).
var strict = rules{
	segment: func(prev, seg string) bool {
		return gid.IsServer(seg) || camelWord(seg) || prev == "custom_id" && customID(seg)
	},
	value: Value,
}

// lenient is what the user sends through `asagao api`: anything but another place's ids.
var lenient = rules{
	segment: func(_, seg string) bool { return !ForeignID(seg) },
	value:   func(s string) bool { return !ForeignID(s) },
}

func (r rules) path(rawURL string) error {
	p, rawQuery := rawURL, ""
	if u, err := url.Parse(rawURL); err == nil {
		p, rawQuery = u.EscapedPath(), u.RawQuery
	} else {
		p, rawQuery, _ = strings.Cut(p, "?")
	}
	dec, err := url.PathUnescape(p)
	if err != nil {
		return fmt.Errorf("%w: %q", ErrNotAsanaGID, p) // unreadable: not let through
	}
	dec = strings.TrimPrefix(dec, strings.TrimSuffix(apiRoot, "/"))
	prev := ""
	for _, seg := range strings.Split(dec, "/") {
		if seg != "" && !r.segment(prev, seg) {
			return fmt.Errorf("%w: %q", ErrNotAsanaGID, dec)
		}
		prev = seg
	}
	q, err := url.ParseQuery(rawQuery)
	if err != nil {
		return fmt.Errorf("%w: %q", ErrNotAsanaGID, "?"+rawQuery) // unreadable: not let through
	}
	for k, vs := range q {
		if noID[k] {
			continue
		}
		for _, v := range vs {
			for _, part := range strings.Split(v, ",") {
				if !r.value(part) {
					return fmt.Errorf("%w: %q", ErrNotAsanaGID, k+"="+v)
				}
			}
		}
	}
	return nil
}

func (r rules) body(body []byte) error {
	if len(body) == 0 {
		return nil
	}
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return fmt.Errorf("%w: a body that is not JSON", ErrNotAsanaGID)
	}
	return r.walk("", v)
}

func (r rules) walk(key string, v any) error {
	switch v := v.(type) {
	case map[string]any:
		for k, e := range v {
			switch {
			case freeTextKey(k), k == "options":
				continue
			case k == "relative_path":
				s, _ := e.(string)
				if err := r.path(s); err != nil {
					return err
				}
				continue
			case k == "custom_fields":
				if err := r.customFields(e); err != nil {
					return err
				}
				continue
			}
			if err := r.walk(k, e); err != nil {
				return err
			}
		}
	case []any:
		for _, e := range v {
			if err := r.walk(key, e); err != nil {
				return err
			}
		}
	case string:
		for _, part := range strings.Split(v, ",") {
			if !r.value(part) {
				return fmt.Errorf("%w: %q", ErrNotAsanaGID, key+"="+v)
			}
		}
	}
	return nil
}

// customFields checks a task's custom_fields: {field gid: value}. A string value may be
// text, so it is not looked at; a list holds gids (options, users); an object (a date
// field's {"date": …}) is looked at as the rest of the body.
func (r rules) customFields(v any) error {
	m, ok := v.(map[string]any)
	if !ok {
		return r.walk("custom_fields", v)
	}
	for k, e := range m {
		if !r.value(k) || k == "" {
			return fmt.Errorf("%w: custom_fields key %q", ErrNotAsanaGID, k)
		}
		if _, text := e.(string); text {
			continue
		}
		if err := r.walk(k, e); err != nil {
			return err
		}
	}
	return nil
}

// noID are the query parameters that hold no id: text the user typed (a search's text, a
// typeahead's query), the opaque tokens Asana gives (the offset of the next page, the sync
// token of the events), and the fields asked of it.
var noID = map[string]bool{"text": true, "query": true, "offset": true, "sync": true, "opt_fields": true, "opt_expand": true, "opt_pretty": true}

// camelWord reports whether seg is the name of an action of Asana's API ("addProject",
// "markRead", "addCustomFieldSetting"): lower-case letters, then words of an upper-case
// letter and lower-case letters. No digit, '_' or '-'.
func camelWord(seg string) bool {
	if seg == "" || !('a' <= seg[0] && seg[0] <= 'z') {
		return false
	}
	for i := 1; i < len(seg); i++ {
		c := seg[i]
		if 'A' <= c && c <= 'Z' && (i == len(seg)-1 || !('a' <= seg[i+1] && seg[i+1] <= 'z')) {
			return false // an upper-case letter starts a word of lower-case letters
		}
		if !('a' <= c && c <= 'z' || 'A' <= c && c <= 'Z') {
			return false
		}
	}
	return true
}

// customID reports whether seg has the form of a task's custom ID in Asana ("ENG-123"):
// ASCII letters and digits, '-', then digits.
func customID(seg string) bool {
	prefix, num, ok := strings.Cut(seg, "-")
	if !ok || prefix == "" || num == "" {
		return false
	}
	for i := 0; i < len(prefix); i++ {
		if c := prefix[i]; !('0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z') {
			return false
		}
	}
	for i := 0; i < len(num); i++ {
		if c := num[i]; c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// Value reports whether s may be a value (not text) in a request to Asana: empty (nothing
// is named), a gid-like word (gid.IsServer: a gid, or a word such as "true", "on_track",
// "dark-pink", "me"), a date ("2026-12-02") or a date-time ("2026-12-02T09:00:00Z").
func Value(s string) bool {
	if s == "" || gid.IsServer(s) {
		return true
	}
	if _, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return true
	}
	return false
}

// ForeignID reports whether s, by its form, is the id of a place other than Asana: a
// prefixed id ("desk:…", "local:…", "gh:…", any other prefix but the schemes of a URL
// Asana takes: urlSchemes), or a GitHub node id ("PVTI_lADO…", "PR_kwDO…", "I_kwDO…":
// upper-case letters, '_', then letters, digits, '-' and '_').
func ForeignID(s string) bool {
	if p := gid.PrefixOf(s); p != "" {
		return !urlSchemes[p]
	}
	head, tail, ok := strings.Cut(s, "_")
	if !ok || head == "" || tail == "" {
		return false
	}
	for i := 0; i < len(head); i++ {
		if c := head[i]; !('A' <= c && c <= 'Z') {
			return false
		}
	}
	for i := 0; i < len(tail); i++ {
		if c := tail[i]; !('0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// urlSchemes are the prefixes of the URLs Asana takes (a webhook's target, a link, an
// e-mail address): only these are not ids of another place ("desk://x" is one).
var urlSchemes = map[string]bool{"http:": true, "https:": true, "mailto:": true}

// freeTextKey reports whether the field k of a request's body holds text a user or an
// agent wrote (a name, a description, a comment, its rich text), which may mention any id
// and is sent as written.
func freeTextKey(k string) bool {
	switch k {
	case "name", "notes", "text", "title", "description":
		return true
	}
	return strings.HasPrefix(k, "html_")
}
