# root_module_backend

Reports a root configuration with no `backend` or `cloud` block, or with `backend "local"`.

Applies to: root configurations (folders matched by `root_modules`).

## Why

Local state lives in one working copy: other people and pipelines cannot see or lock it, it is not backed up or encrypted, and it is lost with the checkout. Its lock only protects runs on the same machine.

The rule checks that a remote backend is declared. Whether that backend locks (for example `use_lockfile` on S3) is up to its settings; turn locking on.

## How to fix

Declare a remote backend with locking and encryption. Partial configuration keeps environment details out of source:

```hcl
terraform {
  backend "s3" {
    use_lockfile = true
    encrypt      = true
  }
}
```

```sh
terraform init -backend-config=backend/prod.hcl
```
