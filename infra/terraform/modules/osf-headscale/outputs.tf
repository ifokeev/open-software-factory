output "cloud_init_user_data" {
  value       = local.cloud_init_user_data
  sensitive   = true
  description = "Rendered Ubuntu 24.04 LTS #cloud-config user_data for Headscale + Caddy + Litestream."
}

output "acl_hujson" {
  value       = local.acl_hujson
  description = "Rendered asymmetric one-way Headscale ACL policy."
}
