# Agent instructions

TFLint plugin (Go) enforcing Terraform design best practices. Read [docs/design.md](docs/design.md) before changing a rule and [CONTRIBUTING.md](CONTRIBUTING.md) before adding one.

## Commands

- `make check`: gofmt, go vet, golangci-lint, unit tests. Run before every commit.
- `make e2e`: real TFLint over `examples/` (needs `tflint` on PATH).
- `go test ./rules -run TestExamples -update`: refresh `examples/expected.txt` after an intended change; review the diff.

## Rules of the road

- Prefer false negatives: if Terraform's semantics are uncertain, do not report.
- Every rule needs tests, a `docs/rules/<rule>.md` page, rows in both rules tables, and a case in `examples/`.
- PR titles are Conventional Commits; they drive the changelog and version. Never edit `CHANGELOG.md` or tag by hand.
- Keep messages one lower-case sentence naming the object, the problem, and the fix.
