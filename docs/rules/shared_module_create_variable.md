# shared_module_create_variable

Reports when the module has no `variable "create"`, or it is not `type = bool`, `default = true`, and `nullable = false`.

Applies to: shared modules (folders matched by `shared_modules`).

## Example

```hcl
variable "create" {
  description = "Controls whether any resource in this module is created"
  type        = bool
  default     = true
  nullable    = false
}
```

## How to fix

Add the variable exactly as shown. It lets a caller switch the whole module off.
