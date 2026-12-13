output "ipv4_public" {
  value = hcloud_server.headscale.ipv4_address
}

output "control_url" {
  value = "https://${var.server_domain}"
}
