# remote_state_data_source

Reports `data "terraform_remote_state"` blocks.

Applies to: every module.

## Why

- Reading another configuration's state needs read access to that entire state, secrets included, not only its outputs.
- It couples two configurations through state layout and output names, so the producer can't refactor without breaking consumers.
- Inside a shared module it hides a dependency on one particular state backend.

## How to fix

Read the value from the provider instead (for example `data "aws_vpc"` by tag), publish it to a parameter store (`aws_ssm_parameter`), or pass it in as a variable from the root configuration.

## Suppressing

```hcl
# tflint-ignore: remote_state_data_source
data "terraform_remote_state" "legacy" { ... } # until the network stack publishes to SSM
```
