# shared_module_readme

Reports when the module folder has no `README.md` with `<!-- BEGIN_TF_DOCS -->` and `<!-- END_TF_DOCS -->` markers.

Applies to: shared modules (folders matched by `shared_modules`).

## Example

```markdown
# My module

<!-- BEGIN_TF_DOCS -->
<!-- END_TF_DOCS -->
```

## How to fix

terraform-docs fills the markers with the inputs and outputs, and its `--output-check` silently skips a module without them.
