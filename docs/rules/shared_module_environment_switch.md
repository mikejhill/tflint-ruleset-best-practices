# shared_module_environment_switch

Reports comparisons of `var.environment`, `var.env`, `var.stage`, `var.env_name`, or `var.environment_name` with a constant, and `contains([...], var.environment)`, outside variable validations. `var.stage` counts only when compared with a usual environment name such as `prod` or `staging`. A comparison with `""` is not reported.

Applies to: shared modules (folders matched by `shared_modules`).

## Example

```hcl
resource "aws_db_instance" "this" {
  multi_az = var.environment == "prod" # issue
}
```

## Why

The module decides what each environment gets. Callers cannot choose, staging cannot rehearse what production runs, and a new environment needs a module release.

## How to fix

Take the setting itself: `variable "multi_az"`. Each root configuration sets it. Using the name in tags or resource names is fine.
