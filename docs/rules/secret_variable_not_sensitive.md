# secret_variable_not_sensitive

Reports a string variable whose name ends in `password`, `passphrase`, `secret`, `token`, `private_key`, `secret_key`, `api_key`, or `connection_string`, and that sets neither `sensitive = true` nor `ephemeral = true`.

Applies to: every module.

## Example

```hcl
variable "db_password" { # issue
  type = string
}
```

## Why

Terraform prints unmarked values in plans, logs, and error messages, and every output or resource that uses them does the same.

## How to fix

Set `sensitive = true`. If only write-only arguments, provider configuration, or other ephemeral values use it, also set `ephemeral = true` (Terraform 1.10+), which keeps it out of state and plan files.

A name that goes on (`secret_name`, `token_ttl`) is not reported.
