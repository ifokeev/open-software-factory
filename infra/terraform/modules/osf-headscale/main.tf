locals {
  acl_hujson = templatefile("${path.module}/acl.hujson.tftpl", {
    operator_user = var.operator_user
  })

  cloud_init_user_data = templatefile("${path.module}/cloud-init.yaml.tftpl", {
    server_domain           = var.server_domain
    operator_ssh_public_key = var.operator_ssh_public_key
    headscale_version       = var.headscale_version
    litestream_version      = var.litestream_version
    r2_bucket               = var.r2_bucket
    r2_endpoint             = var.r2_endpoint
    arch                    = var.arch
    acl_hujson_b64          = base64encode(local.acl_hujson)
  })
}
