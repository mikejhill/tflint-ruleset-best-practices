# for_each_unknown_key

Reports `for_each` values whose keys come from the `id` or `arn` of a resource in the same module, through `toset`, `for`, object keys, `merge`, `zipmap`, and locals.

Applies to: every module.

## Example

```hcl
resource "aws_route_table_association" "this" {
  for_each = toset([for s in aws_subnet.this : s.id]) # issue
}
```

## Why

Terraform must know every key at plan time, but a provider assigns `id` and `arn` during apply. The code works while the resources exist and fails with "Invalid for_each argument" on the first plan of a new environment.

## How to fix

Key by a name from configuration and use the attribute as the value:

```hcl
resource "aws_route_table_association" "this" {
  for_each = aws_subnet.this # keyed by var.subnets

  subnet_id = each.value.id
}
```

An `arn` or `id` that the resource's own configuration sets is not reported. Attributes of variables, data sources, and module outputs are not reported, because their values may be known.
