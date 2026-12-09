# Root configuration with one finding per general rule, and no backend
# (root_module_backend). The lambda's depends_on is both redundant and
# undocumented, so it carries no comment.

terraform {
  required_version = "~> 1.10"
}

data "terraform_remote_state" "network" { # remote_state_data_source
  backend = "s3"
  config = {
    bucket = "example-state"
    key    = "network.tfstate"
    region = "us-east-1"
  }
}

variable "db_password" {
  type      = string
  sensitive = true
  default   = "change-me" # sensitive_variable_default
}

variable "subnet_ids" {
  type    = list(string)
  default = []
}

resource "aws_iam_role" "lambda_role" { # name_repeats_type
  name               = "example"
  assume_role_policy = "{}"
}

resource "aws_iam_role_policy_attachment" "logs" {
  role       = aws_iam_role.lambda_role.name
  policy_arn = "arn:aws:iam::aws:policy/service-role/AWSLambdaBasicExecutionRole" # hardcoded_arn
}

resource "aws_instance" "web" {
  count         = length(var.subnet_ids) # count_from_length
  ami           = "ami-0abcdef1234567890" # hardcoded_ami_id
  instance_type = "t3.micro"
  subnet_id     = var.subnet_ids[count.index]
}

resource "aws_lambda_function" "this" {
  function_name = "example"
  role          = aws_iam_role.lambda_role.arn
  runtime       = "python3.13"
  handler       = "index.handler"
  filename      = "lambda.zip"

  depends_on = [aws_iam_role.lambda_role]
}

data "aws_iam_policy_document" "read" {
  statement {
    actions   = ["s3:GetObject"]
    resources = ["*"]
  }

  # The function must exist first.
  depends_on = [aws_lambda_function.this] # depends_on_data_source
}

module "queue" {
  source = "../../modules/queue"

  queue_url = "https://sqs.us-east-1.amazonaws.com/000000000000/example"
}

module "app" {
  source = "../../local/app"

  # Hidden dependency: logs must be writable first.
  depends_on = [aws_iam_role_policy_attachment.logs] # depends_on_module
}

# Blocks that describe state changes are not scanned: no hardcoded_arn here.
import {
  to = aws_iam_role_policy_attachment.logs
  id = "example/arn:aws:iam::aws:policy/service-role/AWSLambdaBasicExecutionRole"
}

moved {
  from = aws_iam_role.lambda
  to   = aws_iam_role.lambda_role
}

removed {
  from = aws_iam_role.legacy

  lifecycle {
    destroy = false
  }
}

# Ephemeral resources are scanned like resources.
ephemeral "aws_secretsmanager_secret_version" "db" {
  secret_id = "arn:aws:secretsmanager:us-east-1:123456789012:secret:db" # hardcoded_arn
}
