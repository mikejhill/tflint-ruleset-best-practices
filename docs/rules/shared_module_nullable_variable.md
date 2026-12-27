# shared_module_nullable_variable

Reports variables with a non-null `default` and no `nullable` argument. `create` has its own rule.

Applies to: shared modules (folders matched by `shared_modules`).

## Example

```hcl
variable "retention_days" { # issue
  type    = number
  default = 30
}
```

## Why

Variables are nullable by default. A caller that passes `null`, often from its own optional variable, gets `null` instead of the default, and the provider fails or picks its own value.

## How to fix

Set `nullable = false`, so `null` means "use the default". If `null` has a meaning of its own, say so with `nullable = true`.
