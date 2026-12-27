# provisioner

Reports `provisioner` blocks in resources.

Applies to: every module.

## Example

```hcl
resource "aws_instance" "web" {
  provisioner "remote-exec" { # issue
    inline = ["sudo apt-get install -y nginx"]
  }
}
```

## Why

A provisioner's effects appear in no plan and no state, so nobody can review them and Terraform cannot detect or repair drift. When a create-time provisioner fails, Terraform taints the resource and the next apply replaces it, unless `on_failure = continue` hides the failure. HashiCorp calls provisioners a last resort.

## How to fix

Use a provider resource, a machine image or user data, or a separate step outside Terraform. When nothing else works, suppress the finding with the reason.
