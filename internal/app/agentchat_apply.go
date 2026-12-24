package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/domain/agentchat"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// The proposals of a saved conversation's turn, and making them on the desk (Issue #262,
// openspec/changes/archive/2026-12-15-agent-chat design-proposals.md 2・3 章, design.md 4 章): the TUI, the
// CLI's `chat apply` and MCP's apply_agent_chat_proposals all go through here. What is
// made is local-only (Desk.CreateTask, Desk.AddComment): nothing goes in the outbox.
// Where a proposal goes must be in the conversation's material, made again just before
// (not what the answer says). A proposal made is marked in the turn's applied, reserved
// first, so that two calls at once make it once.

// ProposalApplyingFor is how long a reservation without its gid is taken to be one being
// made; an older one was left by a process that stopped, and is matched with what is on
// the desk (design.md 4 章).
const ProposalApplyingFor = 10 * time.Minute

// Proposals are the use cases on the proposals, written as By.
type Proposals struct {
	Chats AgentChatStore
	Query Query
	Desk  *Desk
	Clock Clock
	By    string
	// Lang is the language of what is written (the end line, a memo task's name).
	Lang i18n.Lang

	// The material last made, for the reads of the turns of one conversation (Apply makes
	// it again).
	matChat string
	mat     AskMaterial
	matErr  error
}

// Proposals is the use cases on the proposals, written as WithDesk said.
func (u *UseCases) Proposals(clock Clock, l i18n.Lang) *Proposals {
	return &Proposals{Chats: u.ports.AgentChats, Query: u.Query(), Desk: u.Desk(clock), Clock: clock, By: u.deskBy, Lang: l}
}

// ProposalState is a proposal with where it goes and whether it was made.
type ProposalState struct {
	agentchat.Proposal
	// Placeable: where it goes is in the material (else Reason says why).
	Placeable bool   `json:"placeable"`
	Reason    string `json:"reason,omitempty"`
	// PlaceGID and PlaceName are where it goes: the target when the proposal names none.
	PlaceGID  string `json:"place_gid"`
	PlaceName string `json:"place_name"`
	// PlaceSection: it goes in a section of the project (not under a task).
	PlaceSection bool `json:"place_section,omitempty"`
	// Applied are the gids it was made as (this proposal: its number and its hash).
	Applied []string `json:"applied,omitempty"`
	// Applying: a reservation without its gid younger than ProposalApplyingFor.
	Applying bool `json:"applying,omitempty"`
	// Hash is the proposal's hash (agentchat.Proposal.Hash).
	Hash string `json:"hash"`
}

// TurnProposals are the proposals of one turn.
type TurnProposals struct {
	Chat readmodel.AgentChatSummary `json:"chat"`
	Turn int                        `json:"turn"`
	// Source, BadLines, UnknownKinds, Skipped and Over are agentchat.Parsed's.
	Source       agentchat.Source `json:"source"`
	BadLines     int              `json:"bad_lines,omitempty"`
	UnknownKinds int              `json:"unknown_kinds,omitempty"`
	Skipped      int              `json:"skipped,omitempty"`
	Over         int              `json:"over,omitempty"`
	Items        []ProposalState  `json:"proposals"`
	// MaterialErr says why the material could not be made (then nothing is placeable).
	MaterialErr string `json:"material_error,omitempty"`
}

// Read is the proposals of turn turn (0: the last) of conversation chat, each checked
// against the material made again now. With reconcile, the reservations older than
// ProposalApplyingFor are matched first (their gid filled in, or taken away).
func (p *Proposals) Read(ctx context.Context, chat string, turn int, reconcile bool) (TurnProposals, error) {
	chats := &AgentChats{Store: p.Chats, Clock: p.Clock, By: p.By}
	ch, err := chats.Get(ctx, chat)
	if err != nil {
		return TurnProposals{}, err
	}
	t, err := chatTurn(ch, turn)
	if err != nil {
		return TurnProposals{}, err
	}
	applied, err := parseApplied(t.Applied)
	if err != nil {
		return TurnProposals{}, err
	}
	if reconcile {
		if applied, err = p.reconcile(ctx, ch.ID, t.Seq, applied); err != nil {
			return TurnProposals{}, err
		}
	}
	return p.check(ctx, ch, t, applied), nil
}

// chatTurn is turn n (0: the last) of ch.
func chatTurn(ch readmodel.AgentChat, n int) (readmodel.AgentChatTurn, error) {
	if len(ch.TurnList) == 0 {
		return readmodel.AgentChatTurn{}, i18n.Errorf(tProposalNoTurns, ch.ID)
	}
	if n == 0 {
		return ch.TurnList[len(ch.TurnList)-1], nil
	}
	for _, t := range ch.TurnList {
		if t.Seq == n {
			return t, nil
		}
	}
	return readmodel.AgentChatTurn{}, i18n.Errorf(tProposalNoTurn, ch.ID, n)
}

// parseApplied reads a turn's applied ("" and "[]": none).
func parseApplied(raw string) ([]readmodel.AgentChatApplied, error) {
	var list []readmodel.AgentChatApplied
	if strings.TrimSpace(raw) == "" {
		return list, nil
	}
	if err := termsafe.Unmarshal([]byte(raw), &list); err != nil {
		return nil, err
	}
	return list, nil
}

// material is the gids a proposal of ch may go to, made again now (design-proposals.md
// 3 章), with their names.
func (p *Proposals) material(ctx context.Context, ch readmodel.AgentChat) (AskMaterial, error) {
	if p.matChat != ch.ID {
		p.mat, p.matErr = p.makeMaterial(ctx, ch)
		p.matChat = ch.ID
	}
	return p.mat, p.matErr
}

func (p *Proposals) makeMaterial(ctx context.Context, ch readmodel.AgentChat) (AskMaterial, error) {
	in := AskInput{Scope: AskScope(ch.Scope), Question: "?", For: AskForCommand}
	switch in.Scope {
	case AskScopeProject:
		in.Project = ch.TargetGID
	case AskScopeMarked: // the tasks that are left are the material
		in.Marked = ch.MarkedGIDs
	default:
		in.Task = ch.TargetGID
	}
	res, err := p.Query.AskText(ctx, p.Lang, in)
	if err != nil {
		return AskMaterial{}, err
	}
	if res.Target != ch.TargetGID { // a project's name that is now another's
		return AskMaterial{}, i18n.Errorf(tChatOther, ch.ID, ch.Scope, ch.TargetGID)
	}
	return res.Material, nil
}

// check is the proposals of turn t of ch with where they go and what was made of them.
func (p *Proposals) check(ctx context.Context, ch readmodel.AgentChat, t readmodel.AgentChatTurn, applied []readmodel.AgentChatApplied) TurnProposals {
	parsed := agentchat.Parse(t.Answer)
	out := TurnProposals{Chat: ch.AgentChatSummary, Turn: t.Seq, Source: parsed.Source, BadLines: parsed.BadLines,
		UnknownKinds: parsed.UnknownKinds, Skipped: parsed.Skipped, Over: parsed.Over, Items: []ProposalState{}}
	if len(parsed.Proposals) == 0 {
		return out
	}
	mat, err := p.material(ctx, ch)
	if err != nil {
		out.MaterialErr = termsafe.String(i18n.Message(p.Lang, err))
	}
	tasks, sections := map[string]bool{}, map[string]bool{}
	for _, g := range mat.Tasks {
		tasks[g] = true
	}
	for _, g := range mat.Sections {
		sections[g] = true
	}
	now := p.Clock()
	for _, pr := range parsed.Proposals {
		st := ProposalState{Proposal: pr, Hash: pr.Hash(), PlaceGID: pr.Place}
		switch {
		case err != nil:
			st.Reason = tProposalNoMaterial.F(p.Lang, out.MaterialErr)
		case pr.Place == "" && (ch.Scope == string(AskScopeMarked) || agentchat.IsMarkedTarget(ch.TargetGID)):
			st.Reason = tProposalNoPlace.In(p.Lang) // none of the marked tasks is the default
		case pr.Place == "":
			st.Placeable, st.PlaceGID, st.PlaceName = true, ch.TargetGID, ch.TargetName
		case tasks[pr.Place]:
			st.Placeable, st.PlaceName = true, mat.Names[pr.Place]
		case pr.Kind == agentchat.KindSubtask && ch.Scope == string(AskScopeProject) && sections[pr.Place]:
			st.Placeable, st.PlaceName, st.PlaceSection = true, mat.Names[pr.Place], true
		default:
			st.Reason = tProposalNotPlace.In(p.Lang)
		}
		st.PlaceName = desk.OneLine(st.PlaceName)
		for _, a := range applied {
			if a.N != pr.N || a.Hash != st.Hash {
				continue
			}
			if a.GID != "" {
				st.Applied = append(st.Applied, a.GID)
			} else if !reservationStale(a, now) {
				st.Applying = true
			}
		}
		out.Items = append(out.Items, st)
	}
	return out
}

// reservationStale reports whether reservation a (no gid) is older than
// ProposalApplyingFor (or has no time it can be read by).
func reservationStale(a readmodel.AgentChatApplied, now time.Time) bool {
	at, err := time.Parse(time.RFC3339Nano, a.At)
	return err != nil || now.Sub(at) >= ProposalApplyingFor
}

// footerNeedles are what a thing made from proposal n of turn seq of chat ends with, in
// both languages, as they are found on the desk: up to the " (" of the date.
func footerNeedles(chat string, seq, n int) []string {
	return []string{
		tProposalFooter.F(i18n.Ja, chat, seq, n) + " (",
		tProposalFooter.F(i18n.En, chat, seq, n) + " (",
	}
}

// reconcile matches the reservations of turn seq of chat older than ProposalApplyingFor
// with the desk (design.md 4 章): one whose proposal's end line is on a local-only task or
// comment that the reservation's writer made in the ProposalApplyingFor after it gets its
// gid (the line alone can be written by anyone, Issue #427); the others are taken away, so
// that the proposal can be made again. Nobody is asked.
func (p *Proposals) reconcile(ctx context.Context, chat string, seq int, applied []readmodel.AgentChatApplied) ([]readmodel.AgentChatApplied, error) {
	now := p.Clock()
	found := map[int]string{} // index in applied → gid ("" none)
	for i, a := range applied {
		if a.GID != "" || !reservationStale(a, now) {
			continue
		}
		found[i] = ""
		at, err := time.Parse(time.RFC3339Nano, a.At)
		if err != nil {
			continue // when it was being made is not known: anything could be taken for it
		}
		g, err := p.Chats.DeskHolding(ctx, a.By, at, at.Add(ProposalApplyingFor), footerNeedles(chat, seq, a.N))
		if err != nil {
			return nil, err
		}
		found[i] = g
	}
	if len(found) == 0 {
		return applied, nil
	}
	var out []readmodel.AgentChatApplied
	err := p.Chats.UpdateAgentChatApplied(ctx, chat, seq, func(list []readmodel.AgentChatApplied) ([]readmodel.AgentChatApplied, error) {
		out = list[:0:0]
		for _, a := range list {
			if a.GID == "" && reservationStale(a, now) {
				g, ok := "", false
				for i, b := range applied {
					if b.GID == "" && b.N == a.N && b.Hash == a.Hash && b.At == a.At {
						g, ok = found[i]
						break
					}
				}
				if !ok {
					// a reservation this read did not see: matched at the next read
					out = append(out, a)
					continue
				}
				if g == "" {
					continue // not made: taken away
				}
				a.GID = g
			}
			out = append(out, a)
		}
		return out, nil
	})
	if errors.Is(err, readmodel.ErrNotFound) {
		return nil, i18n.Errorf(tChatNotFound, chat)
	}
	return out, err
}

// ApplyInput is what to make.
type ApplyInput struct {
	Chat string
	// Turn is the turn's number (0: the last).
	Turn int
	// Pick are the proposals' numbers.
	Pick []int
	// DryRun checks only: nothing is written.
	DryRun bool
	// Again makes again those made already (the TUI and the CLI, after asking).
	Again bool
	// Strict makes nothing when one picked cannot be made (not placeable, made already,
	// being made), and takes at most agentchat.MaxPick (MCP, design-proposals.md 4 章).
	Strict bool
	// Names are the names the user wrote again (the TUI's e, design-tui.md 3 章), by the
	// proposal's number: a subtask's name (cleaned as the block's, agentchat.Name), a memo's
	// first line (cleaned on one line, the memo then cut as the block's text: a first line
	// longer than a name is not cut to one). One that comes out empty is not taken. The
	// proposal is still marked in applied by its own hash.
	Names map[int]string
	// Bodies are the texts the user wrote again (the editor of the TUI's e, openspec/changes/
	// tui-verbs design-5.md 3 章), by the proposal's number, whole: a subtask's notes, a
	// memo's text (then Names is not looked at). Cleaned as the block's (agentchat.Clean);
	// one longer than agentchat.MaxText characters, or a memo's that comes out empty, is
	// refused before anything is made (never cut: the user wrote it). The end line is added
	// to it, and applied keeps the proposal's own hash, as for Names.
	Bodies map[int]string
}

// CheckBody is a text the user wrote for a proposal of kind, as it is kept: refused when
// it is too long, or empty for a memo (a subtask may have no notes).
func CheckBody(kind agentchat.Kind, body string) (string, error) {
	body = strings.TrimSpace(agentchat.Clean(body))
	if n := utf8.RuneCountInString(body); n > agentchat.MaxText {
		return "", i18n.Errorf(tProposalBodyLong, agentchat.MaxText, n)
	}
	if body == "" && kind == agentchat.KindMemo {
		return "", i18n.Errorf(tProposalBodyEmpty)
	}
	return body, nil
}

// rewritten is st with the name and the text the user wrote (in.Names, in.Bodies).
func rewritten(st ProposalState, in ApplyInput) (ProposalState, error) {
	body, ok := in.Bodies[st.N]
	if !ok {
		return renamed(st, in.Names), nil
	}
	body, err := CheckBody(st.Kind, body)
	if err != nil {
		return st, err
	}
	if st.Kind != agentchat.KindMemo {
		st = renamed(st, in.Names)
	}
	st.Text = body
	return st, nil
}

// renamed is st with the name the user wrote (ApplyInput.Names), if any.
func renamed(st ProposalState, names map[int]string) ProposalState {
	name, ok := names[st.N]
	if !ok {
		return st
	}
	if st.Kind == agentchat.KindMemo {
		first := strings.TrimSpace(desk.OneLine(agentchat.Clean(name)))
		if first == "" {
			return st
		}
		if _, rest, more := strings.Cut(st.Text, "\n"); more {
			first += "\n" + rest
		}
		st.Text = agentchat.Text(first)
		return st
	}
	if name = agentchat.Name(name); name != "" {
		st.Name = name
	}
	return st
}

// ProposalMade is a proposal made.
type ProposalMade struct {
	N    int            `json:"n"`
	Kind agentchat.Kind `json:"kind"`
	GID  string         `json:"gid"`
	Name string         `json:"name"`
	// PlacedOn is the gid of where it went (a task, a section, the project).
	PlacedOn string `json:"placed_on"`
}

// ProposalNotMade is a proposal picked that was not made, and why.
type ProposalNotMade struct {
	N      int    `json:"n"`
	Reason string `json:"reason"`
}

// ApplyResult is what Apply did (with DryRun: what it would do).
type ApplyResult struct {
	TurnProposals
	// Picked are the proposals picked, in the order given.
	Picked []ProposalState `json:"picked"`
	Made   []ProposalMade  `json:"made"`
	// NotMade are those that could not be made: refused before (not placeable, made
	// already) or failed while being made.
	NotMade []ProposalNotMade `json:"not_made"`
}

// Apply makes the proposals in.Pick of the turn (design-proposals.md 2 章): one by one,
// going on after one that fails. Each is reserved in the turn's applied first, its gid
// filled in once made, the reservation taken away when it fails.
func (p *Proposals) Apply(ctx context.Context, in ApplyInput) (ApplyResult, error) {
	p.matChat = ""                                       // the material made again, just before (design-proposals.md 3 章)
	tp, err := p.Read(ctx, in.Chat, in.Turn, !in.DryRun) // a dry run writes nothing
	if err != nil {
		return ApplyResult{}, err
	}
	res := ApplyResult{TurnProposals: tp, Picked: []ProposalState{}, Made: []ProposalMade{}, NotMade: []ProposalNotMade{}}
	if err := checkPick(in, len(tp.Items)); err != nil {
		return ApplyResult{}, err
	}
	var refused []ProposalNotMade
	var todo []ProposalState
	for _, n := range in.Pick {
		st := tp.Items[n-1]
		res.Picked = append(res.Picked, st)
		if why := p.refusal(st, in.Again); why != "" {
			refused = append(refused, ProposalNotMade{N: n, Reason: why})
			continue
		}
		wrote, err := rewritten(st, in)
		if err != nil {
			refused = append(refused, ProposalNotMade{N: n, Reason: i18n.Message(p.Lang, err)})
			continue
		}
		todo = append(todo, wrote)
	}
	if in.Strict && len(refused) > 0 {
		return ApplyResult{}, p.refusedErr(refused)
	}
	res.NotMade = append(res.NotMade, refused...)
	if in.DryRun || len(todo) == 0 {
		return res, nil
	}
	todo, refused, err = p.reserve(ctx, tp, todo, in)
	if err != nil {
		return ApplyResult{}, err
	}
	res.NotMade = append(res.NotMade, refused...)
	day := p.Clock().Format("2006-01-02")
	// the reservations are filled or taken away even when ctx was canceled meanwhile
	// (Ctrl-C, the MCP call canceled), so that none waits 10 minutes for nothing
	keep := context.WithoutCancel(ctx)
	for _, st := range todo {
		made, err := p.make(ctx, tp, st, day)
		if err != nil {
			p.release(keep, tp, st)
			res.NotMade = append(res.NotMade, ProposalNotMade{N: st.N, Reason: termsafe.String(i18n.Message(p.Lang, err))})
			continue
		}
		p.fill(keep, tp, st, made.GID)
		res.Made = append(res.Made, made)
	}
	return res, nil
}

// checkPick checks the numbers picked: each a proposal's, none twice, some; with Strict
// at most agentchat.MaxPick.
func checkPick(in ApplyInput, n int) error {
	if len(in.Pick) == 0 {
		return i18n.Errorf(tProposalPickNone)
	}
	if in.Strict && len(in.Pick) > agentchat.MaxPick {
		return i18n.Errorf(tProposalPickMax, agentchat.MaxPick)
	}
	for i, k := range in.Pick {
		if k < 1 || k > n {
			return i18n.Errorf(tProposalBadPick, k, n)
		}
		if slices.Contains(in.Pick[:i], k) {
			return i18n.Errorf(tProposalPickTwice, k)
		}
	}
	return nil
}

// refusal is why st is not made ("": it may be).
func (p *Proposals) refusal(st ProposalState, again bool) string {
	switch {
	case !st.Placeable:
		return st.Reason
	case st.Applying:
		return tProposalApplying.In(p.Lang)
	case len(st.Applied) > 0 && !again:
		return tProposalApplied.F(p.Lang, strings.Join(st.Applied, ", "))
	}
	return ""
}

// refusedErr is the error of a Strict call with proposals that cannot be made.
func (p *Proposals) refusedErr(refused []ProposalNotMade) error {
	parts := make([]string, len(refused))
	for i, r := range refused {
		parts[i] = tProposalRefusedItem.F(p.Lang, r.N, r.Reason)
	}
	return i18n.Errorf(tProposalRefused, strings.Join(parts, tProposalRefusedSep.In(p.Lang)))
}

// reserve adds a reservation for each of todo to the turn's applied, in one transaction
// begun with the write lock: one being made by another call (a reservation without its
// gid), or made meanwhile (unless in.Again), is not reserved. With in.Strict, nothing is
// reserved then, and the call is refused.
func (p *Proposals) reserve(ctx context.Context, tp TurnProposals, todo []ProposalState, in ApplyInput) (
	ok []ProposalState, refused []ProposalNotMade, err error) {
	at := p.Clock().UTC().Format(time.RFC3339Nano)
	by := p.By
	if by == "" {
		by = "cli"
	}
	err = p.Chats.UpdateAgentChatApplied(ctx, tp.Chat.ID, tp.Turn, func(list []readmodel.AgentChatApplied) ([]readmodel.AgentChatApplied, error) {
		ok, refused = nil, nil
		for _, st := range todo {
			why := ""
			for _, a := range list {
				if a.N != st.N || a.Hash != st.Hash {
					continue
				}
				if a.GID == "" {
					why = tProposalApplying.In(p.Lang)
					break
				}
				if !in.Again {
					why = tProposalApplied.F(p.Lang, a.GID)
				}
			}
			if why != "" {
				refused = append(refused, ProposalNotMade{N: st.N, Reason: why})
				continue
			}
			ok = append(ok, st)
		}
		if in.Strict && len(refused) > 0 {
			return nil, p.refusedErr(refused)
		}
		for _, st := range ok {
			list = append(list, readmodel.AgentChatApplied{N: st.N, Hash: st.Hash, By: by, At: at})
		}
		return list, nil
	})
	if errors.Is(err, readmodel.ErrNotFound) {
		return nil, nil, i18n.Errorf(tChatNotFound, tp.Chat.ID)
	}
	return ok, refused, err
}

// fill puts gid in the reservation of st. When it cannot be written (the conversation
// was deleted meanwhile), the reservation is matched at a later read.
func (p *Proposals) fill(ctx context.Context, tp TurnProposals, st ProposalState, gid string) {
	_ = p.Chats.UpdateAgentChatApplied(ctx, tp.Chat.ID, tp.Turn, func(list []readmodel.AgentChatApplied) ([]readmodel.AgentChatApplied, error) {
		for i, a := range list {
			if a.N == st.N && a.Hash == st.Hash && a.GID == "" {
				list[i].GID = gid
				break
			}
		}
		return list, nil
	})
}

// release takes away the reservation of st (nothing was made).
func (p *Proposals) release(ctx context.Context, tp TurnProposals, st ProposalState) {
	_ = p.Chats.UpdateAgentChatApplied(ctx, tp.Chat.ID, tp.Turn, func(list []readmodel.AgentChatApplied) ([]readmodel.AgentChatApplied, error) {
		for i, a := range list {
			if a.N == st.N && a.Hash == st.Hash && a.GID == "" {
				return slices.Delete(list, i, i+1), nil
			}
		}
		return list, nil
	})
}

// footer is the line what proposal st of the turn makes ends with.
func (p *Proposals) footer(tp TurnProposals, st ProposalState, day string) string {
	return tProposalFooter.F(p.Lang, tp.Chat.ID, tp.Turn, st.N) + tProposalFooterDay.F(p.Lang, day)
}

// withFooter is text, a blank line and the footer.
func withFooter(text, footer string) string {
	if strings.TrimSpace(text) == "" {
		return footer
	}
	return text + "\n\n" + footer
}

// memoNameChars is how much of a memo's first line names the task that holds it.
const memoNameChars = 40

// make makes proposal st (design-proposals.md 2 章).
func (p *Proposals) make(ctx context.Context, tp TurnProposals, st ProposalState, day string) (ProposalMade, error) {
	if st.PlaceGID == "" || agentchat.IsMarkedTarget(st.PlaceGID) {
		return ProposalMade{}, i18n.Errorf(tProposalNoPlace)
	}
	footer := p.footer(tp, st, day)
	project := tp.Chat.Scope == string(AskScopeProject)
	made := ProposalMade{N: st.N, Kind: st.Kind, Name: st.Name, PlacedOn: st.PlaceGID}
	var g string
	var err error
	switch {
	case st.Kind == agentchat.KindMemo && project && st.Place == "":
		// in the project: a task of its own, the memo its notes
		first, _, _ := strings.Cut(st.Text, "\n")
		head := []rune(desk.OneLine(first))
		made.Name = tProposalMemoName.F(p.Lang, string(head[:min(memoNameChars, len(head))]))
		g, err = p.Desk.CreateTask(ctx, desk.NewTask{ProjectGID: tp.Chat.TargetGID, Name: made.Name, NotesMD: withFooter(st.Text, footer)})
	case st.Kind == agentchat.KindMemo:
		made.Name = ""
		g, err = p.Desk.AddComment(ctx, st.PlaceGID, withFooter(st.Text, footer))
	case project && st.Place == "":
		g, err = p.Desk.CreateTask(ctx, desk.NewTask{ProjectGID: tp.Chat.TargetGID, Name: st.Name, NotesMD: withFooter(st.Text, footer)})
	case st.PlaceSection:
		g, err = p.Desk.CreateTask(ctx, desk.NewTask{ProjectGID: tp.Chat.TargetGID, SectionGID: st.Place, Name: st.Name, NotesMD: withFooter(st.Text, footer)})
	default:
		g, err = p.Desk.CreateTask(ctx, desk.NewTask{ParentGID: st.PlaceGID, Name: st.Name, NotesMD: withFooter(st.Text, footer)})
	}
	if err != nil {
		return ProposalMade{}, err
	}
	made.GID = g
	return made, nil
}
