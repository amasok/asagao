package sync

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The custom fields of a create that Asana refused (Issue #280, design.md 3 章): a 402 (the
// plan lacks custom fields) takes out all of them, a 400, 403 or 422 that names some of
// them (their gid, or an option's) only those; the task is then created without them.
// Asana made nothing on a 4xx, so sending the rest again repeats nothing.

// fieldsWithdrawn says that the custom fields of a create entry cannot be sent, and why:
// they are taken out and the rest sent again, or, for an approval's entry, the approval is
// held (withdrawal). It does not wrap Asana's answer: the 402 is not the
// start date's (send records no plan.StartOn for it).
type fieldsWithdrawn struct {
	fields []readmodel.RefusedField
	reason string // recorded with each field dropped
	answer string // Asana's answer
}

func (e *fieldsWithdrawn) Error() string { return e.reason }

// names are the names of the fields, for a message.
func (e *fieldsWithdrawn) names() string {
	names := make([]string, len(e.fields))
	for i, f := range e.fields {
		names[i] = f.Name
	}
	return strings.Join(names, ", ")
}

func (e *fieldsWithdrawn) gids() []string {
	gids := make([]string, len(e.fields))
	for i, f := range e.fields {
		gids[i] = f.GID
	}
	return gids
}

// createFieldsRefused is err (Asana's answer to create entry op with payload p), or
// fieldsWithdrawn when it refused the create's custom fields. A 402 records that the
// workspace's plan lacks custom fields first (the next create with fields is refused
// before it is queued).
func (s *Pusher) createFieldsRefused(ctx context.Context, op outbox.Op, p outbox.CreateTask, err error) error {
	var e *model.Error
	if len(p.CustomFields) == 0 || !errors.As(err, &e) {
		return err
	}
	switch e.Status {
	case http.StatusPaymentRequired:
		fields, ferr := s.Store.CreateFieldsRefused(ctx, op, "", true)
		if ferr != nil {
			return errors.Join(err, ferr)
		}
		if len(fields) == 0 { // a send of a local-only task: it goes back whole
			return err
		}
		ws := p.Workspace
		if ws == "" {
			ws = s.planWorkspace(ctx, op)
		}
		if _, rerr := recordPlanRefusal(ctx, s.Store, s.clock(), plan.CustomFields, ws, err); rerr != nil {
			return errors.Join(err, rerr)
		}
		why := readmodel.PlanUnavailableMessage(i18n.Default(), plan.CustomFields)
		return &fieldsWithdrawn{fields: fields, reason: why, answer: err.Error()}
	case http.StatusBadRequest, http.StatusForbidden, http.StatusUnprocessableEntity:
		answer := refusalText(e)
		fields, ferr := s.Store.CreateFieldsRefused(ctx, op, answer, false)
		if ferr != nil {
			return errors.Join(err, ferr)
		}
		if len(fields) == 0 { // none named: failed as it is
			return err
		}
		return &fieldsWithdrawn{fields: fields, reason: kept(tCreateFieldsRefused, err.Error()), answer: err.Error()}
	}
	return err
}

// refusalText is all of Asana's answer e: its message and every error it lists (a field
// may be named in any of them).
func refusalText(e *model.Error) string {
	parts := []string{e.Error()}
	for _, x := range e.Errors {
		parts = append(parts, x.Message, x.Help)
	}
	return strings.Join(parts, "\n")
}

// approvalReason: (a 402 was recorded already, by createFieldsRefused)
func (e *fieldsWithdrawn) approvalReason() string {
	return kept(tApvCreateFields, e.names(), e.answer)
}

// withdraw takes the fields out of the create (each reported in res.Discarded); the rest
// is sent again right away.
func (e *fieldsWithdrawn) withdraw(ctx context.Context, p *entryPass, op outbox.Op) (again bool, err error) {
	rest, ds, err := p.s.Store.WithdrawCreateFields(ctx, op.ID, e.gids(), e.reason, p.s.clock())
	if err != nil {
		return false, err
	}
	p.res.Discarded = append(p.res.Discarded, ds...)
	return rest != nil, nil
}
