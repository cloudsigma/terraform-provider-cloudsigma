variable "library_drive_uuid" {
  type = string
}

data "cloudsigma_library_drive" "source" {
  uuid = var.library_drive_uuid
}

resource "cloudsigma_drive" "foobar" {
  media              = "disk"
  name               = "library-clone"
  size               = max(data.cloudsigma_library_drive.source.size, 20 * 1024 * 1024 * 1024)
  clone_drive_id     = data.cloudsigma_library_drive.source.id
  clone_from_library = true
}
