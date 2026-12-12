locals {
  go_arch     = var.arch == "x86_64" ? "amd64" : "arm64"
  runner_arch = var.arch == "x86_64" ? "x64" : "arm64"

  cloud_init_user_data = templatefile("${path.module}/cloud-init.yaml.tftpl", {
    runtime_name            = var.runtime_name
    operator_ssh_public_key = var.operator_ssh_public_key
    go_arch                 = local.go_arch
    runner_arch             = local.runner_arch
    osf_version             = var.osf_version
    osf_release_base_url    = var.osf_release_base_url
    runner_version          = var.runner_version
    enable_mesh             = var.enable_mesh
    mesh_control_url        = var.mesh_control_url
    mesh_preauth_key        = var.mesh_preauth_key
    enable_tailscale_ssh    = var.enable_tailscale_ssh
    allow_public_ssh        = var.allow_public_ssh
  })
}
