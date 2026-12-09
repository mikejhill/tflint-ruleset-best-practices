# root_module_backend

Reports a root configuration with no `backend` or `cloud` block, or with `backend "local"`.

Applies to: root configurations (folders matched by `root_modules`).

## Why

Local state lives on one machine, has no locking, and is lost with the checkout. Two people or two pipelines applying at once corrupt it.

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
