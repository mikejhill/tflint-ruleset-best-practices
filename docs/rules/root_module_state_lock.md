# root_module_state_lock

Reports `backend "s3"` blocks with a `bucket` and a `key` but neither `use_lockfile = true` nor `dynamodb_table`.

Applies to: root configurations (folders matched by `root_modules`).

## Example

```hcl
terraform {
  backend "s3" { # issue
    bucket = "example-state"
    key    = "prod.tfstate"
    region = "us-east-1"
  }
}
```

## Why

The S3 backend does not lock by default. Two runs at the same time can overwrite each other's state and lose track of real resources.

## How to fix

Set `use_lockfile = true` (Terraform 1.10+). `dynamodb_table` also counts, but Terraform has deprecated it. A block without `bucket` or `key` is partial configuration, which may get its lock from `-backend-config`, so it is not reported. If you pass only the lock with `-backend-config`, write it in the block instead, or suppress the finding.
