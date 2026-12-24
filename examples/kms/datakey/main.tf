resource "vkcs_kms_key" "datakey_kek" {
  name             = "datakey_kek"
  type             = "aes256-gcm96"
  deletion_allowed = true
}
