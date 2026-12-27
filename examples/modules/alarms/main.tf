# Called by modules/queue, which should not reach out to it.

variable "create" {
  type     = bool
  default  = true
  nullable = false
}

variable "threshold" {
  type = number
}

variable "prefix" {
  type = string
}
