# hardcoded_ami_id

Reports string literals that are AMI IDs (`ami-` followed by 8 or 17 hex digits).

Applies to: every module, with the same scan as [hardcoded_arn](hardcoded_arn.md).

## Example

```hcl
resource "aws_instance" "web" {
  ami = "ami-0abcdef1234567890" # issue
}
```

## Why

AMI IDs are regional and get deprecated. A literal ID breaks in other regions and silently pins old, unpatched images.

## How to fix

Look the image up, or take it as an input:

```hcl
data "aws_ssm_parameter" "al2023" {
  name = "/aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-x86_64"
}

resource "aws_instance" "web" {
  ami = data.aws_ssm_parameter.al2023.value
}
```

Pin a specific image deliberately through a variable whose value lives in the root configuration's inputs.
