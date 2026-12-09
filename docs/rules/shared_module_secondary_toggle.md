# shared_module_secondary_toggle

Reports when two resources of the same type are gated only by `var.create`.

Applies to: shared modules (folders matched by `shared_modules`).

## Example

```hcl
resource "aws_sqs_queue" "this" {
  count = local.create ? 1 : 0
}

resource "aws_sqs_queue" "dead_letter" {
  count = local.create ? 1 : 0 # issue: give it create_dead_letter_queue
}
```

## How to fix

Every resource beyond the module's primary one gets its own `create_<thing>` variable. This rule catches the common same-type case only; review other secondary resources (roles, log groups, alarms) by hand.
