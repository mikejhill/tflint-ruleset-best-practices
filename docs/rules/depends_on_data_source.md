# depends_on_data_source

Flags `depends_on` on `data` blocks.

| | |
|---|---|
| Severity | error |
| Enabled by default | yes |
| Autofix | no |

## Example

```hcl
data "aws_subnets" "all" {
  filter {
    name   = "vpc-id"
    values = [var.vpc_id]
  }
  depends_on = [aws_subnet.a]   # flagged
}
```

## Why

If any `depends_on` target has pending changes in a plan, Terraform **defers the data source read to apply time**. All of its attributes become `(known after apply)`, and that cascades:

- Dependent resources show spurious diffs and sometimes **forced replacements**, on every plan where the target changes.
- Plans stop being reviewable, because real changes drown in "known after apply" noise.
- Validation that relies on the data (preconditions, `for_each` keys) can fail with "value depends on resource attributes that cannot be determined until apply".

## How to fix

Reference an attribute of the object instead, so the dependency is precise and the value stays known when possible:

```hcl
data "aws_subnets" "all" {
  filter {
    name   = "vpc-id"
    values = [aws_subnet.a.vpc_id]   # implicit dependency, no depends_on
  }
}
```

If the data source must read something created by a resource but has no attribute to reference, consider whether the data source is needed at all: the resource's own attributes usually expose the same information.

## Suppressing

When the deferral is intended:

```hcl
  # tflint-ignore: depends_on_data_source
  depends_on = [aws_s3_object.config]
```
