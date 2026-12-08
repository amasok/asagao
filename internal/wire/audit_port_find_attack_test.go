package wire

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
)

type findPort struct {
	directPort
	p   *model.Project
	err error
}

func (f findPort) FindProjectMadeSince(context.Context, string, time.Time) (*model.Project, error) {
	return f.p, f.err
}

// Only a look that found a project (no error, a gid) writes the made line (Issue #202).
func TestAuditedPortFindProjectMadeSinceAttack(t *testing.T) {
	boom := errors.New("boom")
	for _, tc := range []struct {
		name  string
		p     *model.Project
		err   error
		lines int
	}{
		{"found", &model.Project{GID: "9"}, nil, 1},
		{"not found", nil, nil, 0},
		{"empty gid", &model.Project{}, nil, 0},
		{"error with a project", &model.Project{GID: "9"}, boom, 0},
		{"error", nil, boom, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src, path := newLogSource(t)
			p := audited(&findPort{p: tc.p, err: tc.err}, src)
			got, err := p.FindProjectMadeSince(context.Background(), "n", time.Now())
			if !errors.Is(err, tc.err) || got != tc.p {
				t.Fatalf("the answer changed: %v, %v", got, err)
			}
			ls := readLines(t, path)
			if len(ls) != tc.lines {
				t.Fatalf("lines = %v", ls)
			}
			if tc.lines == 1 && (ls[0]["note"] != NoteMade || ls[0]["verified"] != true) {
				t.Fatalf("line = %v", ls[0])
			}
		})
	}
}
