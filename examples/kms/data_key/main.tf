resource "vkcs_kms_key" "data_key_kek" {
  name             = "data_key_kek"
  type             = "aes256-gcm96"
  deletion_allowed = true
}
