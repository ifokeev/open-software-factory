terraform {
  required_version = ">= 1.6"
  required_providers {
    hcloud = {
      source  = "hetznercloud/hcloud"
      version = "~> 1.49"
    }
  }
}

module "vm_spec" {
  source = "../../modules/osf-linux-vm"

  runtime_name            = var.runtime_name
  operator_ssh_public_key = var.operator_ssh_public_key
  arch                    = "x86_64"
  enable_mesh             = true
  mesh_control_url        = var.mesh_control_url
  mesh_preauth_key        = var.mesh_preauth_key
  allow_public_ssh        = false
}

# Drop 100% of public inbound traffic (bootstrap & SSH go exclusively over Tailscale/Headscale).
resource "hcloud_firewall" "osf_deny_all" {
  name = "osf-${var.runtime_name}-deny-all"
}

resource "hcloud_ssh_key" "operator" {
  name       = "osf-${var.runtime_name}-operator"
  public_key = var.operator_ssh_public_key
}

resource "hcloud_server" "worker" {
  name         = var.runtime_name
  image        = "ubuntu-24.04"
  server_type  = var.server_type
  location     = var.location
  ssh_keys     = [hcloud_ssh_key.operator.id]
  firewall_ids = [hcloud_firewall.osf_deny_all.id]
  user_data    = module.vm_spec.cloud_init_user_data
}
