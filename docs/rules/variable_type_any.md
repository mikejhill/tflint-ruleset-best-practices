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

With `any`, Terraform accepts every value, so a typo or wrong shape fails deep inside the module, or not at all, instead of at the call.

## How to fix

Spell the type out. Use `optional(<type>, <default>)` for attributes callers may leave out.
