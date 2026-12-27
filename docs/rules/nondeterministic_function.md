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

Use `time_static` or `random_uuid`, which keep their value in state, or pass the value in. Arguments listed in `lifecycle.ignore_changes`, and `terraform_data` and `null_resource` triggers, are not reported.
