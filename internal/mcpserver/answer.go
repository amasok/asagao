package mcpserver

import (
	"context"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/termsafe"
)

// What the tools' answers have in common (Issue #385): an answer embeds the parts it has,
// where their keys go in its JSON, and addTool finds them by the interfaces below. A field
// of the same name written by hand is not seen by addTool (TestAnswersEmbedTheirParts).

// answerNote is an answer's note, left out when there is none.
type answerNote struct {
	Note string `json:"note,omitempty"`
}

func (a *answerNote) notePart() *string { return &a.Note }

// answerNoteAlways is the note of an answer that always has one.
type answerNoteAlways struct {
	Note string `json:"note"`
}

func (a *answerNoteAlways) notePart() *string { return &a.Note }

// answerSent says whether what was written reached Asana (or GitHub).
type answerSent struct {
	Sent bool `json:"sent"`
}

func (a *answerSent) setSent(sent bool) { a.Sent = sent }

// answerApproval says that the call's writes wait for the user's approval in the TUI
// (Issue #246): nothing was sent. Left out when they do not.
type answerApproval struct {
	AwaitingApproval bool   `json:"awaiting_approval,omitempty"`
	ApprovalID       string `json:"approval_id,omitempty"`
	// Fingerprint is its first 12 digits.
	Fingerprint string `json:"fingerprint,omitempty"`
	// Lane is the lane of the approval (Issue #303; absent for none).
	Lane string `json:"lane,omitempty"`
}

func (a *answerApproval) approvalPart() *answerApproval { return a }

// notedAnswer is an answer with a note.
type notedAnswer interface{ notePart() *string }

// awaitingAnswer is the answer of a tool whose writes may wait for approval.
type awaitingAnswer interface {
	notedAnswer
	setSent(bool)
	approvalPart() *answerApproval
}

// markAwaiting says in out (a pointer to the answer) that the call of ctx queued its
// writes awaiting approval. Nothing when it queued none, or out is not an awaitingAnswer.
func (s *Server) markAwaiting(ctx context.Context, out any) {
	if s.App == nil {
		return
	}
	call, ok := s.App.ApprovalOf(ctx)
	if !ok {
		return
	}
	a, ok := out.(awaitingAnswer)
	if !ok {
		return
	}
	*a.approvalPart() = answerApproval{AwaitingApproval: true, ApprovalID: call.ID,
		Fingerprint: approval.ShortFingerprint(call.Fingerprint), Lane: call.Lane}
	a.setSent(false)
	note := a.notePart()
	*note = addNote(*note, tNoteAwaitingApproval.In(s.Lang))
}

// cleanNote drops the terminal control characters from the note of out (a pointer to the
// answer): a note can say an error with text from outside (i18n.Message(err)), and JSON
// leaves DEL, the C1 controls and bidi characters as they are (Issue #201).
func cleanNote(out any) {
	if a, ok := out.(notedAnswer); ok {
		note := a.notePart()
		*note = termsafe.String(*note)
	}
}

// withAuditNote adds note to a tool's answer: to its error, else to its output's note,
// else as a text of its own after the output's JSON.
func withAuditNote[Out any](res *mcp.CallToolResult, out Out, err error, note string) (*mcp.CallToolResult, Out, error) {
	if err != nil {
		return res, out, &localizedError{msg: err.Error() + "\n" + note, err: err}
	}
	if res != nil && res.IsError {
		res.Content = append(res.Content, &mcp.TextContent{Text: note})
		return res, out, nil
	}
	if a, ok := any(&out).(notedAnswer); ok {
		n := a.notePart()
		*n = addNote(*n, note)
		return res, out, nil
	}
	if res == nil {
		res = &mcp.CallToolResult{}
	}
	if res.Content == nil {
		b, jerr := json.Marshal(out)
		if jerr == nil {
			res.Content = []mcp.Content{&mcp.TextContent{Text: string(b)}}
		}
	}
	res.Content = append(res.Content, &mcp.TextContent{Text: note})
	return res, out, nil
}

// errorAnswer is a call refused with text.
func errorAnswer(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

// refuseByName is the answer to a call the server refuses before the tool runs (err: why):
// nothing is written, and a call of a tool that writes to Asana or GitHub gets its refused
// line. more is said after the error ("" for nothing). record: a line also for a tool that
// makes none of its own (auditDone).
func (s *Server) refuseByName(ctx context.Context, call *mcp.CallToolRequest, err error, more string, record bool) *mcp.CallToolResult {
	tool := call.Params.Name
	notes := &auditNotes{}
	ctx = s.auditCall(ctx, tool, s.Lane, notes)
	text := localize(s.Lang, err).Error()
	if more != "" {
		text += " " + more
	}
	if _, remote := remoteWriteTools[tool]; !remote && record {
		s.refused(ctx, tool, "", call, err, nil)
	}
	if note := s.auditDone(ctx, tool, call, nil, err, notes); note != "" {
		text += "\n" + note
	}
	return errorAnswer(text)
}
