# shared_module_parent_source

Reports module calls with a source outside the module's own folder.

Applies to: shared modules (folders matched by `shared_modules`).

## Example

```hcl
module "vpc" {
  source = "../vpc" # issue
}
```

## Why

The module can no longer be published, copied, or versioned alone, and it creates a dependency its caller can neither see nor replace.

## How to fix

Take what the other module provides as an input, and let the root configuration call both. If the nested module already has resources, add a `moved` block to the root configuration, or Terraform destroys and recreates them. Apply only when the plan shows "has moved" or "(moved from ...)" for every existing resource, and destroys or replaces nothing:

```hcl
moved {
  from = module.application.module.vpc
  to   = module.vpc
}
```

One block moves a whole call with all its instances if their keys stay the same. When keys change, write one block per instance.

Keep internal parts under `./modules`. If the modules are always released together from one repository and callers use its `//` subfolder sources, this works, and you can disable the rule.
