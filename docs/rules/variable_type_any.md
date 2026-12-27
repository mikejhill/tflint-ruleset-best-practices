# variable_type_any

Reports variables whose `type` is `any` or contains it (`map(any)`, `object({ x = any })`).

Applies to: every module.

## Example

```hcl
variable "settings" {
  type = any # issue
}
```

## Why

With `any`, Terraform accepts every value, so a typo or wrong shape fails deep inside the module, or not at all, instead of at the call. In `map(any)` and `list(any)`, all elements must also convert to one type, so numbers can silently become strings.

## How to fix

Spell the type out. Use `optional(<type>, <default>)` for attributes callers may leave out. When a module only passes the value on, for example to `jsonencode`, `any` is right: suppress the finding with the reason.
