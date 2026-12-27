# ignore_changes_all

Reports `ignore_changes = all`.

Applies to: every module.

## Example

```hcl
resource "aws_instance" "web" {
  lifecycle {
    ignore_changes = all # issue
  }
}
```

## Why

Terraform then never updates the resource. Edits to its configuration are silently dropped, and no plan proposes to correct changes made outside Terraform.

## How to fix

List only the arguments another system manages: `ignore_changes = [desired_count]`.

To stop managing the object but keep it, remove its `resource` block and add a `removed` block with `destroy = false`. Without that setting, Terraform destroys the object:

```hcl
removed {
  from = aws_instance.web

  lifecycle {
    destroy = false
  }
}
```
