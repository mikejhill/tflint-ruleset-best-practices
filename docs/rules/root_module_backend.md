# root_module_backend

Reports a root configuration with no `backend` or `cloud` block, or with `backend "local"`.

Applies to: root configurations (folders matched by `root_modules`).

## Why

Local state is a file on one machine. Other people and pipelines cannot read it or take its lock, so they plan against stale state or overwrite each other, and it is only as durable as that machine.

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
