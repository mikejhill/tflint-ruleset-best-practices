# Root configuration whose backend and version constraints are too loose.

terraform {
  required_version = ">= 1.10" # root_module_version_ceiling

  backend "s3" { # root_module_state_lock
    bucket = "example-state"
    key    = "state.tfstate"
    region = "us-east-1"
  }
}
