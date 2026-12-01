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
//   - Each segment of the path, percent-decoded, is a resource ("tasks", "addProject",
//     "time_tracking_entries"), a gid (gid.IsServer) or "me": a lower-case letter or a
//     digit first, then letters, digits, '-' and '_'. A prefix (':'), a '.', a '%', a
//     space or a leading upper-case letter ("PVTI_…") is refused.
//     The segment after "custom_id" is a task's custom ID instead ("ENG-123": customID).
//   - Each value of the query (split at ',') is a gid-like word (gid.IsServer, which also
//     takes "true", "100", "modified_at", "me"), a date or a date-time (Value), except
//     for the parameters that hold no id (noID): what the user typed (text, query), the
//     tokens of Asana's pages and events (offset, sync) and the fields asked (opt_fields).
//
// Any other parameter is looked at: the list is of what is let through, not of what is
// refused.
func CheckAsanaPath(rawURL string) error {
	p, rawQuery := rawURL, ""
	if u, err := url.Parse(rawURL); err == nil {
		p, rawQuery = u.EscapedPath(), u.RawQuery
	} else {
		p, rawQuery, _ = strings.Cut(p, "?")
	}
	dec, err := url.PathUnescape(p)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrNotAsanaGID, p) // unreadable: not let through
	}
	dec = strings.TrimPrefix(dec, strings.TrimSuffix(apiRoot, "/"))
	prev := ""
	for _, seg := range strings.Split(dec, "/") {
		if seg != "" && !pathWord(seg) && !(prev == "custom_id" && customID(seg)) {
			return fmt.Errorf("%w: %s", ErrNotAsanaGID, dec)
		}
		prev = seg
	}
	q, err := url.ParseQuery(rawQuery)
	if err != nil {
		return fmt.Errorf("%w: ?%s", ErrNotAsanaGID, rawQuery) // unreadable: not let through
	}
	for k, vs := range q {
		if noID[k] {
			continue
		}
		for _, v := range vs {
			for _, part := range strings.Split(v, ",") {
				if !Value(part) {
					return fmt.Errorf("%w: %s=%s", ErrNotAsanaGID, k, v)
				}
			}
		}
	}
	return nil
}

// noID are the query parameters that hold no id: text the user typed (a search's text, a
// typeahead's query), the opaque tokens Asana gives (the offset of the next page, the sync
// token of the events), and the fields asked of it.
var noID = map[string]bool{"text": true, "query": true, "offset": true, "sync": true, "opt_fields": true, "opt_expand": true, "opt_pretty": true}

// pathWord reports whether seg may be a segment of a path to Asana: a lower-case letter or
// a digit first, then ASCII letters, digits, '-' and '_' ("tasks", "addProject", "123").
func pathWord(seg string) bool {
	if c := seg[0]; !('0' <= c && c <= '9' || 'a' <= c && c <= 'z') {
		return false
	}
	for i := 1; i < len(seg); i++ {
		c := seg[i]
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c == '-' || c == '_') {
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

// CheckAsanaBody returns ErrNotAsanaGID unless every id the JSON body of a request carries
// may go to Asana (Issue #107): every string in it is a Value (a list joined with ',' is
// looked at item by item), except
//
//   - the text fields (freeTextKey: name, notes, text, title, description, html_*);
//   - the values of a task's custom_fields (a text field holds text): their keys are
//     gids, and a list of them (a multi-enum's options, a people field's users) is of
//     gids;
//   - a batch's options (the fields asked); its actions' relative_path is a path
//     (CheckAsanaPath).
//
// A body that is not JSON is refused.
func CheckAsanaBody(body []byte) error {
	if len(body) == 0 {
		return nil
	}
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return fmt.Errorf("%w: a body that is not JSON", ErrNotAsanaGID)
	}
	return checkBody("", v)
}

func checkBody(key string, v any) error {
	switch v := v.(type) {
	case map[string]any:
		for k, e := range v {
			switch {
			case freeTextKey(k), k == "options":
				continue
			case k == "relative_path":
				s, _ := e.(string)
				if err := CheckAsanaPath(s); err != nil {
					return err
				}
				continue
			case k == "custom_fields":
				if err := checkCustomFields(e); err != nil {
					return err
				}
				continue
			}
			if err := checkBody(k, e); err != nil {
				return err
			}
		}
	case []any:
		for _, e := range v {
			if err := checkBody(key, e); err != nil {
				return err
			}
		}
	case string:
		for _, part := range strings.Split(v, ",") {
			if !Value(part) {
				return fmt.Errorf("%w: %s=%q", ErrNotAsanaGID, key, v)
			}
		}
	}
	return nil
}

// checkCustomFields checks a task's custom_fields: {field gid: value}. A string value may
// be text, so it is not looked at; a list holds gids (options, users); an object (a date
// field's {"date": …}) is looked at as the rest of the body.
func checkCustomFields(v any) error {
	m, ok := v.(map[string]any)
	if !ok {
		return checkBody("custom_fields", v)
	}
	for k, e := range m {
		if !gid.IsServer(k) {
			return fmt.Errorf("%w: custom_fields key %q", ErrNotAsanaGID, k)
		}
		if _, text := e.(string); text {
			continue
		}
		if err := checkBody(k, e); err != nil {
			return err
		}
	}
	return nil
}
