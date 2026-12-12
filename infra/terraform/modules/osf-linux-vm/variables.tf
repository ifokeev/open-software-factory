variable "runtime_name" {
  type        = string
  description = "Runtime identifier matching runtimes/<name>.yaml (used as hostname and runner name)."
}

variable "operator_ssh_public_key" {
  type        = string
  description = "SSH public key for the osf-admin bootstrap user (never embed private keys)."
}

variable "arch" {
  type        = string
  default     = "arm64"
  description = "CPU architecture (arm64 or x86_64)."
  validation {
    condition     = contains(["arm64", "x86_64"], var.arch)
    error_message = "arch must be 'arm64' or 'x86_64'."
  }
}

variable "osf_version" {
  type        = string
  default     = "latest"
  description = "Open Software Factory release tag for osf / osf-run binaries."
}

variable "osf_release_base_url" {
  type        = string
  default     = "https://github.com/open-software-factory/open-software-factory/releases"
  description = "Base URL for downloading osf / osf-run static Go binaries."
}

variable "runner_version" {
  type        = string
  default     = "2.323.0"
  description = "GitHub actions/runner version installed on the VM."
}

variable "runner_labels" {
  type        = list(string)
  default     = ["self-hosted", "osf"]
  description = "Labels advertised by this runtime."
}

variable "enable_mesh" {
  type        = bool
  default     = true
  description = "Install Tailscale client and join the management overlay (Tailscale Free or Headscale)."
}

variable "mesh_control_url" {
  type        = string
  default     = ""
  description = "Empty string uses Tailscale Free; set HTTPS URL for self-hosted Headscale."
}

variable "mesh_preauth_key" {
  type        = string
  default     = ""
  sensitive   = true
  description = "Single-use, 10-minute TTL, tag-locked (tag:osf-runtime) WireGuard pre-auth key."
}

variable "enable_tailscale_ssh" {
  type        = bool
  default     = true
  description = "Enable Tailscale SSH (recommended when using Tailscale Free)."
}

variable "allow_public_ssh" {
  type        = bool
  default     = false
  description = "Keep false when using Tailscale/Headscale or OrbStack/Lima so UFW drops all public inbound traffic."
}
