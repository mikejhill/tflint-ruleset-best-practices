# shared_module_provider

Reports when the module has a `provider` block.

Applies to: shared modules (folders matched by `shared_modules`).

## Example

```hcl
provider "aws" { # issue
  region = "us-east-1"
}
```

## How to fix

Remove it. Declare providers in `required_providers`, with `configuration_aliases` when the module needs more than one, and let callers pass `providers = { ... }`.
