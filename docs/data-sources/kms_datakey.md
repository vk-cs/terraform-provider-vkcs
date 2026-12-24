---
subcategory: "Key Management Service (KMS)"
layout: "vkcs"
page_title: "vkcs: vkcs_kms_datakey"
description: |-
  Generate a data encryption key using a KMS key within VKCS.
---

# vkcs_kms_datakey

Data source that generates a new high-entropy datakey and returns it encrypted with the named KMS key.

This data source is intended for envelope encryption: encrypt your data locally with the generated `plaintext` key and store only the `ciphertext` next to it. To recover the datakey later, pass `ciphertext` to `vkcs_kms_key_decrypt`.

~> **Note:** A new datakey is generated every time Terraform reads this data source, so `ciphertext` and `plaintext` change on every plan and refresh.

With `type = "plaintext"`, the returned `plaintext` is marked as sensitive but is stored in Terraform state. Use `type = "wrapped"` if you only need the encrypted datakey.

## Example Usage

```terraform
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
```

## Argument Reference

- `key` **required** *string* &rarr; Name of the KMS key used to encrypt the generated datakey.

- `type` **required** *string* &rarr; Type of the datakey to generate: `plaintext` returns both the plaintext and the encrypted datakey, `wrapped` returns only the encrypted datakey.

## Attributes Reference

In addition to all arguments above, the following attributes are exported:

- `ciphertext` *string* &rarr; Generated datakey encrypted with the named KMS key.

- `id` *string* &rarr; Hexadecimal SHA-256 hash of the returned ciphertext and plaintext.

- `plaintext` sensitive *string* &rarr; Generated datakey in plaintext, encoded in Base64. Empty when `type` is `wrapped`.
