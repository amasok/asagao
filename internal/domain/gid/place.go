package gid

import "strings"

// Place is where the thing a gid names belongs (Issue #107): in Asana, on this computer
// only (desk), or nowhere this version knows. What may go to Asana is decided by the
// place: only an Asana gid (IsServer) is put in a request to Asana, and only a gid of
// PlaceAsana (an Asana gid, or a local one that becomes an Asana gid when it is sent) is
// put in the outbox. Everything else is refused: a gid that is not Asana's always carries
// a prefix ("desk:", and later "gh:" for GitHub, #104), and a prefix Asana does not know
// is not let through either (an allow list, not a list of the prefixes to refuse).
//
// The zero value is PlaceAsana: the views of the cache (readmodel) are of Asana's things
// unless they say otherwise.
type Place int

const (
	// PlaceAsana: a thing of Asana (an Asana gid, or a "local:" one not sent yet).
	PlaceAsana Place = iota
	// PlaceDesk: a local-only thing ("desk:"), kept on this computer and never sent.
	PlaceDesk
	// PlaceUnknown: not an Asana gid nor one of the prefixes this version knows (an id
	// of another service, GitHub's own "PVTI_…" without "gh:", "", text): sent nowhere.
	PlaceUnknown
	// PlaceGitHub: a thing of GitHub ("gh:" and its GraphQL node id, #104). asagao only
	// reads them: nothing is written to GitHub, nor put in Asana's outbox.
	PlaceGitHub
)

// GitHubPrefix starts the id of a thing of GitHub: "gh:" and its GraphQL node id.
const GitHubPrefix = "gh:"

// IsGitHub reports whether id is a GitHub id: "gh:" and a node id of 1-100 ASCII letters,
// digits, '_', '=' and '-' (the characters of GitHub's node ids, old and new).
func IsGitHub(id string) bool {
	rest, ok := strings.CutPrefix(id, GitHubPrefix)
	if !ok || len(rest) == 0 || len(rest) > 100 {
		return false
	}
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c == '-' || c == '_' || c == '=') {
			return false
		}
	}
	return true
}

// GitHubNewPrefix starts a placeholder of a GitHub item not made yet (Issue #106 段 3):
// "gh:new:" and 22 characters of [a-z2-7]. It is never sent to GitHub (ValidNodeID refuses
// its ':'): it is replaced by the item's id once GitHub made it.
const GitHubNewPrefix = "gh:new:"

// GitHubNewLen is the length of a placeholder's random part.
const GitHubNewLen = 22

// IsGitHubNew reports whether id is a placeholder of a GitHub item not made yet.
func IsGitHubNew(id string) bool {
	rest, ok := strings.CutPrefix(id, GitHubNewPrefix)
	return ok && IsRandom22(rest)
}

// IsRandom22 reports whether s is 22 characters of [a-z2-7] (the random part of a
// placeholder, or of a send's marker).
func IsRandom22(s string) bool {
	if len(s) != GitHubNewLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; !('a' <= c && c <= 'z' || '2' <= c && c <= '7') {
			return false
		}
	}
	return true
}

// ParsePlace reads a place back from its name (Place.String): "asana", "desk", "github".
// "unknown" and any other name are not a place (false): a row naming one is left alone.
func ParsePlace(name string) (Place, bool) {
	switch name {
	case "asana":
		return PlaceAsana, true
	case "desk":
		return PlaceDesk, true
	case "github":
		return PlaceGitHub, true
	}
	return PlaceUnknown, false
}

// String names the place (for errors and logs).
func (p Place) String() string {
	switch p {
	case PlaceAsana:
		return "asana"
	case PlaceDesk:
		return "desk"
	case PlaceGitHub:
		return "github"
	default:
		return "unknown"
	}
}

// IsDesk reports whether p is the desk: a local-only thing, kept on this computer.
func (p Place) IsDesk() bool { return p == PlaceDesk }

// IsZero reports whether p is left out of JSON by a field tagged omitzero: every place but
// the desk, whose "local_only" flag is the only one written (true).
func (p Place) IsZero() bool { return p != PlaceDesk }

// MarshalJSON writes a place as the "local_only" flag the JSON of the views has always
// had (MCP, `asagao ... --json`): true for the desk, false otherwise. A view's field
// `json:"local_only,omitzero"` thus writes the flag for the desk only, as before.
func (p Place) MarshalJSON() ([]byte, error) {
	if p == PlaceDesk {
		return []byte("true"), nil
	}
	return []byte("false"), nil
}

// UnmarshalJSON reads the "local_only" flag back: true is the desk, false Asana.
func (p *Place) UnmarshalJSON(b []byte) error {
	switch string(b) {
	case "true":
		*p = PlaceDesk
	case "false", "null":
		*p = PlaceAsana
	default:
		return &placeError{string(b)}
	}
	return nil
}

type placeError struct{ s string }

func (e *placeError) Error() string { return "gid: not a local_only flag: " + e.s }

// PlaceOf returns the place of gid: PlaceDesk for a desk gid, PlaceAsana for an Asana
// gid (IsServer) or a local gid (a local prefix followed by a plain word), PlaceGitHub for
// a GitHub id (IsGitHub) or a placeholder of one (IsGitHubNew), PlaceUnknown for anything
// else.
func PlaceOf(gid string) Place {
	switch {
	case IsDesk(gid):
		return PlaceDesk
	case IsGitHub(gid) || IsGitHubNew(gid):
		return PlaceGitHub
	case IsServer(gid):
		return PlaceAsana
	case IsLocal(gid) && isWord(strings.TrimPrefix(gid, Prefix)):
		return PlaceAsana
	default:
		return PlaceUnknown
	}
}

// isWord reports whether s is set and made only of ASCII letters, digits, '-' and '_'.
func isWord(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// PrefixOf returns the prefix of a prefixed id ("desk:", "local:", "gh:", …), in lower
// case: a letter, then letters and digits, then ':'. It returns "" for anything else (an
// Asana gid, "PVTI_…", text such as "メモ: …" or "a b:c").
func PrefixOf(id string) string {
	i := strings.IndexByte(id, ':')
	if i <= 0 || !isLetter(id[0]) {
		return ""
	}
	for j := 1; j < i; j++ {
		if c := id[j]; !isLetter(c) && !('0' <= c && c <= '9') {
			return ""
		}
	}
	return strings.ToLower(id[:i+1])
}

func isLetter(c byte) bool { return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' }
