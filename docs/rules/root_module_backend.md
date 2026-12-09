# root_module_backend

Reports a root configuration with no `backend` or `cloud` block, or with `backend "local"`.

Applies to: root configurations (folders matched by `root_modules`).

## Why

A root configuration is where a team and its pipelines plan and apply, so its state needs to be one shared copy. The local backend leaves sharing, locking, durability, and access control to whatever filesystem holds the file. Remote backends can provide them (check that locking and encryption are on in the backend's settings), and are what HashiCorp recommends for any shared configuration.

The rule only checks that a non-local backend or a cloud block is declared. Whether that backend locks and encrypts depends on its settings.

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
