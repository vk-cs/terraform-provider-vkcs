resource "vkcs_kms_key" "datakey_key" {
  name             = "datakey_key"
  type             = "aes256-gcm96"
  deletion_allowed = true
}
