package ghsync

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
)

// GitHub Projects (v2) (Issue #105, design 3 章): after the pull requests, the projects of
// the settings in one request, then their items a round (every page) at a time, the
// projects taking turns for the requests left.

// The bounds of the Projects' part of a sync.
const (
	ProjectsReserve = 40               // requests kept for the Projects when there are any
	ItemsRefresh    = 15 * time.Minute // a round is fetched again this long after the last
	MaxItems        = 2000             // items of one project
	ItemPageSize    = 100
	// ItemDetailsInterval is how old an item's details must be to be fetched again.
	ItemDetailsInterval = 5 * time.Minute
	keyNextProject      = "projects:next"
)

// NormalizeProject is a project's spec as kept: the owner lowercased, the number without
// leading zeros; "" when s is not "owner/number".
func NormalizeProject(s string) string {
	if !settings.ValidGitHubProject(s) { // the settings' own check (a reload skips config's)
		return ""
	}
	owner, num, _ := strings.Cut(s, "/")
	n, err := strconv.Atoi(num)
	if err != nil {
		return ""
	}
	return strings.ToLower(owner) + "/" + strconv.Itoa(n)
}

func normalizeProjects(ps []string) []string {
	var out []string
	for _, p := range ps {
		if s := NormalizeProject(p); s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// projects fetches the projects' definitions and the items of those whose round is due
// (design 3 章「Item を取り直すか」). Its failures other than a refused token, a rate limit
// and another account stay in it (warnings): the pull requests fetched are saved anyway.
func (r *run) projects(ctx context.Context) error {
	save := &readmodel.GitHubProjectsSave{Specs: r.specs, ForgetPasses: r.forgetPasses}
	if save.Specs == nil {
		save.Specs = []string{}
	}
	r.projectsSave = save
	if len(r.specs) == 0 {
		return nil
	}
	if err := r.ask(); err != nil {
		return r.stopped(err)
	}
	ans, err := r.p.c.Projects(ctx, r.specs)
	if err != nil {
		return r.projectsFailed(err)
	}
	if err := r.answered(ans.Viewer, ans.Rate); err != nil {
		return err
	}
	scopeSaid := false
	for _, spec := range r.specs {
		why, ok := ans.Missing[spec]
		if !ok {
			continue
		}
		save.Projects = append(save.Projects, readmodel.GitHubProjectWrite{Spec: spec, Missing: why})
		switch why {
		case ghmodel.MissingScope:
			if !scopeSaid {
				scopeSaid = true
				msg := "トークンに Projects を読む権限がありません (docs/github.md の「Projects」)"
				if r.p.cfg.TokenFromGH {
					msg += "。gh auth refresh -s read:project で足せます"
				}
				r.res.Warnings = append(r.res.Warnings, msg)
			}
		case ghmodel.MissingSSO:
			r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("Project %s の組織の SSO で、トークンを許可してください (GitHub のトークンの設定の Configure SSO)", spec))
		default:
			r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("Project %s が見つかりません (owner と番号か、トークンの権限を確かめてください)", spec))
		}
	}
	defs := map[string]ghmodel.Project{}
	for _, p := range ans.Projects {
		defs[p.Spec] = p
	}
	r.res.Projects = len(defs)
	states, err := r.p.st.GitHubProjectsState(ctx)
	if err != nil {
		return err
	}
	start := 0
	if next := r.state[keyNextProject]; next != "" {
		if i := slices.Index(r.specs, next); i >= 0 {
			start = i
		}
	}
	r.set[keyNextProject] = ""
	for k := range len(r.specs) {
		spec := r.specs[(start+k)%len(r.specs)]
		def, ok := defs[spec]
		if !ok {
			continue
		}
		st := states[spec]
		if r.forgetPasses || st.ID != "gh:"+def.ID {
			st = readmodel.GitHubProjectState{}
		}
		w, err := r.round(ctx, def, st)
		save.Projects = append(save.Projects, w)
		if err != nil {
			if isHard(err) {
				return err
			}
			// The projects after it wait for their items, but their definitions (a title, a
			// field, an SSO now allowed) are written now.
			for j := k + 1; j < len(r.specs); j++ {
				if d, ok := defs[r.specs[(start+j)%len(r.specs)]]; ok {
					save.Projects = append(save.Projects, readmodel.GitHubProjectWrite{Spec: d.Spec, Project: &d})
				}
			}
			if errors.Is(err, errStop) {
				r.set[keyNextProject] = spec
				return nil
			}
			// This project failing (a heavy page's 502) goes last next time.
			r.set[keyNextProject] = r.specs[(start+k+1)%len(r.specs)]
			r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("Project %s の Item を取れませんでした (次の同期で取り直します): %s", spec, Message(err)))
			return nil
		}
	}
	return nil
}

// isHard is an error that stops the whole sync: a refused token, another account.
func isHard(err error) bool {
	return errors.Is(err, ghmodel.ErrUnauthorized) || errors.Is(err, errAccountChanged)
}

// projectsFailed is a failure of the projects' request: a refused token stops the sync, a
// rate limit pauses it, the others are a warning.
func (r *run) projectsFailed(err error) error {
	err = r.failed(err)
	if errors.Is(err, errStop) {
		return nil
	}
	if isHard(err) {
		return err
	}
	r.res.Warnings = append(r.res.Warnings, "GitHub の Project を取れませんでした: "+Message(err))
	return nil
}

// round fetches project def's items if its round is due: on from where the last one
// stopped, else from the first page when the project changed, ItemsRefresh went by, or the
// user asked for the sync. Its write always carries the definition; Round is set once a
// page came. The error is what stopped it (errStop: the budget, a pause).
func (r *run) round(ctx context.Context, def ghmodel.Project, st readmodel.GitHubProjectState) (readmodel.GitHubProjectWrite, error) {
	w := readmodel.GitHubProjectWrite{Spec: def.Spec, Project: &def}
	pass, mark, after, offset := st.Pass, st.PassMark, st.Cursor, st.Seen
	switch {
	case st.Pass != "" && st.Cursor != "":
		// a round stopped half-way: on from there, whatever else (it must end)
	case st.Pass == "" || st.CompleteAt == "",
		def.UpdatedAt.After(parseTime(st.PassMark)),
		!r.now.Before(parseTime(st.CompleteAt).Add(ItemsRefresh)),
		r.interactive:
		pass, mark, after, offset = r.now.UTC().Format(time.RFC3339Nano), def.UpdatedAt.UTC().Format(time.RFC3339), "", 0
		w.NewPass = true
	default:
		return w, nil
	}
	fields := map[string]ghmodel.ProjectField{}
	for _, f := range def.Fields {
		fields[f.ID] = f
	}
	dropped := 0
	defer func() {
		if dropped > 0 {
			r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("Project %s: 形の合わない Item %d 件を捨てました", def.Spec, dropped))
		}
	}()
	finish := func(complete bool) {
		w.Pass, w.PassMark = pass, mark
		w.Complete = complete
		if !complete {
			w.Cursor = after
		}
	}
	for {
		if offset >= MaxItems {
			r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("%s は Item が %d を超えるので、先頭の %d だけを取りました", def.Spec, MaxItems, MaxItems))
			finish(true)
			return w, nil
		}
		page, err := r.itemPage(ctx, def.ID, after, min(ItemPageSize, MaxItems-offset))
		if err != nil {
			if w.Round {
				finish(false)
			} else if !w.NewPass && !errors.Is(err, errStop) && !isHard(err) {
				// The cursor kept fails (GitHub no longer takes it, or the page there): the
				// round starts again from the first page next time, the items kept stay
				// until a round ends.
				w.Round, w.NewPass = true, true
				w.Pass, w.PassMark, w.Cursor = "", "", ""
			}
			return w, err
		}
		if err := r.answered(page.Viewer, page.Rate); err != nil {
			return w, err
		}
		w.Round = true
		w.Hidden += page.Hidden
		dropped += page.Dropped
		for _, it := range page.Items {
			if offset >= MaxItems {
				break
			}
			it.Values = checkedValues(it.Values, fields)
			w.Items = append(w.Items, readmodel.GitHubItemWrite{Item: it, Position: offset})
			offset++
			r.res.Items++
		}
		if !page.HasNext {
			finish(true)
			return w, nil
		}
		after = page.EndCursor
		finish(false)
	}
}

// itemPage asks for a page of items, smaller when GitHub fails a heavy one (a 502, a time
// out): 100, then 50, then 25 items, each try a request of the budget.
func (r *run) itemPage(ctx context.Context, id, after string, first int) (ghmodel.ItemPage, error) {
	for {
		if err := r.ask(); err != nil {
			return ghmodel.ItemPage{}, err
		}
		page, err := r.p.c.ProjectItems(ctx, id, after, first)
		if err == nil {
			return page, nil
		}
		if heavy(ctx, err) && first > 25 {
			first /= 2
			continue
		}
		return ghmodel.ItemPage{}, r.failed(err)
	}
}

// heavy is a failure a smaller page may not meet: a 5xx, the client's time out (not the
// sync's own context ending).
func heavy(ctx context.Context, err error) bool {
	if ctx.Err() != nil {
		return false
	}
	var te interface{ Temporary() bool }
	if errors.As(err, &te) && te.Temporary() {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// checkedValues are the values of the fields kept, of their type, naming a choice or an
// iteration the field has.
func checkedValues(vs map[string]ghmodel.FieldValue, fields map[string]ghmodel.ProjectField) map[string]ghmodel.FieldValue {
	out := map[string]ghmodel.FieldValue{}
	for id, v := range vs {
		f, ok := fields[id]
		if !ok {
			continue
		}
		switch f.Type {
		case ghmodel.FieldSingleSelect:
			if v.Option != "" && slices.ContainsFunc(f.Options, func(o ghmodel.FieldOption) bool { return o.ID == v.Option }) {
				out[id] = ghmodel.FieldValue{Option: v.Option}
			}
		case ghmodel.FieldIteration:
			if v.Iteration != "" && slices.ContainsFunc(f.Iterations, func(it ghmodel.Iteration) bool { return it.ID == v.Iteration }) {
				out[id] = ghmodel.FieldValue{Iteration: v.Iteration}
			}
		case ghmodel.FieldDate:
			if v.Date != "" {
				out[id] = ghmodel.FieldValue{Date: v.Date}
			}
		case ghmodel.FieldNumber:
			if v.Number != nil {
				out[id] = ghmodel.FieldValue{Number: v.Number}
			}
		case ghmodel.FieldText:
			if v.Text != "" {
				out[id] = ghmodel.FieldValue{Text: v.Text}
			}
		}
	}
	return out
}

// itemDetails fetches item id's details (a node id without "gh:") when they are older
// than ItemDetailsInterval (Issue #105, design 3 章「詳細を取るとき」).
func (p *Provider) itemDetails(ctx context.Context, gen int64, state map[string]string, now time.Time, id string) error {
	kept, at, err := p.st.GitHubItemDetailsFetchedAt(ctx, id)
	if err != nil || !kept {
		return err
	}
	fresh := !at.IsZero() && now.Sub(at) < ItemDetailsInterval && !now.Before(at)
	if fresh || recent(parseTime(state[keyDetailsAsked+id]), now) {
		return nil
	}
	if err := p.st.SetGitHubState(ctx, gen, askedMarks(state, id, now)); err != nil {
		return err
	}
	got, err := p.c.ProjectItemDetails(ctx, id)
	if err != nil && !errors.Is(err, ghmodel.ErrItemNotFound) {
		return p.detailsFailed(ctx, gen, now, fetchErr(err))
	}
	if kept := state[keyViewerID]; got.Viewer.ID == "" || kept != "" && kept != got.Viewer.ID {
		return readmodel.ErrGitHubGeneration // another account: the next sync sees to it
	}
	if err != nil {
		return nil // gone from GitHub: the project's next round removes it
	}
	if err := p.st.SaveGitHubItemDetails(ctx, gen, id, got.Details, now); err != nil {
		return err
	}
	if got.Rate.Known && got.Rate.Remaining < LowRemaining {
		return p.recordPause(ctx, gen, now, got.Rate.ResetAt)
	}
	return nil
}
