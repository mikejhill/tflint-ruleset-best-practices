# null_resource

Reports `null_resource` resources and `null_data_source` data sources.

Applies to: every module.

## Example

```hcl
resource "null_resource" "deploy" { # issue
  triggers = { version = var.app_version }
}
```

## Why

Terraform 1.4 and later include `terraform_data`, which does the same without an extra provider to install, pin, and update. Locals replace `null_data_source`.

## How to fix

```hcl
resource "terraform_data" "deploy" {
  triggers_replace = { version = var.app_version }
}
```

Terraform 1.9+ can move the state, so nothing runs again:

```hcl
moved {
  from = null_resource.deploy
  to   = terraform_data.deploy
}
```

Keep `triggers_replace` the same map as `triggers`. A value of another shape replaces the resource and runs its provisioners again.
