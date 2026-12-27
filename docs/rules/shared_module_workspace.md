# shared_module_workspace

Reports `terraform.workspace`, and OpenTofu's `tofu.workspace`, in shared modules.

Applies to: shared modules (folders matched by `shared_modules`).

## Example

```hcl
resource "aws_s3_bucket" "this" {
  bucket = "logs-${terraform.workspace}" # issue
}
```

## Why

The workspace is an input the caller never passes and the documentation never lists. The same call gives different results depending on the shell it runs in.

## How to fix

Take a variable, and let the root configuration pass `terraform.workspace` if it uses workspaces.
