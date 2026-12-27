# shared_module_create_gate

Reports when a `resource`, `data`, `ephemeral`, or `module` block still exists when `var.create` is false.

Applies to: shared modules (folders matched by `shared_modules`).

## Example

```hcl
locals {
  create = var.create
}

resource "aws_iam_role" "this" {
  count = local.create ? 1 : 0
}

resource "aws_iam_role_policy_attachment" "this" {
  for_each = local.create ? var.policy_arns : {}
}

module "part" {
  source = "./part"
  create = local.create && var.create_part # a child's own switch also counts
}
```

## How to fix

The rule proves the gate is off: it follows parentheses, `&&`, `||`, conditionals whose false branch is empty (`0`, `false`, `{}`, `[]`, `toset([])`, `tomap({})`, `tolist([])`, `merge`, `concat`, and `length` of empty values), and locals. `null` is not empty, because a child's non-nullable `create` turns `null` into `true`. Anything cleverer (other functions, negation, `for` filters) is reported; rewrite it in one of the forms above.
