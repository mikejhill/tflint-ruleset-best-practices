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

Terraform 1.9+ can move the state:

```hcl
moved {
  from = null_resource.deploy
  to   = terraform_data.deploy
}
```

The moved state holds the triggers as an object. Write `triggers_replace` as an object with the same keys and string values, as above. A list, or a variable of type `map(string)`, has another type, so Terraform replaces the resource and runs its provisioners again. Apply only when the plan shows "has moved" or "(moved from ...)", and destroys or replaces nothing.
