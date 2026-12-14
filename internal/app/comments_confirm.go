package app

import (
	"context"
	"crypto/subtle"
	"errors"
	stdhtml "html"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// A comment seen before it is written (Issue #191, design 2 章): Plan returns the comment as
// it would be sent (its html_text, its links and mentions) with a confirm token, and Write
// with that token writes it only while it, and what it changes, are still those.

// The ops of a CommentOp.
const (
	CommentOpAdd    = "add"
	CommentOpEdit   = "edit"
	CommentOpDelete = "delete"
)

// commentConfirmVersion starts what a comment's confirm token is made from.
const commentConfirmVersion = "asagao-comment-confirm/1"

// What a comment's dry run says of who is notified (in English, as MCP's tools word it).
const (
	NotifyCommentAdd  = "followers of the task and the people mentioned are notified"
	NotifyCommentEdit = "the people newly mentioned are notified"
)

// CommentOp is a comment's add (GID: the task, MD), edit (GID: the comment, MD) or delete
// (GID: the comment).
type CommentOp struct {
	Op  string
	GID string
	MD  string
}

// CommentLink is a link of a comment: the text shown and where it goes. Asana: it goes to
// app.asana.com (Asana may make it a mention). UnsafeScheme: it does not go to http, https
// or mailto (javascript:, say).
type CommentLink struct {
	Text         string `json:"text"`
	Href         string `json:"href"`
	Asana        bool   `json:"asana,omitempty"`
	UnsafeScheme bool   `json:"unsafe_scheme,omitempty"`
}

// CommentMention is someone a comment mentions (a notification goes to them).
type CommentMention struct {
	GID  string `json:"gid"`
	Name string `json:"name"`
	Type string `json:"type"`
}

// CommentPlan is what a comment's add, edit or delete would write, and its confirm token.
// Text is the plain text Asana gets, BeforeText the comment's now (its Markdown for a
// local-only one). Nothing is cut: it is what is sent.
type CommentPlan struct {
	Op             string           `json:"op"`
	TaskGID        string           `json:"task_gid"`
	TaskName       string           `json:"task_name"`
	Projects       []string         `json:"projects"`
	CommentGID     string           `json:"comment_gid,omitempty"`
	BeforeHTMLText string           `json:"before_html_text,omitempty"`
	BeforeText     string           `json:"before_text,omitempty"`
	HTMLText       string           `json:"html_text,omitempty"`
	Text           string           `json:"text,omitempty"`
	Links          []CommentLink    `json:"links,omitempty"`
	Mentions       []CommentMention `json:"mentions,omitempty"`
	Notify         string           `json:"notify,omitempty"`
	LocalOnly      bool             `json:"local_only,omitempty"`
	Confirm        string           `json:"-"`

	// what a write with the token compares in its transaction
	mine   readmodel.CommentsMine
	expect readmodel.CommentExpect
}

// UnsafeLinks reports whether a link of p goes elsewhere than http, https or mailto.
func (p CommentPlan) UnsafeLinks() bool {
	for _, l := range p.Links {
		if l.UnsafeScheme {
			return true
		}
	}
	return false
}

// CommentConfirmStore is the part of the local cache a comment's dry run and its write
// with a confirm token need. *store.Store satisfies it.
type CommentConfirmStore interface {
	SyncedMeGID(ctx context.Context) (string, error)
	OwnComment(ctx context.Context, storyGID string) (readmodel.CommentState, error)
	CommentTarget(ctx context.Context, taskGID, me string) (readmodel.CommentTarget, error)
	UserNames(ctx context.Context, gids []string) (map[string]string, error)
	CommentConfirmsUsed(ctx context.Context, target string) (int, error)
	AddRichCommentLocalExpect(ctx context.Context, taskGID, text, htmlText string, author readmodel.UserRef, expect *readmodel.CommentsMine, now time.Time) (string, error)
	EditCommentLocalExpect(ctx context.Context, storyGID, text, htmlText string, expect *readmodel.CommentExpect, now time.Time) error
	DeleteCommentLocalExpect(ctx context.Context, storyGID string, expect *readmodel.CommentExpect, now time.Time) error
}

var (
	tCommentEmptyPlan = i18n.New("コメントが空です", "the comment is empty")
	tCommentOpUnknown = i18n.New("コメントの操作 %q はありません（add・edit・delete）", "there is no comment op %q (add, edit or delete)")
	errNoConfirmStore = errors.New("this store cannot check a comment's confirm token")
)

func (c *Comments) confirmStore() (CommentConfirmStore, error) {
	s, ok := c.Store.(CommentConfirmStore)
	if !ok {
		return nil, errNoConfirmStore
	}
	return s, nil
}

// Plan checks op as Add, Edit or Delete would (whose comment it is, that it is not empty
// nor too long, that the task is in the cache), and returns what it would write with its
// confirm token. Nothing is written.
func (c *Comments) Plan(ctx context.Context, op CommentOp) (CommentPlan, error) {
	if p := route(op.GID); p == gid.PlaceGitHub {
		return CommentPlan{}, readOnly{p}.refuse(op.GID)
	}
	switch op.Op {
	case CommentOpAdd, CommentOpEdit:
		if strings.TrimSpace(op.MD) == "" {
			return CommentPlan{}, i18n.Errorf(tCommentEmptyPlan)
		}
		if err := desk.CheckComment(op.MD); err != nil {
			return CommentPlan{}, err
		}
	case CommentOpDelete:
	default:
		return CommentPlan{}, i18n.Errorf(tCommentOpUnknown, op.Op)
	}
	st, err := c.confirmStore()
	if err != nil {
		return CommentPlan{}, err
	}
	var p CommentPlan
	var account string
	if route(op.GID) == gid.PlaceDesk {
		p, err = c.planDesk(ctx, op)
	} else {
		if account, err = st.SyncedMeGID(ctx); err == nil {
			p, err = c.planAsana(ctx, st, op)
		}
	}
	if err != nil {
		return CommentPlan{}, err
	}
	p.Op = op.Op
	var mentioned []CommentMention
	if op.Op != CommentOpDelete {
		line := ""
		if !p.LocalOnly { // an agent's Asana comment ends with the footer (Issue #248)
			if line, err = c.agentFooter(); err != nil {
				return CommentPlan{}, err
			}
		}
		if line != "" { // the footer counts in the length
			if err := desk.CheckComment(op.MD + "\n\n" + line); err != nil {
				return CommentPlan{}, err
			}
		}
		if p.HTMLText, p.Text, err = footedComment(c.Text, op.MD, line); err != nil {
			return CommentPlan{}, err
		}
		if strings.TrimSpace(p.Text) == "" {
			return CommentPlan{}, i18n.Errorf(tCommentEmptyPlan)
		}
		p.Links, mentioned = commentLinks(p.HTMLText)
		if p.Mentions, err = c.named(ctx, st, mentioned); err != nil {
			return CommentPlan{}, err
		}
	}
	if !p.LocalOnly {
		switch op.Op {
		case CommentOpAdd:
			p.Notify = NotifyCommentAdd
		case CommentOpEdit:
			_, before := commentLinks(p.BeforeHTMLText)
			if newMention(mentioned, before) {
				p.Notify = NotifyCommentEdit
			}
		}
	}
	// how many tokens op.GID (the task of an add, the comment of an edit or delete; what
	// the write records its token on) used: after a write with a token the next dry run
	// gives a new one, even when the comments are back to what they were (Issue #194)
	used, err := st.CommentConfirmsUsed(ctx, op.GID)
	if err != nil {
		return CommentPlan{}, err
	}
	p.mine.Used, p.expect.Used = used, used
	parts := []any{p.Op, p.TaskGID, p.CommentGID, account, p.expect.HTMLText, p.expect.Text, p.HTMLText, p.mine.Count, p.mine.Last, used}
	if p.LocalOnly && op.Op != CommentOpDelete { // kept as the Markdown itself
		parts = append(parts, op.MD)
	}
	p.Confirm = confirmHash(commentConfirmVersion, parts...)
	return p, nil
}

// planAsana is Plan's part for an Asana task or comment.
func (c *Comments) planAsana(ctx context.Context, st CommentConfirmStore, op CommentOp) (CommentPlan, error) {
	me, err := c.Store.Me(ctx)
	if err != nil {
		return CommentPlan{}, err
	}
	var p CommentPlan
	task := op.GID
	if op.Op != CommentOpAdd {
		now, err := st.OwnComment(ctx, op.GID)
		if err != nil {
			return CommentPlan{}, err
		}
		task, p.CommentGID = now.TaskGID, now.GID
		p.BeforeHTMLText, p.BeforeText = now.HTMLText, now.Text
		p.expect = readmodel.CommentExpect{Text: now.Text, HTMLText: now.HTMLText}
	}
	t, err := st.CommentTarget(ctx, task, me.GID)
	if err != nil {
		return CommentPlan{}, err
	}
	p.TaskGID, p.TaskName, p.Projects = t.TaskGID, t.TaskName, t.Projects
	if op.Op == CommentOpAdd {
		p.mine = t.Mine
	}
	return p, nil
}

// planDesk is Plan's part for a local-only task or comment.
func (c *Comments) planDesk(ctx context.Context, op CommentOp) (CommentPlan, error) {
	d, err := needDesk(c.Desk)
	if err != nil {
		return CommentPlan{}, err
	}
	if err := d.ready(); err != nil {
		return CommentPlan{}, err
	}
	p := CommentPlan{LocalOnly: true}
	task := op.GID
	if op.Op != CommentOpAdd {
		// checked as the edit or delete itself checks it (who wrote it, whether it was sent)
		now, err := d.Store.DeskCommentRecord(ctx, op.GID, d.By, op.Op == CommentOpEdit, d.Clock())
		if err != nil {
			return CommentPlan{}, err
		}
		task, p.CommentGID = now.TaskGID, now.GID
		p.BeforeHTMLText, _ = c.Text.Comment(now.TextMD)
		p.BeforeText = now.TextMD
		p.expect = readmodel.CommentExpect{Text: now.TextMD}
	}
	t, err := d.Store.DeskCommentTarget(ctx, task, d.By)
	if err != nil {
		return CommentPlan{}, err
	}
	p.TaskGID, p.TaskName, p.Projects = t.TaskGID, t.TaskName, t.Projects
	if op.Op == CommentOpAdd {
		p.mine = t.Mine
	}
	return p, nil
}

// named is mentions with the names the cache has for them.
func (c *Comments) named(ctx context.Context, st CommentConfirmStore, mentions []CommentMention) ([]CommentMention, error) {
	if len(mentions) == 0 {
		return nil, nil
	}
	gids := make([]string, len(mentions))
	for i, m := range mentions {
		gids[i] = m.GID
	}
	names, err := st.UserNames(ctx, gids)
	if err != nil {
		return nil, err
	}
	for i := range mentions {
		mentions[i].Name = names[mentions[i].GID]
	}
	return mentions, nil
}

// Write writes op. Without confirm, as Add, Edit or Delete. With confirm, only when it is
// the token of op as it is now (Plan), compared in constant time, and only while the
// comment (an edit, a delete) or the user's comments on the task (an add: one token adds
// once) are still what they were then, compared in the write's transaction: else nothing
// is written (ErrCommentConfirm). An empty confirm is refused, not taken as none.
func (c *Comments) Write(ctx context.Context, op CommentOp, confirm *string) (WriteResult, error) {
	if confirm == nil {
		switch op.Op {
		case CommentOpAdd:
			return c.Add(ctx, op.GID, op.MD)
		case CommentOpEdit:
			return c.Edit(ctx, op.GID, op.MD)
		case CommentOpDelete:
			return c.Delete(ctx, op.GID)
		}
		return WriteResult{}, i18n.Errorf(tCommentOpUnknown, op.Op)
	}
	given := strings.TrimSpace(*confirm)
	if given == "" {
		return WriteResult{}, i18n.Errorf(tConfirmEmpty, ErrCommentConfirm)
	}
	p, err := c.Plan(ctx, op)
	if err != nil {
		return WriteResult{}, err
	}
	if p.Confirm == "" || subtle.ConstantTimeCompare([]byte(p.Confirm), []byte(given)) != 1 {
		return WriteResult{}, ErrCommentConfirm
	}
	// the write uses the token up (Issue #194): given again, it is refused even when what
	// it was made from comes back (the comment it added deleted); a new dry run gives
	// another token (Plan counts the tokens used)
	p.mine.Token, p.expect.Token = p.Confirm, p.Confirm
	r, err := c.writeChecked(ctx, op, p)
	if errors.Is(err, readmodel.ErrCommentChanged) {
		return WriteResult{}, ErrCommentConfirm
	}
	return r, err
}

// writeChecked writes op as p planned it, while what p's token was made from is there.
func (c *Comments) writeChecked(ctx context.Context, op CommentOp, p CommentPlan) (WriteResult, error) {
	if p.LocalOnly {
		d, err := needDesk(c.Desk)
		if err != nil {
			return WriteResult{}, err
		}
		switch op.Op {
		case CommentOpAdd:
			g, err := d.addComment(ctx, op.GID, op.MD, &p.mine)
			if err != nil {
				return WriteResult{}, err
			}
			return wroteTo(op.GID, g), nil
		case CommentOpEdit:
			if err := d.editComment(ctx, op.GID, op.MD, &p.expect); err != nil {
				return WriteResult{}, err
			}
		default:
			if _, err := d.deleteComment(ctx, op.GID, &p.expect); err != nil {
				return WriteResult{}, err
			}
		}
		return wroteTo(op.GID, op.GID), nil
	}
	st, err := c.confirmStore()
	if err != nil {
		return WriteResult{}, err
	}
	switch op.Op {
	case CommentOpAdd:
		me, err := c.Store.Me(ctx)
		if err != nil {
			return WriteResult{}, err
		}
		g, err := st.AddRichCommentLocalExpect(ctx, op.GID, p.Text, p.HTMLText, me, &p.mine, c.Clock())
		if err != nil {
			return WriteResult{}, err
		}
		return wroteTo(op.GID, g), nil
	case CommentOpEdit:
		err = st.EditCommentLocalExpect(ctx, op.GID, p.Text, p.HTMLText, &p.expect, c.Clock())
	default:
		err = st.DeleteCommentLocalExpect(ctx, op.GID, &p.expect, c.Clock())
	}
	if err != nil {
		return WriteResult{}, err
	}
	return wroteTo(op.GID, op.GID), nil
}

// The links and mentions of a comment's html_text as RichText.Comment writes them: a link
// is <a href="…">text</a>, a mention <a data-asana-gid="…"/> (from asana:user:<gid>).
var (
	commentAnchorRe = regexp.MustCompile(`<a href="([^"]*)">|<a data-asana-gid="([^"]*)"\s*/>|</a>`)
	commentTagRe    = regexp.MustCompile(`<[^>]*>`)
)

// commentLinks lists the links of html, in the order they open, and its mentions (without
// names). A link may hold another (an image that is not Asana's is written as a link, and
// may be in one): each is listed, its text what it holds up to its own </a>.
func commentLinks(html string) ([]CommentLink, []CommentMention) {
	var links []CommentLink
	var mentions []CommentMention
	type open struct{ link, start int }
	var stack []open
	for _, m := range commentAnchorRe.FindAllStringSubmatchIndex(html, -1) {
		tag := html[m[0]:m[1]]
		switch {
		case tag == "</a>":
			if len(stack) == 0 {
				continue
			}
			o := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			links[o.link].Text = stdhtml.UnescapeString(commentTagRe.ReplaceAllString(html[o.start:m[0]], ""))
		case m[4] >= 0: // a mention
			mentions = append(mentions, CommentMention{GID: stdhtml.UnescapeString(html[m[4]:m[5]]), Type: "user"})
		default:
			links = append(links, linkOf("", stdhtml.UnescapeString(html[m[2]:m[3]])))
			stack = append(stack, open{link: len(links) - 1, start: m[1]})
		}
	}
	for _, o := range stack { // not closed: the text up to the end
		links[o.link].Text = stdhtml.UnescapeString(commentTagRe.ReplaceAllString(html[o.start:], ""))
	}
	return links, mentions
}

// linkOf is the link to href shown as text, marked when it goes to Asana or elsewhere than
// http, https and mailto.
func linkOf(text, href string) CommentLink {
	l := CommentLink{Text: text, Href: href}
	u, err := url.Parse(href)
	if err != nil {
		l.UnsafeScheme = true
		return l
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		l.Asana = strings.EqualFold(u.Hostname(), "app.asana.com")
	case "mailto":
	default:
		l.UnsafeScheme = true
	}
	return l
}

// newMention reports whether now mentions someone before does not.
func newMention(now, before []CommentMention) bool {
	had := map[string]bool{}
	for _, m := range before {
		had[m.GID] = true
	}
	for _, m := range now {
		if !had[m.GID] {
			return true
		}
	}
	return false
}
