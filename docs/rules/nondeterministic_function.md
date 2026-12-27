# nondeterministic_function

Reports `timestamp()`, `plantimestamp()`, `uuid()`, and `bcrypt()` in resource arguments and module inputs, directly or through locals.

Applies to: every module.

## Example

```hcl
resource "aws_s3_object" "report" {
  key = "report-${timestamp()}.txt" # issue
}
```

## Why

These functions return a new value on every run, so every plan shows a change. Real changes get lost in the noise, and some arguments replace the resource each time.

## How to fix

Use `time_static` or `random_uuid`, which keep their value in state, or pass the value in.

Not reported:

- Paths listed in `lifecycle.ignore_changes`.
- `triggers_replace` of `terraform_data` and `triggers` of `null_resource`, where running every time may be the purpose.
- A local's other attributes: `local.config.name` is fine when only `local.config.created` changes.
- Values that cannot reach the result: a fallback that `try` or `coalesce` can never reach, a key that a later `merge` argument replaces, a branch that never runs, and objects with `count = 0`.
- The `store` block of `terraform_data` when it sets a `version`, which then decides when it changes.
- Comparisons with the time, which give the same answer in almost every plan.
