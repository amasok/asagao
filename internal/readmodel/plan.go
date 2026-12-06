package readmodel

import "github.com/amasok/asagao/internal/i18n"

// The text of a feature the workspace's plan lacks (Asana answered 402). domain/plan holds
// the rules (which feature, for how long) and its features are codes; the words the user
// reads are here (text.go), with the other shared error values (Issue #82, #184).

// PlanUnavailableMessage says in l that a feature cannot be used with the workspace's plan.
func PlanUnavailableMessage(l i18n.Lang, feature string) string {
	// Every feature is tried again after plan.RecheckAfter.
	return tPlanUnavailable.F(l, planFeatures[feature].In(l))
}

// PlanUnavailableError is returned for a feature that Asana refused because the workspace's
// plan lacks it. The message says which.
type PlanUnavailableError struct{ Feature string }

func (e *PlanUnavailableError) Error() string { return e.Localize(i18n.Default()) }

// Localize is the message in l.
func (e *PlanUnavailableError) Localize(l i18n.Lang) string {
	return PlanUnavailableMessage(l, e.Feature)
}

// planSentinel is an error value saying the same as PlanUnavailableError for its feature,
// without being one (errors.As does not take it for a *PlanUnavailableError).
type planSentinel struct{ feature string }

func (e *planSentinel) Error() string { return e.Localize(i18n.Default()) }

func (e *planSentinel) Localize(l i18n.Lang) string { return PlanUnavailableMessage(l, e.feature) }
