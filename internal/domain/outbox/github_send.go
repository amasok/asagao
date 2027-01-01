package outbox

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/oneline"
)

// Sending a desk task to GitHub (Issue #106 段 3, design 8 章): it is made as a draft of a
// project, or as an issue of a repository then added to the project. Both are queued on a
// placeholder item ("gh:new:…", gid.IsGitHubNew), re-pointed to the item GitHub made. The
// body ends with a marker (GitHubMarker) by which a create whose answer was lost is found
// again, instead of being made twice.

// The kinds of sending to GitHub.
const (
	// KindGitHubCreateDraft makes a draft in a project (addProjectV2DraftIssue). task_gid
	// holds the placeholder item; payload: GitHubCreate.
	KindGitHubCreateDraft Kind = "github.create_draft"
	// KindGitHubCreateIssue makes an issue (createIssue); once made the entry becomes a
	// KindGitHubAddToProject. task_gid holds the placeholder item; payload: GitHubCreate.
	KindGitHubCreateIssue Kind = "github.create_issue"
	// KindGitHubAddToProject adds an issue made to the project (addProjectV2ItemById, the
	// same item however often it is asked). payload: GitHubAddToProject.
	KindGitHubAddToProject Kind = "github.add_to_project"
)

func init() {
	specs[KindGitHubCreateDraft] = Spec{Subject: SubjectGitHubItem, Place: gid.PlaceGitHub, Creates: true}
	specs[KindGitHubCreateIssue] = Spec{Subject: SubjectGitHubItem, Place: gid.PlaceGitHub, Creates: true}
	specs[KindGitHubAddToProject] = Spec{Subject: SubjectGitHubItem, Place: gid.PlaceGitHub}
	payloadType[GitHubCreate](KindGitHubCreateDraft, KindGitHubCreateIssue)
	payloadType[GitHubAddToProject](KindGitHubAddToProject)
}

// GitHubCreate is the payload of github.create_draft and github.create_issue.
type GitHubCreate struct {
	Project string `json:"project"` // "gh:PVT_…"
	Repo    string `json:"repo"`    // create_issue: "owner/name" (a repository of [github] repos)
	Title   string `json:"title"`
	Body    string `json:"body"`   // ends with the marker
	Marker  string `json:"marker"` // its random part (22 characters of [a-z2-7])
	// ItemName is what the item is called, for the outbox list (its title).
	ItemName string `json:"item_name"`
	By       string `json:"by"`
	Viewer   string `json:"viewer"`
	From     string `json:"from"` // the desk task sent ("desk:…")
	// ServerAt is GitHub's time (the Date of its answers, RFC 3339) when it was first sent:
	// how far back an issue made by it can be (design 8 章「照合」).
	ServerAt string `json:"server_at"`
	// Cursor and Seen are how far the look for it got (the project's items from the end,
	// or the viewer's issues from the newest), to go on from at the next send.
	Cursor string `json:"cursor"`
	Seen   int    `json:"seen"`
}

// GitHubAddToProject is the payload of github.add_to_project.
type GitHubAddToProject struct {
	Project  string `json:"project"` // "gh:PVT_…"
	Content  string `json:"content"` // the issue made ("gh:I_…")
	Repo     string `json:"repo"`
	Number   int    `json:"number"`
	Marker   string `json:"marker"`
	ItemName string `json:"item_name"`
	By       string `json:"by"`
	Viewer   string `json:"viewer"`
	From     string `json:"from"`
}

// The bounds of what is sent (design 8 章).
const (
	MaxGitHubTitle = 256   // characters of a title
	MaxGitHubNotes = 60000 // characters of the desk task's notes
	MaxGitHubBody  = 65536 // characters of the whole body (GitHub's bound)
	maxChecklist   = 200   // characters of a checklist line's name
	markerOpen     = "<!-- asagao:send:"
	markerClose    = " -->"
	maxDepthIndent = 8
)

// The refusals of what is sent.
var (
	ErrGitHubTitle = errors.New("the title is empty, or longer than 256 characters")
	ErrGitHubNotes = errors.New("the notes are longer than 60,000 characters")
	ErrGitHubBody  = errors.New("the body is longer than 65,536 characters")
)

// GitHubMarker is the marker of random part r, put at the end of a body: an HTML comment,
// not shown by GitHub (but seen when the body is edited).
func GitHubMarker(r string) string { return markerOpen + r + markerClose }

// HasGitHubMarker reports whether body ends with the marker of r (what GitHub keeps of a
// body sent: its line endings may differ, trailing spaces may go).
func HasGitHubMarker(body, r string) bool {
	if !gid.IsRandom22(r) {
		return false
	}
	return strings.HasSuffix(strings.TrimRight(body, " \t\r\n"), GitHubMarker(r))
}

// WithoutGitHubMarker is body, read from GitHub, without the marker it ends with (any
// send's), as it is shown; one without a marker is itself.
func WithoutGitHubMarker(body string) string {
	s := strings.TrimRight(body, " \t\r\n")
	i := strings.LastIndex(s, markerOpen)
	if i < 0 {
		return body
	}
	if r := strings.TrimSuffix(s[i+len(markerOpen):], markerClose); !HasGitHubMarker(s, r) {
		return body
	}
	return strings.TrimRight(s[:i], " \t\r\n")
}

// StripGitHubMarkers takes every "<!-- asagao:send:" out of s (case not minded), so that a
// marker written in a desk task's notes (by hand, or by an agent) cannot pass for the
// marker of another send. What is left has nothing oneline.Seen would leave out: a marker
// taken out may put a joiner or a selector out of its place, and the store's reads would
// drop that one after the text was checked.
func StripGitHubMarkers(s string) string {
	for range maxStripRounds {
		next := oneline.Seen(stripMarkers(s))
		if next == s {
			return s
		}
		s = next
	}
	// made to go round and round: without any joiner or selector, once is enough
	return stripMarkers(strings.Map(func(r rune) rune {
		if oneline.Hidden(r) || oneline.Placed(r) {
			return -1
		}
		return r
	}, s))
}

// maxStripRounds bounds StripGitHubMarkers, each round of which reads the text once.
const maxStripRounds = 8

// stripMarkers is s without any markerOpen, nor one made by taking out another, in one
// pass. ASCII letters' case is not minded, and the bytes of s are compared as they are
// (strings.ToLower would move them: invalid UTF-8 grows, "İ" shrinks).
func stripMarkers(s string) string {
	lower := func(b byte) byte {
		if 'A' <= b && b <= 'Z' {
			return b + 'a' - 'A'
		}
		return b
	}
	ends := func(b []byte) bool {
		if len(b) < len(markerOpen) {
			return false
		}
		b = b[len(b)-len(markerOpen):]
		for i := len(b) - 1; i >= 0; i-- {
			if lower(b[i]) != markerOpen[i] {
				return false
			}
		}
		return true
	}
	out := make([]byte, 0, len(s))
	for i := range len(s) {
		if out = append(out, s[i]); ends(out) {
			out = out[:len(out)-len(markerOpen)]
		}
	}
	return string(out)
}

// GitHubChecklistItem is a line of the checklist a desk task's subtasks become.
type GitHubChecklistItem struct {
	Name  string
	Done  bool
	Depth int // 0 for a subtask, 1 for its subtask, …
}

// CheckGitHubTitle checks a title to send (ErrGitHubTitle): one line, 1-256 characters.
func CheckGitHubTitle(s string) error {
	if strings.TrimSpace(s) == "" || utf8.RuneCountInString(s) > MaxGitHubTitle || !utf8.ValidString(s) {
		return ErrGitHubTitle
	}
	return nil
}

// GitHubTitle is a desk task's name as a title: one line, without control characters.
// The spaces inside are kept (oneline.Fold, not oneline.String): it is the text sent.
func GitHubTitle(name string) string { return strings.TrimSpace(oneline.Fold(name)) }

// cleanNotes drops the control characters of notes (oneline.Filter) but line breaks and tabs.
func cleanNotes(s string) string {
	return oneline.Filter(s, func(r rune) bool { return r != '\n' && r != '\r' && r != '\t' && oneline.Dropped(r) })
}

// GitHubNotes are a desk task's notes as GitHubBody has them.
func GitHubNotes(notes string) string {
	return strings.TrimRight(StripGitHubMarkers(cleanNotes(notes)), " \t\r\n")
}

// GitHubChecklistName is a subtask's name as GitHubBody has it.
func GitHubChecklistName(name string) string {
	name = strings.TrimSpace(StripGitHubMarkers(oneline.Fold(name))) // folded first: a tab is not a way round
	if r := []rune(name); len(r) > maxChecklist {
		name = string(r[:maxChecklist-1]) + "…"
	}
	return name
}

// GitHubBody is the body of what a desk task is sent as: its notes (Markdown as they
// are), its subtasks as a checklist, the signature (of an agent; "" for none) and the
// marker of r last. Markers in the notes and the names are taken out first.
func GitHubBody(notes string, list []GitHubChecklistItem, signature, r string) (string, error) {
	notes = GitHubNotes(notes)
	if utf8.RuneCountInString(notes) > MaxGitHubNotes {
		return "", ErrGitHubNotes
	}
	var parts []string
	if strings.TrimSpace(notes) != "" {
		parts = append(parts, notes)
	}
	if len(list) > 0 {
		var b strings.Builder
		for i, it := range list {
			if i > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(strings.Repeat("  ", min(max(it.Depth, 0), maxDepthIndent)))
			if it.Done {
				b.WriteString("- [x] ")
			} else {
				b.WriteString("- [ ] ")
			}
			b.WriteString(GitHubChecklistName(it.Name))
		}
		parts = append(parts, b.String())
	}
	if signature != "" {
		parts = append(parts, signature)
	}
	parts = append(parts, GitHubMarker(r))
	body := strings.Join(parts, "\n\n")
	if utf8.RuneCountInString(body) > MaxGitHubBody {
		return "", ErrGitHubBody
	}
	return body, nil
}

// GitHubEditableBody is body (a send's, ending with the marker of r) as a person changes
// it (Issue #294 design-fields.md 3 章): without its marker, and without any other one. The
// first line's indent stays (it makes a code block: what is shown is what is sent).
func GitHubEditableBody(body, r string) string {
	body = strings.TrimRight(body, " \t\r\n")
	if gid.IsRandom22(r) {
		body = strings.TrimSuffix(body, GitHubMarker(r))
	}
	body = strings.TrimRight(StripGitHubMarkers(body), " \t\r\n")
	for { // blank lines first go
		line, rest, ok := strings.Cut(body, "\n")
		if !ok || strings.TrimSpace(line) != "" {
			return body
		}
		body = rest
	}
}

// GitHubMarkedBody is text, a body a person wrote, as it is sent: its markers and control
// characters (but line breaks and tabs) taken out, the marker of r put back last; the
// whole is at most MaxGitHubBody characters (ErrGitHubBody).
func GitHubMarkedBody(text, r string) (string, error) {
	text = strings.TrimSpace(StripGitHubMarkers(cleanNotes(text)))
	body := GitHubMarker(r)
	if text != "" {
		body = text + "\n\n" + body
	}
	if utf8.RuneCountInString(body) > MaxGitHubBody || !utf8.ValidString(body) {
		return "", ErrGitHubBody
	}
	return body, nil
}

// githubRepo is "owner/name" (settings.ValidGitHubRepo's form).
var githubRepo = regexp.MustCompile(`^[A-Za-z0-9-]{1,39}/[A-Za-z0-9._-]{1,100}$`)

// ValidGitHubRepo reports whether s is "owner/name" (a name of only dots is refused).
func ValidGitHubRepo(s string) bool {
	if !githubRepo.MatchString(s) {
		return false
	}
	return strings.Trim(s[strings.IndexByte(s, '/')+1:], ".") != ""
}

// GitHubItemName is what GitHub's entry op is about, as it was queued (its item_name).
func GitHubItemName(op Op) string {
	name, _ := op.Payload["item_name"].(string)
	return name
}

// GitHubViewer is GitHub's account GitHub's entry op was queued for ("" for none known).
func GitHubViewer(op Op) string {
	v, _ := op.Payload["viewer"].(string)
	return v
}

// checkGitHubSend checks the payload of a send's entry (CheckGitHubOnly).
func checkGitHubSend(op Op, bad func(string) error) error {
	if !gid.IsGitHubNew(op.TaskGID) {
		return bad("task_gid " + strconv.Quote(op.TaskGID) + " is not a placeholder")
	}
	switch op.Kind {
	case KindGitHubCreateDraft, KindGitHubCreateIssue:
		p, err := PayloadOf[GitHubCreate](op)
		if err != nil {
			return bad(err.Error())
		}
		if !gid.IsGitHub(p.Project) {
			return bad("project " + strconv.Quote(p.Project))
		}
		if (op.Kind == KindGitHubCreateIssue) != (p.Repo != "") || (p.Repo != "" && !ValidGitHubRepo(p.Repo)) {
			return bad("repo " + strconv.Quote(p.Repo))
		}
		if CheckGitHubTitle(p.Title) != nil || strings.ContainsFunc(p.Title, unicode.IsControl) {
			return bad("title")
		}
		if !HasGitHubMarker(p.Body, p.Marker) || utf8.RuneCountInString(p.Body) > MaxGitHubBody || !utf8.ValidString(p.Body) {
			return bad("body or marker")
		}
		if !gid.IsDesk(p.From) {
			return bad("from " + strconv.Quote(p.From))
		}
	case KindGitHubAddToProject:
		p, err := PayloadOf[GitHubAddToProject](op)
		if err != nil {
			return bad(err.Error())
		}
		if !gid.IsGitHub(p.Project) || !gid.IsGitHub(p.Content) {
			return bad("project or content")
		}
		if !gid.IsDesk(p.From) || !gid.IsRandom22(p.Marker) {
			return bad("from or marker")
		}
	}
	return nil
}
