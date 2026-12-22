<!-- You may write in English or in Japanese (日本語で書いてかまいません). -->

## What and why

<!-- What this changes, and the issue it closes (Fixes #123). -->

## Checklist

- [ ] `gofmt -l ./cmd ./internal` prints nothing
- [ ] `go build ./... && go vet ./...` and `go test -race` on the changed packages pass (CI runs them all)
- [ ] A test for each fix, failing without the fix
- [ ] `npm run -s spec:validate` passes (when `openspec/` changed; a new feature has a design there)
- [ ] Tests use fake servers, never a real Asana or GitHub
- [ ] Docs: a changed Japanese page has its English version (`README.md`, `docs/en/`) changed too
- [ ] No tokens, real task contents, or personal paths in the diff
