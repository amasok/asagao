package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// Who may call what of the approvals (Issue #247, openspec/changes/web-passkey-approval
// design.md 2.1): the TUI approves (Approve) and discards (Discard); asagao web
// (internal/webui) approves only with a passkey (ApproveVerified, with NewChallenge and
// NewWebProof); both show an approval (Prepare). Only webui checks a passkey
// (webauthn.Verify*) and puts asagao web's writer (audit.ByWeb) in a context; only the
// approvals' own code marks a context as theirs (approval.Managing). internal/app, where
// they are defined, is left out of the method checks.

// approvalMethod is a method of app.Approvals by its name and number of arguments (the
// calls are found by name: a method of another type with the same name and arity would
// be found too, and must be renamed or allowed here).
type approvalMethod struct {
	name string
	args int
}

// approvalMethodCallers are the packages that may call each method of app.Approvals.
var approvalMethodCallers = map[approvalMethod][]string{
	{"Approve", 2}:         {"internal/tui"},
	{"Discard", 2}:         {"internal/tui"},
	{"Prepare", 2}:         {"internal/tui", "internal/webui"},
	{"ApproveVerified", 3}: {"internal/webui"},
	{"NewWebProof", 2}:     {"internal/webui"},
	{"NewChallenge", 2}:    {"internal/webui"},
	// a person's change in asagao web, with a passkey (Issue #294 段 5)
	{"EditVerified", 4}:     {"internal/webui"},
	{"NewWebEditProof", 2}:  {"internal/webui"},
	{"NewEditChallenge", 4}: {"internal/webui"},
	{"PreviewWebEdit", 3}:   {"internal/webui"},
	{"WebEditOptions", 2}:   {"internal/webui"},
	// the store's approving and discarding: only through app.Approvals (whose checks of
	// the entry point and of the passkey come first)
	{"ApproveApproval", 2}: {"internal/store"},
	{"DiscardApproval", 4}: {"internal/store"},
	// a person's changes in one transaction (Issue #294 段 5): only through app.Approvals
	{"ApplyApprovalEdits", 2}: {"internal/store"},
}

// webuiForbiddenSelectors are what internal/webui may not select, so that it approves only
// through ApproveVerified: the fields of app.Approvals that reach the store, the key and
// the passkeys' file, and the changes of that file (the TUI registers and removes).
var webuiForbiddenSelectors = []string{"Store", "Key", "WebCreds", "Add", "Remove", "RaiseSignCount", "Sign"}

// qualifiedUsers are the packages that may name each package-qualified identifier
// (package name.identifier), besides the package that defines it.
var qualifiedUsers = map[string][]string{
	"webauthn.VerifyAssertion":    {"internal/webui"},
	"webauthn.VerifyRegistration": {"internal/webui"},
	"audit.ByWeb":                 {"internal/webui", "internal/store", "internal/app"},
	// the push's own mark lets writes through the approvals' guards: only the pushes and
	// the wiring put it
	"audit.Internal": {"internal/sync", "internal/ghsync", "internal/store", "internal/wire"},
}

// managingFiles are the files that may mark a context as the approvals' own
// (approval.Managing): the store's approving, discarding and settling of the approvals,
// and a person's changing them before approving (Issue #294 段 3: only after editorOf; 段
// 4a: adding entries and putting back those taken out, approvals_edit_rows.go).
var managingFiles = []string{
	"internal/store/approvals.go",
	"internal/store/approvals_edit.go",
	"internal/store/approvals_edit_rows.go",
	"internal/store/approvals_edit_web.go", // asagao web's (段 5): after editorOf or previewerOf
	"internal/store/approvals_send.go",
	"internal/store/outbox_send.go",
}

// webuiAppNames are the identifiers of internal/app that internal/webui may name
// (design.md 2.1 の 3): the approvals' reads, Prepare and the passkey's approval, the
// passkeys, and what they take and give; the registration's port (WebRegistrar, 段 2).
// The push after an approval (段 3) is the sync the TUI runs after it approves: app.Remote,
// which webui names only to check that it is its Pusher (its Sync). ApprovalLinks are the
// links of a text, as the TUI's screen lists them. DeskChecker (段 4): after the push, the
// desk is put right as the TUI's settleDesk does, with Remote's checker of Asana.
var webuiAppNames = []string{
	"DeskChecker",
	"Approvals", "Shown", "ShownOf", "ApproveResult", "RefusedApproval",
	"ChallengeItem", "ChallengeInput", "WebProof", "WebCredentials", "MaxWebApprovals", "WebChallengeTTL",
	"ErrWebOnly", "ErrWebProof", "ErrNotInChallenge", "ErrNoWebCredentials", "ErrWebCredentialGone",
	"ErrApprovalNotReady", "ErrApprovalNotHuman", "Clock", "ApprovalLinks", "Remote",
	"WebRegistrar", "WebRegistration", "ErrWebRegistrationInterrupted", "ErrWebRegistrationTimeout",
	"WebRegistrationHold",
	// a create's type and custom fields, shown as the TUI shows them (#280, design.md 4.4)
	"ApprovalCreateItems", "CreateApprovalKeys",
	// the value a change of a field sends, in the words of every screen (read only)
	"ApprovalFieldPair", "ApprovalShownOp",
	// a local-only task's own assignee and links on its create (#296, design-tui.md 7.6)
	"ApprovalLocalItems",
	// how the items of an entry are named, as the TUI's screen names them (read only)
	"ApprovalRefs", "ApprovalPlaceKey", "ApprovalOwnItem", "ApprovalBodyKeys",
	// a person's change with a passkey (Issue #294 段 5, design-web-edit.md)
	"WebDraft", "WebChange", "RowInput", "EditDoc", "EditChallengeInput", "WebEditProof", "WebOptionsQuery",
	"MaxWebOptionQuery",
}

// webVerifiedFile and webVerifiedFunc are the only place that marks a context as checked
// by a passkey (approval.WithWebVerified, Issue #294 段 5): the store lets asagao web change
// an approval only with that mark.
const (
	webVerifiedFile = "internal/app/webapprove.go"
	webVerifiedFunc = "EditVerified"
)

// webVerifiedUses are the calls of approval.WithWebVerified in f (at path rel) outside
// webVerifiedFunc of webVerifiedFile.
func webVerifiedUses(fset *token.FileSet, f *ast.File, rel string) []string {
	var bad []string
	var walk func(n ast.Node, in string)
	walk = func(n ast.Node, in string) {
		ast.Inspect(n, func(n ast.Node) bool {
			if fd, ok := n.(*ast.FuncDecl); ok && n != nil {
				if fd.Body != nil {
					name := fd.Name.Name
					if fd.Recv == nil {
						name = "" // (a function, not the method)
					}
					walk(fd.Body, name)
				}
				return false
			}
			x, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := x.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "WithWebVerified" {
				return true
			}
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == "approval" && (rel != webVerifiedFile || in != webVerifiedFunc) {
				bad = append(bad, fset.Position(x.Pos()).String()+": approval.WithWebVerified(…) outside "+webVerifiedFile+" "+webVerifiedFunc)
			}
			return true
		})
	}
	walk(f, "")
	return bad
}

func TestWebVerifiedCallers(t *testing.T) {
	g := loadModule(t)
	var bad []string
	for _, path := range g.packages() {
		p := g.pkgs[path]
		fset := token.NewFileSet()
		for _, name := range append(slices.Clone(p.files), p.tagged...) {
			f, err := parser.ParseFile(fset, filepath.Join(p.dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			bad = append(bad, webVerifiedUses(fset, f, path+"/"+name)...)
		}
	}
	sort.Strings(bad)
	if len(bad) > 0 {
		t.Errorf("a context marked as checked by a passkey outside EditVerified (design-web-edit.md 2 章):\n\t%s", strings.Join(bad, "\n\t"))
	}
}

// The check finds a mark outside EditVerified, and lets the one inside it be.
func TestWebVerifiedCallersFind(t *testing.T) {
	src := `package app
func (a *Approvals) EditVerified(ctx context.Context) { _ = approval.WithWebVerified(ctx) }
func (a *Approvals) Other(ctx context.Context) { _ = approval.WithWebVerified(ctx) }
func EditVerified(ctx context.Context) { _ = approval.WithWebVerified(ctx) }
var x = func() { _ = approval.WithWebVerified(nil) }`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := webVerifiedUses(fset, f, webVerifiedFile); len(got) != 3 {
		t.Errorf("in %s: found %d:\n%s", webVerifiedFile, len(got), strings.Join(got, "\n"))
	}
	if got := webVerifiedUses(fset, f, "internal/app/other.go"); len(got) != 4 {
		t.Errorf("in another file: found %d:\n%s", len(got), strings.Join(got, "\n"))
	}
}

// webApprovalUses are the uses in f (a file of package pkg, at path rel) that break the
// tables above.
func webApprovalUses(fset *token.FileSet, f *ast.File, pkg, rel string) []string {
	var bad []string
	pos := func(n ast.Node) string { return fset.Position(n.Pos()).String() }
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			sel, ok := x.Fun.(*ast.SelectorExpr)
			if !ok {
				break
			}
			if callers, ok := approvalMethodCallers[approvalMethod{sel.Sel.Name, len(x.Args)}]; ok && pkg != "internal/app" && !slices.Contains(callers, pkg) {
				bad = append(bad, pos(x)+": ."+sel.Sel.Name+"(…) outside "+strings.Join(callers, ", "))
			}
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == "approval" && sel.Sel.Name == "Managing" && !slices.Contains(managingFiles, rel) {
				bad = append(bad, pos(x)+": approval.Managing(…) outside "+strings.Join(managingFiles, ", "))
			}
		case *ast.SelectorExpr:
			id, ok := x.X.(*ast.Ident)
			if !ok {
				break
			}
			q := id.Name + "." + x.Sel.Name
			if users, ok := qualifiedUsers[q]; ok && !slices.Contains(users, pkg) {
				bad = append(bad, pos(x)+": "+q+" outside "+strings.Join(users, ", "))
			}
			if pkg == "internal/webui" && id.Name == "app" && !slices.Contains(webuiAppNames, x.Sel.Name) {
				bad = append(bad, pos(x)+": internal/webui names "+q)
			}
		}
		if x, ok := n.(*ast.SelectorExpr); ok && pkg == "internal/webui" && slices.Contains(webuiForbiddenSelectors, x.Sel.Name) {
			bad = append(bad, pos(x)+": internal/webui selects ."+x.Sel.Name)
		}
		switch x := n.(type) {
		case *ast.CompositeLit:
			// audit.Who{By: "web"}: asagao web's writer spelled out
			if sel, ok := x.Type.(*ast.SelectorExpr); ok && sel.Sel.Name == "Who" && pkg != "internal/webui" {
				for _, e := range x.Elts {
					kv, ok := e.(*ast.KeyValueExpr)
					if !ok {
						continue
					}
					if lit, ok := kv.Value.(*ast.BasicLit); ok && lit.Kind == token.STRING {
						if s, err := strconv.Unquote(lit.Value); err == nil && s == "web" {
							bad = append(bad, pos(x)+`: a Who of "web" outside internal/webui`)
						}
					}
				}
			}
		}
		return true
	})
	return bad
}

func TestWebApprovalCallers(t *testing.T) {
	g := loadModule(t)
	var bad []string
	for _, path := range g.packages() {
		p := g.pkgs[path]
		fset := token.NewFileSet()
		for _, name := range append(slices.Clone(p.files), p.tagged...) {
			f, err := parser.ParseFile(fset, filepath.Join(p.dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			bad = append(bad, webApprovalUses(fset, f, path, path+"/"+name)...)
		}
	}
	sort.Strings(bad)
	if len(bad) > 0 {
		t.Errorf("uses of the approvals outside the entry points that may (design.md 2.1):\n\t%s", strings.Join(bad, "\n\t"))
	}
}

// The check finds what it looks for, in each package it is not allowed in.
func TestWebApprovalCallersFind(t *testing.T) {
	src := `package x
func f(a *app.Approvals) {
	a.Approve(ctx, nil)
	a.Discard(ctx, nil)
	a.Prepare(ctx, "apv_x")
	a.ApproveVerified(ctx, nil, nil)
	a.NewWebProof(r, in)
	a.NewChallenge(o, nil)
	webauthn.VerifyAssertion(cfg, nil, in)
	webauthn.VerifyRegistration(cfg, in)
	_ = audit.ByWeb
	_ = audit.Who{By: "web"}
	ctx = approval.Managing(ctx)
	_ = app.UseCases{}
	db.Prepare("SELECT 1")
}
func g(a *app.Approvals) {
	a.Store.ApproveApproval(ctx, r)
	a.Store.DiscardApproval(ctx, id, now, true)
	ctx = audit.Internal(ctx)
	a.WebCreds.Add(c)
}`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := webApprovalUses(fset, f, "internal/mcpserver", "internal/mcpserver/x.go"); len(got) != 14 {
		t.Errorf("in mcpserver: found %d:\n%s", len(got), strings.Join(got, "\n"))
	}
	// webui may call its own, and names only the app identifiers of its table
	got := webApprovalUses(fset, f, "internal/webui", "internal/webui/x.go")
	want := []string{".Approve(", ".Discard(", "approval.Managing", "names app.UseCases",
		".ApproveApproval(", "selects .Store", ".DiscardApproval(", "selects .Store", "audit.Internal",
		"selects .Add", "selects .WebCreds"}
	if len(got) != len(want) {
		t.Fatalf("in webui: found %d:\n%s", len(got), strings.Join(got, "\n"))
	}
	for i, w := range want {
		if !strings.Contains(got[i], w) {
			t.Errorf("in webui: %q, want %q", got[i], w)
		}
	}
	// the TUI approves, discards and prepares
	if got := webApprovalUses(fset, f, "internal/tui", "internal/tui/x.go"); len(got) != 11 {
		t.Errorf("in tui: found %d:\n%s", len(got), strings.Join(got, "\n"))
	}
}
