# for_each_unknown_key

Reports `for_each` values whose keys come from the `id` or `arn` of a resource in the same module, through `toset`, `for`, object keys, `merge`, `zipmap`, and locals.

Applies to: every module.

## Example

```hcl
resource "aws_route_table_association" "this" {
  for_each = toset([for s in aws_subnet.this : s.id]) # issue

  subnet_id      = each.value
  route_table_id = var.route_table_id
}
```

## Why

Terraform must know every key at plan time, but a provider assigns `id` and `arn` during apply. The code works while the resources exist and fails with "Invalid for_each argument" on the first plan of a new environment.

## How to fix

Key by a name from configuration and use the attribute as the value:

```hcl
resource "aws_route_table_association" "this" {
  for_each = aws_subnet.this # keyed by var.subnets

  subnet_id      = each.value.id
  route_table_id = var.route_table_id
}
```

New keys mean new addresses. If the instances already exist, add one `moved` block per key, or Terraform destroys and recreates them. Apply only when the plan shows "has moved" or "(moved from ...)" for every existing instance, and destroys or replaces nothing:

```hcl
moved {
  from = aws_route_table_association.this["subnet-0abc"]
  to   = aws_route_table_association.this["private-a"]
}
```

An `arn` or `id` that the resource's own configuration sets is not reported. Attributes of variables, data sources, and module outputs are not reported, because their values may be known.
