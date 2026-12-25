data "vkcs_kms_datakey" "datakey" {
  key  = vkcs_kms_key.datakey_kek.name
  type = "plaintext"
}

output "datakey_ciphertext" {
  value = data.vkcs_kms_datakey.datakey.ciphertext
}

output "datakey_plaintext" {
  value     = data.vkcs_kms_datakey.datakey.plaintext
  sensitive = true
}
