data "vkcs_kms_data_key" "data_key" {
  name = vkcs_kms_key.data_key_kek.name
  type = "plaintext"
}

output "data_key_ciphertext" {
  value = data.vkcs_kms_data_key.data_key.ciphertext
}

output "data_key_plaintext" {
  value     = data.vkcs_kms_data_key.data_key.plaintext
  sensitive = true
}
