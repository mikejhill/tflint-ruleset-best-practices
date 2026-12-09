# tflint-ruleset-best-practices

A [TFLint](https://github.com/terraform-linters/tflint) plugin that enforces Terraform **design** best practices: the checks that `terraform fmt`, `terraform validate`, the official [`tflint-ruleset-terraform`](https://github.com/terraform-linters/tflint-ruleset-terraform), and security scanners don't do.

It covers three layers:

- **Every module:** `depends_on` hygiene, naming, `count` vs `for_each`, hardcoded ARNs and AMI IDs, remote state, and secret defaults.
- **Shared modules (libraries):** a master `create` switch that turns the whole module off, a `create_*` switch for each optional resource, no provider or backend configuration, minimum-only version constraints, and generated docs.
- **Root configurations (where plan and apply run):** state in a remote backend.

Rules run before `plan`, need no credentials or provider downloads, and fit editors, pre-commit, and CI.

## Rules

Every rule is enabled with severity `error`. See [docs/rules](docs/rules/README.md) for examples, reasons, and fixes.

| Rule | Scope | Reports |
| --- | --- | --- |
| [depends_on_redundant](docs/rules/depends_on_redundant.md) | all | `depends_on` entries already implied by references (autofix) |
| [depends_on_data_source](docs/rules/depends_on_data_source.md) | all | `depends_on` on data sources |
| [depends_on_module](docs/rules/depends_on_module.md) | all | `depends_on` on module calls |
| [depends_on_undocumented](docs/rules/depends_on_undocumented.md) | all | `depends_on` with no comment naming the hidden dependency |
| [name_repeats_type](docs/rules/name_repeats_type.md) | all | Names that repeat their type |
| [count_from_length](docs/rules/count_from_length.md) | all | `count = length(...)` |
| [hardcoded_arn](docs/rules/hardcoded_arn.md) | all | ARNs with a literal partition or account ID |
| [hardcoded_ami_id](docs/rules/hardcoded_ami_id.md) | all | Literal AMI IDs |
| [remote_state_data_source](docs/rules/remote_state_data_source.md) | all | `terraform_remote_state` |
| [sensitive_variable_default](docs/rules/sensitive_variable_default.md) | all | Sensitive variables with defaults |
| [shared_module_create_variable](docs/rules/shared_module_create_variable.md) | shared | Missing or loose `variable "create"` |
| [shared_module_create_gate](docs/rules/shared_module_create_gate.md) | shared | Blocks that exist when `create = false` |
| [shared_module_create_flag](docs/rules/shared_module_create_flag.md) | shared | `create_*` variables that switch nothing off |
| [shared_module_secondary_toggle](docs/rules/shared_module_secondary_toggle.md) | shared | Optional resources without their own `create_*` |
| [shared_module_provider](docs/rules/shared_module_provider.md) | shared | `provider` blocks |
| [shared_module_backend](docs/rules/shared_module_backend.md) | shared | `backend` and `cloud` blocks |
| [shared_module_version_floor](docs/rules/shared_module_version_floor.md) | shared | Version constraints that are not `>=` minimums |
| [shared_module_readme](docs/rules/shared_module_readme.md) | shared | README without terraform-docs markers |
| [root_module_backend](docs/rules/root_module_backend.md) | root | No remote backend |

## Install

Requires TFLint v0.50 or later. The `signature` attribute below needs v0.62 or later; drop it on older versions. Add the plugin to `.tflint.hcl` and run `tflint --init`:

```hcl
plugin "best-practices" {
  enabled = true
  version = "0.1.0" # the latest release: github.com/mikejhill/tflint-ruleset-best-practices/releases
  source  = "github.com/mikejhill/tflint-ruleset-best-practices"

  # Refuse a release without a valid GitHub artifact attestation (TFLint v0.62+).
  signature = "attestation"

  # Folders, relative to where TFLint starts, that hold shared modules and root
  # configurations. Glob syntax per path segment (Go path.Match). Rules scoped to
  # shared modules or root configurations run only in matching folders.
  shared_modules = ["modules/*"]
  root_modules   = ["live/*", "live/*/*"]
}
```

Every release carries GitHub artifact attestations. `signature = "attestation"` makes `tflint --init` refuse to install a release whose attestation does not verify.

Then lint every module:

```sh
tflint --init
tflint --recursive --config "$(pwd)/.tflint.hcl"
```

Pass the config by absolute path: with `--recursive`, TFLint looks for `.tflint.hcl` in each module folder, so a relative or default config applies only where a copy exists.

### Recommended companion configuration

Use this plugin with the official Terraform ruleset and your provider's ruleset, so language hygiene and provider-specific mistakes are covered too:

```hcl
config {
  call_module_type = "local"
}

plugin "terraform" {
  enabled = true
  preset  = "all"
}

plugin "aws" {
  enabled = true
  version = "0.50.0"
  source  = "github.com/terraform-linters/tflint-ruleset-aws"
}
```

Pair TFLint with `terraform fmt -check -recursive`, `terraform validate`, `terraform test`, and a security scanner such as Trivy or Checkov.

## Configure

```hcl
rule "depends_on_redundant" {
  enabled    = true
  transitive = false # only direct references and duplicates
}

rule "remote_state_data_source" {
  enabled = false
}
```

Suppress one finding where the exception is deliberate, and say why:

```hcl
  # tflint-ignore: hardcoded_arn # vendor account fixed by contract
  principal = "arn:aws:iam::123456789012:root"
```

## Limitations

- Rules analyze native syntax (`*.tf`). JSON configuration (`*.tf.json`) is only consulted so that rules reporting something missing (`variable "create"`, a backend) do not fire when JSON declares it.
- TFLint does not pass OpenTofu `*.tofu` files to plugins. In a folder that has any, `depends_on_redundant` and the rules reporting something missing stay silent, because the effective configuration is unknown.
- Override files (`*_override.tf`) are read as ordinary files, not merged.
- Each module is analyzed alone. References stop at module boundaries. Scope globs match the module's own folder, also for child modules TFLint calls with `call_module_type`. Check child modules with `tflint --recursive --config "$(pwd)/.tflint.hcl"`, which runs every module folder with the scope globs resolved from where TFLint starts.

## Design

The rules prefer missing a problem to reporting one that isn't real. See [docs/design.md](docs/design.md) for the principles, the dependency model, and the rule roadmap.

## Development

```sh
make check   # gofmt, go vet, golangci-lint, unit tests
make e2e     # build the plugin and run real TFLint over examples/
make dist    # release archives for every platform in release-files/
```

See [CONTRIBUTING.md](CONTRIBUTING.md) to add a rule, and [docs/releasing.md](docs/releasing.md) for how releases are cut.

## License

[MIT](LICENSE)
