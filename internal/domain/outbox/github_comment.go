package outbox

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
)

// A comment on an issue or a pull request that is an item of a GitHub project (Issue #327,
// openspec/changes/archive/2026-12-23-tui-leftovers/design-327.md). Like the creates (github_send.go) its body
// ends with a marker by which one whose answer was lost is found again. Unlike them it is on
// an item GitHub has, and where it goes (the issue, its repository and number) is kept as it
// was when it was queued: a sync that changes or drops the item does not move it.

// KindGitHubAddComment comments on an issue or a pull request (addComment). task_gid holds
// the item ("gh:PVTI_…"); payload: GitHubAddComment.
const KindGitHubAddComment Kind = "github.add_comment"

func init() {
	specs[KindGitHubAddComment] = Spec{Subject: SubjectGitHubItem, Place: gid.PlaceGitHub, Creates: true}
	payloadType[GitHubAddComment](KindGitHubAddComment)
}

// GitHubAddComment is the payload of github.add_comment.
type GitHubAddComment struct {
	Content  string `json:"content"` // the issue or the pull request ("gh:I_…", "gh:PR_…"), by the cache
	Repo     string `json:"repo"`    // "owner/name"
	Number   int    `json:"number"`
	ItemName string `json:"item_name"`
	Body     string `json:"body"`   // with an agent's signature; ends with the marker
	Marker   string `json:"marker"` // its random part
	Viewer   string `json:"viewer"`
	By       string `json:"by"`
	// ServerAt, Cursor and Seen are GitHubCreate's: GitHub's time of the first send, and how
	// far the look for it got. The push writes them.
	ServerAt string `json:"server_at"`
	Cursor   string `json:"cursor"`
	Seen     int    `json:"seen"`
}

// To is where the comment goes: "owner/name#12".
func (p GitHubAddComment) To() string { return GitHubRef(p.Repo, p.Number) }

// GitHubRef is an issue or a pull request as GitHub writes it: "owner/name#12".
func GitHubRef(repo string, number int) string { return repo + "#" + strconv.Itoa(number) }

// The refusals of a comment's text.
var (
	ErrGitHubCommentEmpty   = i18n.Errorf(tGitHubCommentEmpty)
	ErrGitHubCommentLong    = i18n.Errorf(tGitHubCommentLong)
	ErrGitHubCommentControl = i18n.Errorf(tGitHubCommentControl)
)

// GitHubCommentShown is payload p of a comment as it is shown to a person or an agent (a
// list of the outbox, a plan, --json): its body without the marker, and without what only
// the push uses. Any other kind's is p itself.
func GitHubCommentShown(kind Kind, p map[string]any) map[string]any {
	if kind != KindGitHubAddComment || p == nil {
		return p
	}
	out := make(map[string]any, len(p))
	for k, v := range p {
		switch k {
		case "marker", "server_at", "cursor", "seen":
		default:
			out[k] = v
		}
	}
	body, _ := p["body"].(string)
	marker, _ := p["marker"].(string)
	out["body"] = GitHubEditableBody(body, marker)
	return out
}

// ShownOp is op as it is shown: GitHubCommentShown's payload. op's own is not changed.
func ShownOp(op Op) Op {
	op.Payload = GitHubCommentShown(op.Kind, op.Payload)
	return op
}

// commentText is text, a comment a person or an agent wrote, as it is sent: its line breaks
// "\n", its ends trimmed of blank lines and the markers in it taken out. What the screens
// would not show (a control character, a bidi mark) is refused, not dropped; only what has
// no width is (oneline.Seen), here, so that what is approved is what is sent.
func commentText(text string) (string, error) {
	text = oneline.Seen(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"))
	if !utf8.ValidString(text) || !oneline.Clear(text, func(r rune) bool {
		return r != '\n' && r != '\t' && (unicode.IsControl(r) || oneline.Dropped(r) || r == 0x2028 || r == 0x2029)
	}) {
		return "", ErrGitHubCommentControl
	}
	for { // (a marker taken out may leave a joiner out of its place, and that one a marker)
		next := oneline.Seen(StripGitHubMarkers(text))
		if next == text {
			break
		}
		text = next
	}
	text = strings.TrimRight(text, " \t\n")
	for { // blank lines first go; the first line's indent (a code block's) stays
		line, rest, ok := strings.Cut(text, "\n")
		if !ok || strings.TrimSpace(line) != "" {
			break
		}
		text = rest
	}
	if strings.TrimSpace(text) == "" {
		return "", ErrGitHubCommentEmpty
	}
	return text, nil
}

// GitHubCommentBody is the body a comment is sent with: text (Markdown as it is, at most
// MaxGitHubNotes characters), the signature (of an agent; "" for none) and the marker of r.
func GitHubCommentBody(text, signature, r string) (string, error) {
	text, err := commentText(text)
	if err != nil {
		return "", err
	}
	if utf8.RuneCountInString(text) > MaxGitHubNotes {
		return "", ErrGitHubCommentLong
	}
	if signature != "" {
		text += "\n\n" + signature
	}
	return markedComment(text, r)
}

// GitHubCommentEdited is text, a queued comment's body a person changed (its signature a
// line of it), as it is sent: the marker of r put back last.
func GitHubCommentEdited(text, r string) (string, error) {
	text, err := commentText(text)
	if err != nil {
		return "", err
	}
	return markedComment(text, r)
}

func markedComment(text, r string) (string, error) {
	body := text + "\n\n" + GitHubMarker(r)
	if utf8.RuneCountInString(body) > MaxGitHubBody {
		return "", ErrGitHubBody
	}
	return body, nil
}

// checkGitHubComment checks the payload of a comment's entry (CheckGitHubOnly).
func checkGitHubComment(op Op, bad func(string) error) error {
	if !gid.IsGitHub(op.TaskGID) { // (nor a placeholder: an item being made has no comments)
		return bad("task_gid " + strconv.Quote(op.TaskGID))
	}
	p, err := PayloadOf[GitHubAddComment](op)
	if err != nil {
		return bad(err.Error())
	}
	if !gid.IsGitHub(p.Content) || !ValidGitHubRepo(p.Repo) || p.Number <= 0 {
		return bad("content, repo or number")
	}
	if !HasGitHubMarker(p.Body, p.Marker) {
		return bad("marker")
	}
	if again, err := GitHubCommentEdited(GitHubEditableBody(p.Body, p.Marker), p.Marker); err != nil || utf8.RuneCountInString(again) > MaxGitHubBody ||
		utf8.RuneCountInString(p.Body) > MaxGitHubBody {
		return bad("body")
	}
	return nil
}
