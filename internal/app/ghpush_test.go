package app

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

// resultProvider is a GitHub provider whose push answers res (or err).
type resultProvider struct {
	fakeProvider
	res readmodel.PushResult
}

func (p *resultProvider) Push(context.Context) (readmodel.PushResult, error) {
	p.pushes++
	return p.res, p.err
}

// PushGitHub sends through GitHub's provider, never Asana's.
func TestPushGitHubUsesGitHub(t *testing.T) {
	p := &resultProvider{res: readmodel.PushResult{Sent: 1}}
	asanaPort := &fakePort{}
	r := NewRemote(RemoteConfig{
		Connect: func(context.Context) (AsanaPort, error) { return asanaPort, nil },
		GitHub:  func(context.Context) (Provider, error) { return p, nil },
	})
	rep := PushNow{}.PushGitHub(context.Background(), r)
	if p.pushes != 1 || asanaPort.pushes != 0 {
		t.Errorf("pushes: github %d, asana %d", p.pushes, asanaPort.pushes)
	}
	if rep.Outcome != PushSent || !rep.GitHubAllSent() || rep.GitHubLeft() {
		t.Errorf("rep = %+v, all sent %v, left %v", rep, rep.GitHubAllSent(), rep.GitHubLeft())
	}
}

// Without GitHub in use, nothing is sent and the report says why.
func TestPushGitHubNotSetUp(t *testing.T) {
	rep := PushNow{}.PushGitHub(context.Background(), NewRemote(RemoteConfig{}))
	if rep.Outcome != PushNotConnected || rep.Err == nil || rep.Result != nil || rep.GitHubAllSent() || rep.GitHubLeft() {
		t.Errorf("rep = %+v", rep)
	}
}

func TestGitHubPushJudgements(t *testing.T) {
	errNet := errors.New("net")
	cases := []struct {
		name    string
		rep     PushReport
		allSent bool
		left    bool
	}{
		{name: "not run", rep: PushReport{Outcome: PushNotConnected, Err: errNet}},
		{name: "sent", rep: PushReport{Result: &readmodel.PushResult{Sent: 2}}, allSent: true},
		{name: "busy", rep: PushReport{Outcome: PushBusy, Err: readmodel.ErrPushBusy, Result: &readmodel.PushResult{}}, left: true},
		{name: "remaining", rep: PushReport{Result: &readmodel.PushResult{Remaining: 1}}, left: true},
		{name: "remaining but held", rep: PushReport{Result: &readmodel.PushResult{Remaining: 1, Held: "limit"}}},
		{name: "remaining after an error", rep: PushReport{Err: errNet, Result: &readmodel.PushResult{Remaining: 1}}},
		{name: "held", rep: PushReport{Result: &readmodel.PushResult{Held: "limit"}}},
		{name: "conflict", rep: PushReport{Result: &readmodel.PushResult{Conflicts: 1}}},
		{name: "failed", rep: PushReport{Result: &readmodel.PushResult{Failed: 1}}},
		{name: "discarded", rep: PushReport{Result: &readmodel.PushResult{Discarded: []readmodel.Discard{{}}}}},
		{name: "error after sending", rep: PushReport{Err: errNet, Result: &readmodel.PushResult{Sent: 1}}},
	}
	for _, c := range cases {
		if got := c.rep.GitHubAllSent(); got != c.allSent {
			t.Errorf("%s: GitHubAllSent = %v", c.name, got)
		}
		if got := c.rep.GitHubLeft(); got != c.left {
			t.Errorf("%s: GitHubLeft = %v", c.name, got)
		}
	}
}
