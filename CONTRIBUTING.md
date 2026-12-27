# Contributing

## Setup

- Go (version in [`go.mod`](go.mod))
- [golangci-lint](https://golangci-lint.run/) v2
- [TFLint](https://github.com/terraform-linters/tflint) v0.50+ for `make e2e`

```sh
make check   # gofmt, go vet, golangci-lint, unit tests
make e2e     # real TFLint over examples/
```

CI runs the same checks on Linux, Windows, and macOS. Every check must pass; `ci-pass` and `pr-title` are required.

## Pull requests

- Titles follow [Conventional Commits](https://www.conventionalcommits.org/) (`feat: add hardcoded_region rule`). The title becomes the squash commit and the changelog entry.
- `feat` adds a rule or option, `fix` corrects a false positive or negative, `docs` changes only documentation.
- Removing or renaming a rule, or making one report more, is a breaking change: mark it with `!` (`feat!: ...`).

## Adding a rule

1. **Fit.** Check [docs/design.md](docs/design.md): the rule must be static, must not duplicate `tflint-ruleset-terraform` or a provider ruleset, and must prefer false negatives.
2. **Implement** in the file for its scope (`rules/general.go` or `rules/safety.go` for every module, `rules/shared.go` or `rules/shared_interface.go`, `rules/root.go`, or `rules/depends_on.go`). Embed `base` with a name, severity, and scope, and wrap `Check` in `r.checkModule`, which skips folders outside the scope and loads blocks, comments, and locals. Use `buildGraph` for dependencies.
3. **Register** it in `All()` in [`rules/ruleset.go`](rules/ruleset.go), in documentation order.
4. **Test** positive, negative, and edge cases in `rules/*_test.go` with `helper.TestRunner`. Cover autofix output with `helper.AssertChanges` when the rule fixes.
5. **Document** it in `docs/rules/<rule>.md` (example, why, how to fix, suppression) and add a row to [`docs/rules/README.md`](docs/rules/README.md) and the README table. A test fails if the page is missing.
6. **Exercise** it in `examples/` and refresh the expected findings: `go test ./rules -run TestExamples -update`, then review the diff of `examples/expected.txt`.

## Messages

Name the object, the problem, and the fix in one sentence, lower case, no trailing period.
