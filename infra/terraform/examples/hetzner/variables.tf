variable "runtime_name" {
  type    = string
  default = "hetzner-eu-1"
}

variable "server_type" {
  type    = string
  default = "cx22"
}

variable "location" {
  type    = string
  default = "fsn1"
}

variable "operator_ssh_public_key" {
  type        = string
  description = "Your SSH public key (e.g. from 1Password SSH Agent)."
}

variable "mesh_control_url" {
  type        = string
  default     = ""
  description = "Leave blank for Tailscale Free, or pass https://mesh.yourdomain.com for Headscale."
}

variable "mesh_preauth_key" {
  type        = string
  sensitive   = true
  description = "Single-use, 10-minute TTL pre-auth key tagged tag:osf-runtime."
}
