# shared_module_create_flag

Reports when a `create_*` variable is not `type = bool`, or no `count`, `for_each`, or child `create` input is off when it is false.

Applies to: shared modules (folders matched by `shared_modules`).

## Example

```hcl
variable "create_extra" {
  type    = bool
  default = false
}

resource "aws_s3_bucket" "extra" {
  for_each = var.create ? { extra = var.create_extra } : {} # issue: the key exists either way
}
```

## How to fix

Put the flag in the existence condition: `count = local.create && var.create_extra ? 1 : 0`. A bool that changes behaviour rather than existence takes another prefix (`enable_`, `use_`, `*_enabled`).
