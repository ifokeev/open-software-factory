variable "server_domain" {
  type        = string
  description = "Gray-cloud Cloudflare DNS A/AAAA record pointing directly to this server (e.g. mesh.example.com)."
}

variable "operator_ssh_public_key" {
  type        = string
  description = "Operator SSH public key."
}

variable "operator_user" {
  type    = string
  default = "operator@"
}

variable "r2_bucket" {
  type    = string
  default = "osf-headscale-backups"
}

variable "r2_endpoint" {
  type    = string
  default = ""
}

variable "server_type" {
  type    = string
  default = "cx22"
}

variable "location" {
  type    = string
  default = "fsn1"
}

variable "ssh_allowed_cidrs" {
  type        = list(string)
  default     = ["0.0.0.0/0", "::/0"]
  description = "Restrict port 22 to your home/office IP CIDRs in production."
}
