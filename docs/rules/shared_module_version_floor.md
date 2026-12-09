# shared_module_version_floor

Reports `required_version` and `required_providers` version constraints in a shared module that are not pure minimums (`>= X.Y`).

Applies to: shared modules (folders matched by `shared_modules`).

## Example

```hcl
terraform {
  required_version = "~> 1.9" # issue: blocks 2.x callers

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = ">= 5.0, < 7.0" # issue: upper bound
    }
  }
}
```

## Why

Every module in a configuration must agree on one provider version. Upper bounds and pins in a shared module make callers' upgrades fail to resolve until the module is republished, which is the most common source of dependency deadlock in Terraform estates. HashiCorp's guidance: modules declare the minimum version they need, root configurations decide the exact version, and the lock file records it.

## How to fix

```hcl
terraform {
  required_version = ">= 1.9"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = ">= 5.0"
    }
  }
}
```

Pin with `~>` in the root configuration and commit `.terraform.lock.hcl` there.
