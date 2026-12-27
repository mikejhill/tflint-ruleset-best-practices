# secret_data_source

Reports data sources that return a secret and have an ephemeral resource of the same type: AWS Secrets Manager secret versions and random passwords, EKS cluster tokens, SSM parameters with `with_decryption = true` (except AWS's own under `/aws/service/`), Azure Key Vault secrets, Google secret versions (unless `fetch_secret_data = false`) and service account tokens, and Vault KV v2 secrets.

Applies to: every module.

## Example

```hcl
data "aws_secretsmanager_secret_version" "db" { # issue
  secret_id = "db"
}
```

## Why

Terraform saves everything a data source reads in state and in plan files, in clear text. A write-only argument protects only the place the value goes to, not the read.

## How to fix

```hcl
ephemeral "aws_secretsmanager_secret_version" "db" {
  secret_id = "db"
}

resource "aws_db_instance" "this" {
  # ...
  password_wo         = ephemeral.aws_secretsmanager_secret_version.db.secret_string
  password_wo_version = 1
}
```

Terraform does not compare write-only values, so raise `password_wo_version` whenever the password changes. Otherwise the new password is never applied.

Ephemeral resources need Terraform 1.10+ and write-only arguments 1.11+. When the target has no write-only argument, suppress the finding and protect the state as a secret. Also suppress it for an SSM parameter of type `String`: the rule sees only `with_decryption`, not the parameter's type.
