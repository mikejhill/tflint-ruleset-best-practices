# count_from_length

Reports when `count` on a resource, data source, or module call is computed from `length()`: directly, in arithmetic, as a function argument, or as a branch of a conditional. `length()` inside a condition (`length(x) > 0 ? 1 : 0`) is a toggle and is not reported, and neither are the forms `min(1, length(x))`, `signum(length(x))`, and `length(x) % 2`: they do not grow with the list, so no element is tied to an instance, even inside arithmetic such as `1 - signum(length(x))`.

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
