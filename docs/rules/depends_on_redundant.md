# depends_on_redundant

Flags `depends_on` entries whose ordering Terraform already enforces through references.

| | |
|---|---|
| Severity | error |
| Enabled by default | yes |
| Autofix | yes (`tflint --fix`) |
| Applies to | `resource`, `data`, `ephemeral`, `module` blocks |

## Example

```hcl
resource "aws_iam_role" "lambda" { ... }

resource "aws_lambda_function" "fn" {
  role       = aws_iam_role.lambda.arn
  depends_on = [aws_iam_role.lambda]   # direct: already referenced
}

resource "aws_subnet" "a" {
  vpc_id = aws_vpc.main.id
}

resource "aws_network_interface" "eni" {
  subnet_id  = aws_subnet.a.id
  depends_on = [aws_vpc.main]          # transitive: eni -> subnet -> vpc
}

resource "null_resource" "x" {
  depends_on = [null_resource.a, null_resource.a]   # duplicate
}
```

```
Warning: Redundant depends_on entry: aws_lambda_function.fn already references aws_iam_role.lambda (main.tf:32), which implies this dependency
Warning: Redundant depends_on entry: dependency on aws_vpc.main is already implied via aws_network_interface.eni -> aws_subnet.a -> aws_vpc.main
Warning: Redundant depends_on entry: "null_resource.a" is listed more than once in depends_on
```

## Why

`depends_on` is meant for **hidden** dependencies that Terraform cannot infer, such as an IAM policy attachment that a Lambda invocation needs. A redundant entry:

- **Hides intent.** Readers can't tell real hidden dependencies from noise.
- **Rots.** When the reference is later removed, the stale `depends_on` keeps an ordering nobody asked for.
- **Is copied.** Unneeded `depends_on` spreads as cargo cult, including onto data sources and modules, where it has real costs (see [depends_on_data_source](depends_on_data_source.md) and [depends_on_module](depends_on_module.md)).

## Detection

A static dependency graph is built per module. See [How it works](../design.md#dependency-model). An entry `T` in block `B`'s `depends_on` is redundant when:

1. **Direct**: `B` references `T` anywhere in its arguments, nested blocks or `dynamic` blocks (any instance, e.g. `T[0].id`).
2. **Duplicate**: `T` appears earlier in the same list.
3. **Transitive** (configurable): `T` is reachable from `B` through other references, locals, or other `depends_on` entries. `B`'s own `depends_on` entries for `T` are excluded from the search.

Removing every flagged entry at once is safe. In an acyclic graph, an edge implied by another path can be dropped without changing reachability, even when several such edges are dropped together.

### Not counted as references (conservative)

- References to **module outputs** (`module.m.out`) do not imply `depends_on = [module.m]`, which waits for *every* object in the module.
- `lifecycle` (`replace_triggered_by`, `precondition`, `postcondition`), `provisioner`, `connection`.
- `provider` / `providers` meta-arguments and provider configuration.
- `var.*` (inputs have no in-module dependencies).

These can only cause missed findings, not false ones.

## Configuration

| Option | Type | Default | Description |
|---|---|---|---|
| `transitive` | bool | `true` | Also detect redundancy through chains of references. `false` limits the rule to direct references and duplicates. |

```hcl
rule "depends_on_redundant" {
  enabled    = true
  transitive = false
}
```

## Autofix

`tflint --fix` removes each flagged entry together with its separating comma. If every entry is redundant, it removes the whole `depends_on` argument. Run `terraform fmt` afterwards to normalize whitespace.

## How to fix manually

Delete the entry. If the dependency is real but hidden, keep `depends_on` and point it at the object that is actually hidden (not one already referenced).
