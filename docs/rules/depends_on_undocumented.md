# depends_on_undocumented

Reports when a `depends_on` has no comment on the line above it or inside it.

Applies to: every module.

## Example

```hcl
resource "aws_lambda_function" "this" {
  depends_on = [aws_iam_role_policy.this]
}
```

Any comment on the line above `depends_on` or inside its brackets counts, so this example has none.

```hcl
resource "aws_lambda_function" "this" {
  # The function assumes the role at create time, so its inline policy must exist first.
  depends_on = [aws_iam_role_policy.this]
}
```

## How to fix

Add a comment naming the dependency Terraform cannot see, for example `# The function assumes the role at create time, so its inline policy must exist first.`
