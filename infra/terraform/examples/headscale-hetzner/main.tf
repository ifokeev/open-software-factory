terraform {
  required_version = ">= 1.6"
  required_providers {
    hcloud = {
      source  = "hetznercloud/hcloud"
      version = "~> 1.49"
    }
  }
}

module "headscale_spec" {
  source = "../../modules/osf-headscale"

  server_domain           = var.server_domain
  operator_ssh_public_key = var.operator_ssh_public_key
  operator_user           = var.operator_user
  r2_bucket               = var.r2_bucket
  r2_endpoint             = var.r2_endpoint
  arch                    = "amd64"
}

resource "hcloud_firewall" "headscale_edge" {
  name = "osf-headscale-edge"

  rule {
    direction  = "in"
    protocol   = "tcp"
    port       = "443"
    source_ips = ["0.0.0.0/0", "::/0"]
  }
  rule {
    direction  = "in"
    protocol   = "tcp"
    port       = "80"
    source_ips = ["0.0.0.0/0", "::/0"]
  }
  rule {
    direction  = "in"
    protocol   = "tcp"
    port       = "22"
    source_ips = var.ssh_allowed_cidrs
  }
}

resource "hcloud_ssh_key" "operator" {
  name       = "osf-headscale-operator"
  public_key = var.operator_ssh_public_key
}

resource "hcloud_server" "headscale" {
  name         = "osf-headscale"
  image        = "ubuntu-24.04"
  server_type  = var.server_type
  location     = var.location
  ssh_keys     = [hcloud_ssh_key.operator.id]
  firewall_ids = [hcloud_firewall.headscale_edge.id]
  user_data    = module.headscale_spec.cloud_init_user_data
}
