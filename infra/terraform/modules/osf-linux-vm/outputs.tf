output "cloud_init_user_data" {
  value       = local.cloud_init_user_data
  sensitive   = true
  description = "Rendered Ubuntu 24.04 LTS #cloud-config user_data (contains zero OP_SERVICE_ACCOUNT_TOKEN or GitHub App secrets)."
}

output "runtime_name" {
  value       = var.runtime_name
  description = "Runtime hostname and runner name."
}

output "runner_labels" {
  value       = var.runner_labels
  description = "Configured GitHub Actions runner labels."
}

output "ssh_user" {
  value       = "osf-admin"
  description = "Bootstrap admin user for `osf runtime bootstrap`."
}
