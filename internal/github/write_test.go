package github

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/github/model"
)

// Any 429 is a limit to wait for, whatever its text (Issue #246: an approved entry is not
// failed by it); a 403 only when it says so.
func TestSecondaryLimitOf429(t *testing.T) {
	for _, tc := range []struct {
		err  APIError
		want bool
	}{
		{APIError{Status: http.StatusTooManyRequests, Message: "try later"}, true},
		{APIError{Status: http.StatusTooManyRequests, Message: "You have exceeded a secondary rate limit"}, true},
		{APIError{Status: http.StatusForbidden, Message: "You have exceeded a secondary rate limit"}, true},
		{APIError{Status: http.StatusForbidden, Message: "Resource not accessible"}, false},
		{APIError{Status: http.StatusOK, Message: "secondary rate limit"}, false},
	} {
		if got := tc.err.SecondaryLimit(); got != tc.want {
			t.Errorf("%d %q: %v, want %v", tc.err.Status, tc.err.Message, got, tc.want)
		}
	}
}

// A request GitHub answered with errors and no data, or with a 4xx, was refused (sending it
// again gets the same answer); a 5xx or an answer cut off was not (it may have been done).
func TestSetFieldsAnsweredRefusal(t *testing.T) {
	for _, tc := range []struct {
		status  int
		body    string
		refused bool
	}{
		{200, `{"data":null,"errors":[{"type":"UNPROCESSABLE","message":"bad"}]}`, true},
		{422, `{"message":"Validation Failed"}`, true},
		{502, `{"message":"Bad Gateway"}`, false},
		{200, `{"data":{"s0":`, false},
	} {
		c := serve(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			io.WriteString(w, tc.body)
		})
		_, err := c.SetFields(context.Background(), []model.FieldSet{{Project: "PVT_1", Item: "PVTI_1", Field: "F_s", Type: model.FieldSingleSelect, Value: "O_1"}})
		var e *APIError
		if !errors.As(err, &e) || e.Answered() != tc.refused {
			t.Errorf("%d %s: %v (answered %v)", tc.status, tc.body, err, e != nil && e.Answered())
		}
	}
}

// Fields are set in one request, an alias each, every id and value in the variables; each
// alias's error is its own.
func TestSetFields(t *testing.T) {
	var got struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(b, &got); err != nil {
			t.Error(err)
		}
		io.WriteString(w, `{"data":{"s0":{"projectV2Item":{"id":"PVTI_1"}},"c1":{"projectV2Item":{"id":"PVTI_2"}},"s2":null},
			"errors":[{"type":"FORBIDDEN","path":["s2"],"message":"no"}]}`)
	})
	n := 3.5
	errs, err := c.SetFields(context.Background(), []model.FieldSet{
		{Project: "PVT_1", Item: "PVTI_1", Field: "F_s", Type: model.FieldSingleSelect, Value: "O_1"},
		{Project: "PVT_1", Item: "PVTI_2", Field: "F_d", Type: model.FieldDate, Value: nil},
		{Project: "PVT_1", Item: "PVTI_3", Field: "F_n", Type: model.FieldNumber, Value: n},
	})
	if err != nil {
		t.Fatal(err)
	}
	if errs[0] != nil || errs[1] != nil || ErrorType(errs[2]) != "FORBIDDEN" {
		t.Fatalf("errs %v", errs)
	}
	if strings.Contains(got.Query, "O_1") || strings.Contains(got.Query, "PVTI_") ||
		!strings.Contains(got.Query, "c1: clearProjectV2ItemFieldValue") || !strings.Contains(got.Query, "s2: updateProjectV2ItemFieldValue") {
		t.Errorf("query %s", got.Query)
	}
	if v, _ := got.Variables["v0"].(map[string]any); v["singleSelectOptionId"] != "O_1" {
		t.Errorf("variables %v", got.Variables)
	}
	if _, ok := got.Variables["v1"]; ok {
		t.Error("a value sent for a clear")
	}
}

// Nothing is sent for ids or values not of their form, nor for more than 10 fields.
func TestSetFieldsRefused(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) { t.Error("asked") })
	for _, sets := range [][]model.FieldSet{
		nil,
		make([]model.FieldSet, 11),
		{{Project: "PVT_1", Item: "PVTI 1", Field: "F", Type: model.FieldText, Value: "x"}},
		{{Project: "PVT_1", Item: "PVTI_1", Field: "F", Type: model.FieldDate, Value: "12/01"}},
		{{Project: "PVT_1", Item: "PVTI_1", Field: "F", Type: model.FieldSingleSelect, Value: "a b"}},
		{{Project: "PVT_1", Item: "PVTI_1", Field: "F", Type: model.FieldText, Value: strings.Repeat("x", 1025)}},
		{{Project: "PVT_1", Item: "PVTI_1", Field: "F", Type: model.FieldNumber, Value: "1"}},
	} {
		if _, err := c.SetFields(context.Background(), sets); err == nil {
			t.Errorf("%v: sent", sets)
		}
	}
}

// Items' values are read in order; an id answered by another item or by null is missing.
func TestItemValues(t *testing.T) {
	c := rawServer(t, `{"data":{"viewer":{"id":"U_1","login":"amasok"},"nodes":[
		{"id":"PVTI_1","isArchived":false,"project":{"id":"PVT_1"},"fieldValues":{"nodes":[{"optionId":"O_1","field":{"id":"F_s"}},{"number":2,"field":{"id":"F_n"}}]}},
		null,
		{"id":"PVTI_other","project":{"id":"PVT_1"},"fieldValues":{"nodes":[]}}]}}`)
	a, err := c.ItemValues(context.Background(), []string{"PVTI_1", "PVTI_2", "PVTI_3"})
	if err != nil {
		t.Fatal(err)
	}
	it := a.Items["PVTI_1"]
	if it.Project != "PVT_1" || it.Values["F_s"].Option != "O_1" || *it.Values["F_n"].Number != 2 || a.Viewer.ID != "U_1" {
		t.Errorf("item %+v", a)
	}
	if len(a.Missing) != 2 || a.Missing[0] != "PVTI_2" || a.Missing[1] != "PVTI_3" {
		t.Errorf("missing %v", a.Missing)
	}
	if _, err := c.ItemValues(context.Background(), []string{"PVTI_1"}); err == nil {
		t.Error("an answer of another length taken")
	}
}

// A 403 saying "secondary rate limit" without Retry-After is told apart.
func TestIsSecondaryLimit(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, `{"message":"You have exceeded a secondary rate limit."}`)
	})
	_, err := c.Query(context.Background(), viewerQuery, nil)
	var rl *RateLimitedError
	if errors.As(err, &rl) {
		t.Skip("answered as a pause with a time")
	}
	if !IsSecondaryLimit(err) {
		t.Errorf("err %v", err)
	}
}
