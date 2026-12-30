variable "vnc_password" {
  type      = string
  sensitive = true
}

resource "cloudsigma_server" "uefi" {
  cpu           = 2000
  memory        = 512 * 1024 * 1024
  name          = "uefi-server"
  vnc_password  = var.vnc_password
  firmware_type = "uefi"
}
