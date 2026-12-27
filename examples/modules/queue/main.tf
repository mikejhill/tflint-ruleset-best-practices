# Shared module with one finding per shared-module rule. It has no README
# (shared_module_readme), and its variable "create" is nullable
# (shared_module_create_variable).

terraform {
  required_version = ">= 1.9"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.0" # shared_module_version_floor
    }
  }

  backend "s3" {} # shared_module_backend
}

provider "aws" { # shared_module_provider
  region = "us-east-1"
}

variable "create" { # shared_module_create_variable
  type    = bool
  default = true
}

variable "queue_url" {
  type = string
}

variable "create_policy" { # shared_module_create_flag: turns nothing off
  type    = bool
  default = true
}

resource "aws_sqs_queue" "this" {
  count = var.create ? 1 : 0

  name = "example"
}

resource "aws_sqs_queue" "dead_letter" { # shared_module_secondary_toggle
  count = var.create ? 1 : 0

  name = "example-dlq"
}

resource "aws_sqs_queue_policy" "this" { # shared_module_create_gate
  queue_url = var.queue_url
  policy    = "{}"
}

variable "environment" { # shared_module_nullable_variable
  type    = string
  default = "dev"
}

module "alarms" {
  source = "../alarms" # shared_module_parent_source
  create = var.create

  threshold = var.environment == "prod" ? 10 : 100 # shared_module_environment_switch
  prefix    = terraform.workspace                  # shared_module_workspace
}

output "queue" {
  value = try(aws_sqs_queue.this[0], null) # shared_module_output_object
}

# Rules must skip this block: it names addresses and creates nothing.
moved {
  from = aws_sqs_queue.sqs_queue
  to   = aws_sqs_queue.this
}
