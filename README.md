# tflint-ruleset-best-practices

A [TFLint](https://github.com/terraform-linters/tflint) plugin that enforces Terraform **design** best practices: the checks that `terraform fmt`, `terraform validate`, the official [`tflint-ruleset-terraform`](https://github.com/terraform-linters/tflint-ruleset-terraform), and security scanners don't do.

It covers three layers:

- **Every module:** `depends_on` hygiene, naming, `count` and `for_each` keys, hardcoded ARNs and AMI IDs, secrets kept out of state and logs, plans that repeat, and escape hatches such as provisioners.
- **Shared modules (libraries):** a master `create` switch that turns the whole module off, a `create_*` switch for each optional resource, no provider or backend configuration, minimum-only version constraints, a small explicit interface, and generated docs.
- **Root configurations (where plan and apply run):** state in a remote backend with locking, and bounded versions.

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
| [secret_variable_not_sensitive](docs/rules/secret_variable_not_sensitive.md) | all | Variables whose name says they carry a secret, without `sensitive` or `ephemeral` |
| [secret_data_source](docs/rules/secret_data_source.md) | all | Data sources that store the secret they read in state |
| [variable_type_any](docs/rules/variable_type_any.md) | all | Variable types that contain `any` |
| [for_each_unknown_key](docs/rules/for_each_unknown_key.md) | all | `for_each` keys taken from a resource's `id` or `arn` |
| [output_unguarded_index](docs/rules/output_unguarded_index.md) | all | Outputs that read `[0]` of an object whose `count` can be 0 |
| [nondeterministic_function](docs/rules/nondeterministic_function.md) | all | `timestamp()`, `uuid()`, and similar in resources and module inputs |
| [ignore_changes_all](docs/rules/ignore_changes_all.md) | all | `lifecycle { ignore_changes = all }` |
| [provisioner](docs/rules/provisioner.md) | all | `provisioner` blocks |
| [null_resource](docs/rules/null_resource.md) | all | `null_resource` and `null_data_source` |
| [external_data_source](docs/rules/external_data_source.md) | all | `data "external"`, which runs a local program during planning |
| [shared_module_create_variable](docs/rules/shared_module_create_variable.md) | shared | Missing or loose `variable "create"` |
| [shared_module_create_gate](docs/rules/shared_module_create_gate.md) | shared | Blocks that exist when `create = false` |
| [shared_module_create_flag](docs/rules/shared_module_create_flag.md) | shared | `create_*` variables that switch nothing off |
| [shared_module_secondary_toggle](docs/rules/shared_module_secondary_toggle.md) | shared | Optional resources without their own `create_*` |
| [shared_module_provider](docs/rules/shared_module_provider.md) | shared | `provider` blocks |
| [shared_module_backend](docs/rules/shared_module_backend.md) | shared | `backend` and `cloud` blocks |
| [shared_module_version_floor](docs/rules/shared_module_version_floor.md) | shared | Version constraints that are not `>=` minimums |
| [shared_module_readme](docs/rules/shared_module_readme.md) | shared | README without terraform-docs markers |
| [shared_module_nullable_variable](docs/rules/shared_module_nullable_variable.md) | shared | Variables with a default that a caller's `null` replaces |
| [shared_module_output_object](docs/rules/shared_module_output_object.md) | shared | Outputs that expose a whole resource, data source, or module |
| [shared_module_parent_source](docs/rules/shared_module_parent_source.md) | shared | Module calls whose source starts with `../` |
| [shared_module_environment_switch](docs/rules/shared_module_environment_switch.md) | shared | Behaviour that depends on the environment's name |
| [shared_module_workspace](docs/rules/shared_module_workspace.md) | shared | `terraform.workspace` |
| [root_module_backend](docs/rules/root_module_backend.md) | root | No remote backend |
| [root_module_version_ceiling](docs/rules/root_module_version_ceiling.md) | root | Terraform or provider constraints with no upper bound |
| [root_module_state_lock](docs/rules/root_module_state_lock.md) | root | S3 backends that do not lock state |

## Install

Requires TFLint v0.50 or later. The `signature` attribute below needs v0.62 or later; drop it on older versions. Add the plugin to `.tflint.hcl` and run `tflint --init`:

<!-- x-release-please-start-version -->
```hcl
plugin "best-practices" {
  enabled = true
  version = "0.2.1" # the latest release: github.com/mikejhill/tflint-ruleset-best-practices/releases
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
<!-- x-release-please-end -->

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

No rule repeats one of the Terraform ruleset. Related rules check different things: `terraform_typed_variables` asks for a type and `variable_type_any` for an exact one; `terraform_required_version` and `terraform_required_providers` ask for a constraint and `root_module_version_ceiling` for an upper bound.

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
- TFLint does not pass OpenTofu `*.tofu` files to plugins. In a folder that has any, `depends_on_redundant` and the rules reporting something missing stay silent, because the effective configuration is unknown. Other rules still check a `.tf` file that a `.tofu` file with the same name replaces, because Terraform reads it.
- Override files (`*_override.tf`) are merged into the blocks they override, as in Terraform. `depends_on_redundant` skips overridden objects instead.
- Some rules reject valid Terraform on purpose, because a better way nearly always exists: `variable_type_any`, `provisioner`, `null_resource`, `external_data_source`, `ignore_changes_all`, `shared_module_parent_source`, and `shared_module_workspace`. For a real exception, add `# tflint-ignore: <rule> # <reason>`, or disable the rule.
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
