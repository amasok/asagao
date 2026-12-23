package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/termsafe"
)

// rawAPI is the part of the Asana client `asagao api` uses (asana.Client.Raw).
type rawAPI interface {
	Raw(ctx context.Context, method, path string, body []byte) (status int, respBody []byte, err error)
}

type apiOpts struct {
	method    string
	rawFields []string
	fields    []string
	input     string
	paginate  bool
	dryRun    bool
}

// apiCmd is `asagao api` (#9): a request to the Asana API with the login's token, as
// `gh api` does for GitHub. It is the way out for what asagao does not do yet.
func (a *app) apiCmd() *cobra.Command {
	var o apiOpts
	cmd := &cobra.Command{
		Use:   "api <path>",
		Short: "Call the Asana API directly with the current login",
		Long: `Call the Asana API (https://app.asana.com/api/1.0) directly with the current login.
It is the way out for what asagao cannot do yet.

The request goes straight to Asana, past the local cache and the outbox.
-X POST / PUT / DELETE change Asana at once: there is no offline undo and no reconciling at sync.
Run asagao sync afterwards to bring the changes into the cache.
While [write] require_confirm is on, -X POST / PUT / DELETE are refused (it has no confirm step):
GET and --dry-run still work; use task field and comment add/edit/delete, which have one.

<path> is a path within the API (e.g. /users/me, /tasks/123?opt_fields=name).
URLs of other hosts and ".." are refused.

Fields (-f / -F) go into the query for GET and DELETE, and into "data" of the body for POST and PUT.
  key=value      the value is a string (-f); with -F, true / false / null / numbers get that type
  key[]=value    add to an array (e.g. -f projects[]=123)
  a[b]=value     a nested object (e.g. -f custom_fields[456]=High)
--input sends the body JSON as it is ("-" for stdin); the fields then go into the query.

The response JSON is printed formatted to stdout. When Asana returns an error, the body is printed too and the exit code is 1.`,
		Example: `  asagao api /users/me
  asagao api /tasks/123 -f opt_fields=name,notes
  asagao api /workspaces/1/tasks/search -f text=shopping --paginate
  asagao api -X PUT /tasks/123 -f name="New name" -F completed=true
  asagao api -X POST /tasks --input task.json --dry-run`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error { return a.runAPI(cmd, args[0], o) },
	}
	f := cmd.Flags()
	f.StringVarP(&o.method, "method", "X", http.MethodGet, "HTTP method (GET / POST / PUT / DELETE)")
	f.StringArrayVarP(&o.rawFields, "raw-field", "f", nil, "String field key=value (repeatable)")
	f.StringArrayVarP(&o.fields, "field", "F", nil, "Typed field key=value; true / false / null / numbers get that type (repeatable)")
	f.StringVar(&o.input, "input", "", `File of the body JSON ("-" for stdin), sent as it is`)
	f.BoolVar(&o.paginate, "paginate", false, "For GET, follow next_page and print the data of all pages as one array")
	f.BoolVar(&o.dryRun, "dry-run", false, `Do not send; show the request that would be sent (method, path, body) (with --json, {"dry_run": true, ...})`)
	return cmd
}

// apiRequest is what `asagao api` sends.
type apiRequest struct {
	method string
	path   string // "/tasks/1?opt_fields=name", checked by model.CheckRawPath
	body   []byte // nil: no body
}

func (a *app) runAPI(cmd *cobra.Command, path string, o apiOpts) error {
	req, err := buildAPIRequest(path, o, cmd.InOrStdin())
	if err != nil {
		return err
	}
	if o.dryRun {
		if a.json {
			// The same "dry_run" key as the write commands' --dry-run --json (#3).
			v := map[string]any{"dry_run": true, "method": req.method, "path": req.path}
			if req.body != nil {
				v["body"] = json.RawMessage(req.body)
			}
			b, err := json.Marshal(v)
			if err != nil {
				return err
			}
			a.writeAPIBody(cmd, b)
			return nil
		}
		out := cmd.OutOrStdout()
		fmt.Fprintln(out, req.method, req.path)
		if req.body != nil {
			a.writeAPIBody(cmd, req.body)
		}
		return nil
	}
	load := a.wiring.LoadSettings
	if load == nil {
		load = func() (settings.Config, error) { return a.cfg, nil }
	}
	if err := apiWriteAllowed(req.method, a.requireApproval || a.envRequireApproval, load); err != nil {
		return err
	}
	api, err := a.apiClient(cmd.Context())
	if err != nil {
		return err
	}
	rc, ok := api.(rawAPI)
	if !ok {
		return i18n.Errorf(tAPINoRaw)
	}
	if o.paginate {
		return a.apiPaginate(cmd, rc, req)
	}
	status, body, err := rc.Raw(cmd.Context(), req.method, req.path, req.body)
	a.auditAPI(cmd.Context(), req, status, err)
	if body != nil && (err == nil || status != 0) {
		a.writeAPIBody(cmd, body)
	}
	if err != nil {
		return err
	}
	return redirectError(status)
}

var (
	tAPIConfirmRequired = i18n.New("確認札が要る設定なので（[write] require_confirm）、asagao api では Asana を書き換えられません（GET と --dry-run だけ使えます）。カスタムフィールドは task field、コメントは comment add/edit/delete を、--dry-run で前と後と札を確かめてから --confirm <札> を付けて使ってください",
		"a confirmation token is required by the settings ([write] require_confirm), so asagao api cannot change Asana (only GET and --dry-run work): use task field for custom fields and comment add/edit/delete for comments, checking the before, the after and the token with --dry-run first, then running again with --confirm <token>")
	tAPIConfirmRequiredUnread = i18n.New("設定を読めないので、確認札が要るものとして扱います（%v）: %w",
		"the settings cannot be read, so a confirmation token is taken as required (%v): %w")

	// errAPIConfirmRequired refuses `asagao api` a request that changes Asana (POST, PUT,
	// DELETE) while [write] require_confirm is on (Issue #195): it has no confirm step.
	errAPIConfirmRequired = i18n.Errorf(tAPIConfirmRequired)
)

// apiWriteAllowed says (nil) whether `asagao api` may send a request of method, reading
// [write] require_confirm again with load: anything but GET is refused while it is on,
// and also when the settings cannot be read (taken as required, as the other writes do).
// forced (--require-approval or ASAGAO_REQUIRE_APPROVAL, Issue #250) refuses anything but
// GET as the approvals required do, before the settings are read.
func apiWriteAllowed(method string, forced bool, load func() (settings.Config, error)) error {
	if method == http.MethodGet {
		return nil
	}
	if forced {
		return usecase.ErrApprovalDirect
	}
	c, err := load()
	if err != nil {
		return i18n.Errorf(tAPIConfirmRequiredUnread, err, errAPIConfirmRequired)
	}
	// A request sent at once cannot wait for the user's approval (Issue #246, design.md
	// 3.5): with the approvals required, only GET is sent.
	if c.Write.Approval == settings.ApprovalRequired || c.Write.OthersCanWrite {
		return usecase.ErrApprovalDirect
	}
	if c.Write.RequireConfirm {
		return errAPIConfirmRequired
	}
	return nil
}

// auditAPI writes the result line of a request of `asagao api` that changes Asana (POST,
// PUT, DELETE; Issue #190, design-record.md 2.2): the method and the path only, without
// the query, the body and the error's text (they may hold what the user sent), and the
// status Asana answered.
func (a *app) auditAPI(ctx context.Context, req apiRequest, status int, err error) {
	if req.method == http.MethodGet {
		return
	}
	p, _, _ := strings.Cut(req.path, "?")
	p, _, _ = strings.Cut(p, "#")
	r := audit.Record{Event: audit.EventResult, Result: audit.ResultSent, Place: "asana",
		Target: &audit.Target{Kind: "api", Name: req.method + " " + p}}
	if err == nil {
		err = redirectError(status)
	}
	if err != nil {
		r.Result, r.Reason = audit.ResultFailed, &audit.Reason{Code: usecase.SendFailCode(err)}
		if status != 0 {
			r.Reason.Message = fmt.Sprintf("Asana answered %d", status)
		}
	}
	_ = a.wiring.Audit.Write(ctx, r) // told through the context
}

// redirectError is the error for a 3xx answer: Raw does not follow redirects, so that the
// token does not go elsewhere.
func redirectError(status int) error {
	if status >= 300 && status < 400 {
		return i18n.Errorf(tAPIRedirect, status)
	}
	return nil
}

// apiPaginate sends req (a GET) page by page, following next_page.offset, and prints
// {"data": [...]} with the data of every page.
func (a *app) apiPaginate(cmd *cobra.Command, rc rawAPI, req apiRequest) error {
	p, rawQuery, _ := strings.Cut(req.path, "?")
	q, err := url.ParseQuery(rawQuery)
	if err != nil {
		return i18n.Errorf(tAPIQuery, err)
	}
	if q.Get("limit") == "" {
		q.Set("limit", "100") // Asana pages only a request with a limit
	}
	all := []json.RawMessage{}
	seen := map[string]bool{}
	for {
		status, body, err := rc.Raw(cmd.Context(), req.method, p+"?"+q.Encode(), nil)
		if err != nil {
			if body != nil && status != 0 {
				a.writeAPIBody(cmd, body)
			}
			return err
		}
		if err := redirectError(status); err != nil {
			return err
		}
		var page struct {
			Data     json.RawMessage `json:"data"`
			NextPage *struct {
				Offset string `json:"offset"`
			} `json:"next_page"`
		}
		if err := json.Unmarshal(body, &page); err != nil {
			return i18n.Errorf(tAPIResponse, err)
		}
		var items []json.RawMessage
		if err := json.Unmarshal(page.Data, &items); err != nil {
			return i18n.Errorf(tAPIPaginateList)
		}
		all = append(all, items...)
		if page.NextPage == nil || page.NextPage.Offset == "" {
			break
		}
		if seen[page.NextPage.Offset] {
			return i18n.Errorf(tAPIOffsetTwice)
		}
		seen[page.NextPage.Offset] = true
		q.Set("offset", page.NextPage.Offset)
	}
	out, err := json.Marshal(map[string]any{"data": all})
	if err != nil {
		return err
	}
	a.writeAPIBody(cmd, out)
	return nil
}

// writeAPIBody prints a body Asana sent (or one about to be sent): JSON indented and with
// terminal control characters escaped (termsafe.JSON, still valid JSON), anything else
// through the termsafe writer.
func (a *app) writeAPIBody(cmd *cobra.Command, body []byte) {
	if out, ok := termsafe.JSON(body, "  "); ok {
		w := a.jsonOut
		if w == nil {
			w = cmd.OutOrStdout()
		}
		_, _ = w.Write(append(out, '\n'))
		return
	}
	if len(body) == 0 {
		return
	}
	s := string(body)
	if !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	fmt.Fprint(cmd.OutOrStdout(), termsafe.String(s))
}

// buildAPIRequest turns the arguments of `asagao api` into the request to send.
func buildAPIRequest(path string, o apiOpts, stdin io.Reader) (apiRequest, error) {
	method := strings.ToUpper(o.method)
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete:
	default:
		return apiRequest{}, i18n.Errorf(tAPIMethod, o.method)
	}
	if !strings.HasPrefix(path, "/") {
		if p, _, _ := strings.Cut(path, "?"); strings.Contains(p, ":") {
			return apiRequest{}, i18n.Errorf(tAPIPathNotURL, model.ErrRawPath)
		}
		path = "/" + path
	}
	if err := model.CheckRawPath(path); err != nil {
		return apiRequest{}, err
	}
	if o.paginate && method != http.MethodGet {
		return apiRequest{}, i18n.Errorf(tAPIPaginateGET)
	}

	data := map[string]any{}
	var query url.Values
	inQuery := method == http.MethodGet || method == http.MethodDelete || o.input != ""
	if inQuery {
		query = url.Values{}
	}
	add := func(kv string, typed bool) error {
		key, val, ok := strings.Cut(kv, "=")
		if !ok || key == "" {
			return i18n.Errorf(tAPIKeyValue, kv)
		}
		if inQuery {
			query.Add(key, val)
			return nil
		}
		var v any = val
		if typed {
			v = typedValue(val)
		}
		return setField(data, key, v)
	}
	for _, kv := range o.rawFields {
		if err := add(kv, false); err != nil {
			return apiRequest{}, err
		}
	}
	for _, kv := range o.fields {
		if err := add(kv, true); err != nil {
			return apiRequest{}, err
		}
	}

	req := apiRequest{method: method, path: path}
	if len(query) > 0 {
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		req.path += sep + query.Encode()
	}
	if overridesMethod(req.path) {
		return apiRequest{}, i18n.Errorf(tAPIMethodOption)
	}
	switch {
	case o.input != "":
		if method == http.MethodGet || method == http.MethodDelete {
			return apiRequest{}, i18n.Errorf(tAPINoBody, method)
		}
		b, err := readInput(o.input, stdin)
		if err != nil {
			return apiRequest{}, err
		}
		if !json.Valid(b) {
			return apiRequest{}, i18n.Errorf(tAPIInputJSON, o.input)
		}
		req.body = b
	case !inQuery && len(data) > 0:
		b, err := json.Marshal(map[string]any{"data": data})
		if err != nil {
			return apiRequest{}, err
		}
		req.body = b
	}
	return req, nil
}

// overridesMethod reports whether path's query has opt_method (or options, the body's object
// of all of them: GET takes opt_<name>), the query form of Asana's old "method" option,
// which was to override the HTTP method. Asana's documents no longer have it, and whether
// the API still takes it is not known; a GET with it could be a write that apiWriteAllowed
// and auditAPI, which go by the method, take for a read. A query that cannot be read is
// refused before it is sent (model.CheckRawRequest).
func overridesMethod(path string) bool {
	_, rawQuery, _ := strings.Cut(path, "?")
	q, _ := url.ParseQuery(rawQuery)
	for k := range q {
		name, _, _ := strings.Cut(k, "[") // (options[method]: the body's form of it)
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "opt_method", "options":
			return true
		}
	}
	return false
}

func readInput(name string, stdin io.Reader) ([]byte, error) {
	if name == "-" {
		return io.ReadAll(stdin)
	}
	b, err := os.ReadFile(name)
	if err != nil {
		return nil, i18n.Errorf(tAPIInputRead, err)
	}
	return b, nil
}

// typedValue is the value of a -F field: true, false, null and numbers as such, anything
// else as a string.
func typedValue(s string) any {
	switch s {
	case "true":
		return true
	case "false":
		return false
	case "null":
		return nil
	}
	if s != "" && s == strings.TrimSpace(s) && (s[0] == '-' || (s[0] >= '0' && s[0] <= '9')) && json.Valid([]byte(s)) {
		return json.Number(s) // a valid JSON text starting so is a number: sent as written
	}
	return s
}

// setField sets the field named key ("name", "projects[]", "custom_fields[123]",
// "a[b][]") in data to v.
func setField(data map[string]any, key string, v any) error {
	name, rest, bracket := strings.Cut(key, "[")
	if name == "" {
		return i18n.Errorf(tAPINoFieldName, key)
	}
	parts := []string{name}
	if bracket {
		rest = "[" + rest
		for rest != "" {
			if rest[0] != '[' {
				return i18n.Errorf(tAPIBrackets, key)
			}
			end := strings.IndexByte(rest, ']')
			if end < 0 {
				return i18n.Errorf(tAPIBrackets, key)
			}
			parts = append(parts, rest[1:end])
			rest = rest[end+1:]
		}
	}
	m := data
	for i, p := range parts {
		last := i == len(parts)-1
		if p == "" {
			// "[]": only at the end, after a name.
			if !last || i == 0 {
				return i18n.Errorf(tAPIBracketsLast, key)
			}
			continue
		}
		appendNext := !last && parts[i+1] == "" && i+1 == len(parts)-1
		switch {
		case appendNext:
			cur, exists := m[p]
			arr, isArr := cur.([]any)
			if exists && !isArr {
				return i18n.Errorf(tAPIArrayAndOther, key)
			}
			m[p] = append(arr, v)
			return nil
		case last:
			if _, exists := m[p]; exists {
				return i18n.Errorf(tAPIFieldTwice, key)
			}
			m[p] = v
			return nil
		default:
			cur, exists := m[p]
			sub, isMap := cur.(map[string]any)
			if exists && !isMap {
				return i18n.Errorf(tAPIObjectAndOther, key)
			}
			if !exists {
				sub = map[string]any{}
				m[p] = sub
			}
			m = sub
		}
	}
	return nil
}
