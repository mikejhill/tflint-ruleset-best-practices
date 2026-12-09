# shared_module_backend

Reports when a `terraform` block has a `backend` or `cloud` block.

Applies to: shared modules (folders matched by `shared_modules`).

## Example

```hcl
terraform {
  backend "s3" {} # issue
}
```

## How to fix

Remove it. State belongs to the root configuration that calls the module.
