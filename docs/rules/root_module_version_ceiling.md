# root_module_version_ceiling

Reports `required_version` and provider version constraints made only of `>=`, `>`, and `!=` parts.

Applies to: root configurations (folders matched by `root_modules`).

## Example

```hcl
terraform {
  required_version = ">= 1.9" # issue
}
```

## Why

The next `init -upgrade`, or a new machine, can pull in a major version with breaking changes. A root configuration decides versions for everything it calls, so it is the place to choose them.

## How to fix

`required_version = "~> 1.17.0"` and `version = "~> 6.12"` for providers, plus a committed `.terraform.lock.hcl`. Shared modules do the opposite and set only minimums (`shared_module_version_floor`).
