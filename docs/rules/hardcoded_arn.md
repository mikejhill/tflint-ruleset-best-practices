# hardcoded_arn

Reports ARNs whose partition (`aws`, `aws-cn`, `aws-us-gov`, ...) or 12-digit account ID is written out in source.

Applies to: every module. Scans resources, data sources, ephemeral resources, module calls, providers, locals, outputs, and variable defaults. Variable validations and `import`, `moved`, `removed`, and `check` blocks are skipped.

## Example

```hcl
resource "aws_iam_role_policy_attachment" "logs" {
  policy_arn = "arn:aws:iam::aws:policy/service-role/AWSLambdaBasicExecutionRole" # issue: partition
}

locals {
  deployer = "arn:${data.aws_partition.current.partition}:iam::123456789012:role/deploy" # issue: account
}
```

## Why

- A hardcoded partition breaks the configuration in AWS China and GovCloud.
- A hardcoded account ties the code to one account, so it can't be promoted between environments, and it leaks account IDs into shared code.

## How to fix

Reference the object's `arn` attribute when Terraform manages it. Otherwise build the ARN:

```hcl
data "aws_partition" "current" {}
data "aws_caller_identity" "current" {}

locals {
  deployer = "arn:${data.aws_partition.current.partition}:iam::${data.aws_caller_identity.current.account_id}:role/deploy"
}
```

For another account's ARN, take it as a variable.

## Suppressing

```hcl
  # tflint-ignore: hardcoded_arn
  principal = "arn:aws:iam::123456789012:root" # vendor account, fixed by contract
```
