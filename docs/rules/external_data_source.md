# external_data_source

Reports `external` data sources.

Applies to: every module.

## Example

```hcl
data "external" "git" { # issue
  program = ["bash", "sha.sh"]
}
```

## Why

The program runs on every plan and refresh, before anyone reviews it. It slows each run, and its result depends on what is installed on the machine.

## How to fix

Use a data source from a provider, or compute the value in the pipeline and pass it as a variable.
