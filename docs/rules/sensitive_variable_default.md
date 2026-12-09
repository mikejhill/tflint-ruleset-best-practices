# sensitive_variable_default

Reports a variable with `sensitive = true` and a non-null `default`.

Applies to: every module.

## Example

```hcl
variable "db_password" {
  type      = string
  sensitive = true
  default   = "change-me" # issue
}
```

## Why

`sensitive` only hides the value in plan output. A default puts the secret in source control, and callers that forget the input silently get it.

## How to fix

Remove the default (or set `default = null` with `nullable = true` when the input is optional). Supply the value at run time from a secret store, preferably through an ephemeral resource or a write-only argument so it stays out of state.
