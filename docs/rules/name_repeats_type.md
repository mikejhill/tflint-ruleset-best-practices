# name_repeats_type

Reports when a block name repeats words of its type, a module name contains `module`, or a variable or output name ends in `_var`, `_variable`, `_output`, or `_out`.

Applies to: every module.

## Example

```hcl
resource "aws_s3_bucket" "logs_bucket" {} # issue: use "logs"
module "vpc_module" {}                    # issue: use "vpc"
variable "region_var" {}                  # issue: use "region"

```

## How to fix

Name the block for its role, or `this` when it is the only one of its type. Plural and singular forms count as the same word.
