resource "cloudsigma_server" "uefi" {
  cpu           = 2000
  memory        = 512 * 1024 * 1024
  name          = "uefi-server"
  vnc_password  = "replace-me"
  firmware_type = "uefi"
}
