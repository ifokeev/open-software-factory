output "ssh_host" {
  value = "${var.runtime_name}.osf.internal"
}

output "ipv4_public" {
  value = hcloud_server.worker.ipv4_address
}
