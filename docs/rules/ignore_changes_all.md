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

Terraform then never updates the resource. Edits to its configuration are silently dropped, and drift is never shown.

## How to fix

List only the arguments another system manages: `ignore_changes = [desired_count]`. To stop managing the object, use a `removed` block.
