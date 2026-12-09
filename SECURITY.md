# Security policy

## Supported versions

Only the latest release receives fixes.

## Reporting a vulnerability

Report privately through [GitHub private vulnerability reporting](https://github.com/mikejhill/tflint-ruleset-best-practices/security/advisories/new). Do not open a public issue.

Include the affected version, a minimal configuration that reproduces the problem, and its impact. Expect an acknowledgement within a week.

## Release integrity

Release archives carry GitHub artifact attestations, which `tflint --init` verifies. To verify by hand:

```sh
gh attestation verify tflint-ruleset-best-practices_linux_amd64.zip --repo mikejhill/tflint-ruleset-best-practices
```
