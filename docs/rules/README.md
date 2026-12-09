# Rules

All rules are enabled by default with severity `error`. Disable or tune them in `.tflint.hcl`; suppress one finding with `# tflint-ignore: <rule>`.

## Every module

| Rule | Reports | Autofix |
| --- | --- | --- |
| [depends_on_redundant](depends_on_redundant.md) | `depends_on` entries already implied by references (direct, transitive, or duplicate) | yes |
| [depends_on_data_source](depends_on_data_source.md) | `depends_on` on a `data` block (defers the read to apply time) | no |
| [depends_on_module](depends_on_module.md) | `depends_on` on a `module` call (serializes the whole module) | no |
| [depends_on_undocumented](depends_on_undocumented.md) | `depends_on` with no comment naming the hidden dependency | no |
| [name_repeats_type](name_repeats_type.md) | Block names that repeat their type (`aws_s3_bucket.logs_bucket`, `variable "name_var"`) | no |
| [count_from_length](count_from_length.md) | `count = length(...)` where `for_each` keeps stable addresses | no |
| [hardcoded_arn](hardcoded_arn.md) | ARNs with a literal partition or account ID | no |
| [hardcoded_ami_id](hardcoded_ami_id.md) | Literal AMI IDs | no |
| [remote_state_data_source](remote_state_data_source.md) | `terraform_remote_state` data sources | no |
| [sensitive_variable_default](sensitive_variable_default.md) | Sensitive variables with a default value | no |

## Shared modules

Run only in folders matched by the plugin's `shared_modules` patterns.

| Rule | Reports |
| --- | --- |
| [shared_module_create_variable](shared_module_create_variable.md) | Missing or loose `variable "create"` (must be bool, default true, non-nullable) |
| [shared_module_create_gate](shared_module_create_gate.md) | Blocks that still exist when `var.create` is false |
| [shared_module_create_flag](shared_module_create_flag.md) | `create_*` variables that are not bools or turn nothing off |
| [shared_module_secondary_toggle](shared_module_secondary_toggle.md) | A second resource of one type with no `create_*` switch of its own |
| [shared_module_provider](shared_module_provider.md) | `provider` blocks |
| [shared_module_backend](shared_module_backend.md) | `backend` and `cloud` blocks |
| [shared_module_version_floor](shared_module_version_floor.md) | Version constraints that are not pure minimums |
| [shared_module_readme](shared_module_readme.md) | Missing README with terraform-docs markers |

## Root configurations

Run only in folders matched by the plugin's `root_modules` patterns.

| Rule | Reports |
| --- | --- |
| [root_module_backend](root_module_backend.md) | No remote backend (local state) |
