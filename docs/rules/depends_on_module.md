# depends_on_module

Flags `depends_on` on `module` blocks.

| | |
|---|---|
| Severity | error |
| Enabled by default | yes |
| Autofix | no |

## Example

```hcl
module "app" {
  source     = "./modules/app"
  depends_on = [aws_vpc.main]   # flagged
}
```

## Why

`depends_on` on a module call applies to **every object inside the module**:

- **Serialization**: every resource in the module waits for every target, even those that don't need it. Large modules lose all parallelism with the rest of the configuration.
- **Deferred data sources**: every `data` block in the module is deferred to apply time whenever a target has pending changes (see [depends_on_data_source](depends_on_data_source.md)). This is a common source of unexplained "known after apply" diffs and replacements inside third-party modules.
- **Opaque intent**: the caller can't tell which part of the module actually needs the target.

## How to fix

Pass what the module needs as an input variable, so only the objects that use it wait for it:

```hcl
module "app" {
  source = "./modules/app"
  vpc_id = aws_vpc.main.id
}
```

If the module has no suitable input, add one (for example `var.ready`) and reference it only from the inner resources that need the ordering.

## Suppressing

```hcl
  # tflint-ignore: depends_on_module
  depends_on = [helm_release.crds]
```
