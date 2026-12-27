# shared_module_output_object

Reports outputs whose value is a whole resource or data source, also inside `try`, `one`, a conditional, or a `for` that copies it.

Applies to: shared modules (folders matched by `shared_modules`).

## Example

```hcl
output "role" {
  value = try(aws_iam_role.this[0], null) # issue
}
```

## Why

Every attribute of the provider's schema becomes part of the module's interface, including secret ones. A provider upgrade can then break callers, and nobody can tell which attributes they use.

## How to fix

Output the attributes callers need, one per output, or an object with chosen attributes. An output `type` that names the attributes also works (Terraform 1.15+), and is not reported. Neither is a whole module call, whose attributes are outputs someone chose.
