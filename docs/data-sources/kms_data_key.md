---
subcategory: "Key Management Service (KMS)"
layout: "vkcs"
page_title: "vkcs: vkcs_kms_data_key"
description: |-
  Generate a data encryption key using a KMS key within VKCS.
---

# vkcs_kms_data_key

Data source that generates a new high-entropy data key and returns it encrypted with the named KMS key.

This data source is intended for envelope encryption: encrypt your data locally with the generated `plaintext` key and store only the `ciphertext` next to it. To recover the data key later, pass `ciphertext` to `vkcs_kms_key_decrypt`.

~> **Note:** A new data key is generated every time Terraform reads this data source, so `ciphertext` and `plaintext` change on every plan and refresh.

With `type = "plaintext"`, the returned `plaintext` is marked as sensitive but is stored in Terraform state. Use `type = "wrapped"` if you only need the encrypted data key.

## Example Usage

```terraform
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
```

## Argument Reference

- `name` **required** *string* &rarr; Name of the KMS key used to encrypt the generated data key.

- `type` **required** *string* &rarr; Type of the data key to generate: `plaintext` returns both the plaintext and the encrypted data key, `wrapped` returns only the encrypted data key.

## Attributes Reference

In addition to all arguments above, the following attributes are exported:

- `ciphertext` *string* &rarr; Generated data key encrypted with the named KMS key.

- `id` *string* &rarr; Hexadecimal SHA-256 hash of the returned ciphertext and plaintext.

- `plaintext` sensitive *string* &rarr; Generated data key in plaintext, encoded in Base64. Empty when `type` is `wrapped`.
