package fakegithub

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
)

type recorder struct {
	testing.TB
	mu     sync.Mutex
	errors []string
}

func (r *recorder) Errorf(format string, args ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}

func post(t *testing.T, s *Server, body string) (int, string) {
	t.Helper()
	resp, err := s.Client().Post(s.URL+"/graphql", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestAnswersEachOperationAndRecordsIt(t *testing.T) {
	s := New(t)
	s.Answer("Viewer", `{"viewer":{"login":"me"}}`)
	s.Fail("Close", http.StatusForbidden, "no access")

	code, body := post(t, s, `{"query":"query Viewer { viewer { login } }"}`)
	if code != 200 || body != `{"data":{"viewer":{"login":"me"}}}` {
		t.Errorf("Viewer = %d %s", code, body)
	}
	code, body = post(t, s, `{"query":"mutation($id: ID!) { closeIssue(input: {issueId: $id}) { clientMutationId } }","operationName":"Close","variables":{"id":"I_1"}}`)
	if code != 403 || body != `{"errors":[{"message":"no access"}]}` {
		t.Errorf("Close = %d %s", code, body)
	}

	q := s.Queries()
	if len(q) != 2 || q[0].Operation != "Viewer" || q[1].Operation != "Close" || q[1].Variables["id"] != "I_1" {
		t.Errorf("Queries = %+v", q)
	}
	if got := s.Paths(); !slices.Equal(got, []string{"POST /graphql", "POST /graphql"}) {
		t.Errorf("Paths = %v", got)
	}
}

func TestOperationNames(t *testing.T) {
	for _, c := range []struct{ query, want string }{
		{"query Viewer { viewer { login } }", "Viewer"},
		{"  mutation Close($id: ID!) { x }", "Close"},
		{"# who am I\nquery Viewer { viewer { login } }", "Viewer"},
		{"fragment F on User { login }\nquery Viewer { viewer { ...F } }", "Viewer"},
		{"{ viewer { login } }", ""},
		{"query { viewer { login } }", ""},
	} {
		s := New(t)
		s.Answer(c.want, `{}`)
		b, _ := json.Marshal(map[string]string{"query": c.query})
		if code, _ := post(t, s, string(b)); code != 200 {
			t.Errorf("%q: status %d", c.query, code)
		}
		if q := s.Queries(); len(q) != 1 || q[0].Operation != c.want {
			t.Errorf("%q: Queries = %+v, want operation %q", c.query, q, c.want)
		}
	}
}

func TestOperationWithoutAnswerFailsTheTest(t *testing.T) {
	rec := &recorder{TB: t}
	s := New(rec)
	code, body := post(t, s, `{"query":"query Repo { repository { id } }"}`)
	if code != 200 || !strings.Contains(body, `"errors"`) {
		t.Errorf("answer = %d %s", code, body)
	}
	if len(rec.errors) != 1 || !strings.Contains(rec.errors[0], `"Repo"`) {
		t.Errorf("failures = %q", rec.errors)
	}
}
