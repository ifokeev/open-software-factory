variable "server_domain" {
  type        = string
  description = "DNS-only (gray-cloud) domain pointing to the Headscale micro-VPS (e.g. mesh.example.com)."
}

variable "operator_ssh_public_key" {
  type        = string
  description = "SSH public key for the osf-admin user."
}

variable "operator_user" {
  type        = string
  default     = "operator@"
  description = "Headscale operator username added to group:operators."
}

variable "headscale_version" {
  type        = string
  default     = "0.25.1"
  description = "Headscale release version."
}

variable "litestream_version" {
  type        = string
  default     = "0.3.13"
  description = "Litestream release version for continuous SQLite backups to Cloudflare R2."
}

variable "r2_bucket" {
  type        = string
  default     = "osf-headscale-backups"
  description = "Cloudflare R2 bucket name for Litestream SQLite replication."
}

variable "r2_endpoint" {
  type        = string
  default     = ""
  description = "Cloudflare R2 S3-compatible endpoint (https://<account-id>.r2.cloudflarestorage.com)."
}

variable "arch" {
  type        = string
  default     = "amd64"
  description = "CPU architecture (amd64 or arm64)."
  validation {
    condition     = contains(["amd64", "arm64"], var.arch)
    error_message = "arch must be 'amd64' or 'arm64'."
  }
}
