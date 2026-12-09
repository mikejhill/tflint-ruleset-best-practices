# count_from_length

Reports when `count` on a resource, data source, or module call uses `length()`.

Applies to: every module.

## Example

```hcl
resource "aws_s3_bucket" "this" {
  count  = length(var.names) # issue
  bucket = var.names[count.index]
}
```

## How to fix

Use `for_each` over a map or set with stable keys, so removing one element does not shift every address after it. Keep `count` for bool toggles: `count = local.create ? 1 : 0`.
