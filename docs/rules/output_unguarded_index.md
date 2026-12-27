# output_unguarded_index

Reports outputs that read the first instance of a resource, data source, ephemeral resource, or module call whose `count` has an empty branch, outside `try()`, `can()`, and conditionals.

Applies to: every module.

## Example

```hcl
resource "aws_iam_role" "this" {
  count = local.create ? 1 : 0
}

output "role_arn" {
  value = aws_iam_role.this[0].arn # issue
}
```

## Why

When the switch is off there is no instance 0, and the output fails the whole plan with "Invalid index". The switch then works only for callers who never use it.

## How to fix

`value = try(aws_iam_role.this[0].arn, null)`, or `one(aws_iam_role.this[*].arn)` when the count is never above 1.
