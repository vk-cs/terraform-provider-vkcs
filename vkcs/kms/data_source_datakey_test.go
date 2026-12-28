package kms_test

import (
	"fmt"
	"testing"

	acctest_helper "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/acctest"
)

func TestAccKMSDatakeyDataSource_plaintext(t *testing.T) {
	name := "tfacc-kms-key-" + acctest_helper.RandStringFromCharSet(5, acctest_helper.CharSetAlphaNum)
	config := fmt.Sprintf(testAccKMSDatakeyDataSourcePlaintext, name, "aes256-gcm96", true)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.AccTestPreCheck(t) },
		ProtoV6ProviderFactories: acctest.AccTestProtoV6ProviderFactories,
		CheckDestroy:             testAccKMSCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("data.vkcs_kms_datakey.datakey", "id"),
					resource.TestCheckResourceAttrSet("data.vkcs_kms_datakey.datakey", "ciphertext"),
					resource.TestCheckResourceAttrSet("data.vkcs_kms_datakey.datakey", "plaintext"),
					resource.TestCheckResourceAttrPair("data.vkcs_kms_key_decrypt.decrypted", "plaintext", "data.vkcs_kms_datakey.datakey", "plaintext"),
				),
			},
		},
	})
}

func TestAccKMSDatakeyDataSource_wrapped(t *testing.T) {
	name := "tfacc-kms-key-" + acctest_helper.RandStringFromCharSet(5, acctest_helper.CharSetAlphaNum)
	config := fmt.Sprintf(testAccKMSDatakeyDataSourceWrapped, name, "aes256-gcm96", true)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.AccTestPreCheck(t) },
		ProtoV6ProviderFactories: acctest.AccTestProtoV6ProviderFactories,
		CheckDestroy:             testAccKMSCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("data.vkcs_kms_datakey.datakey", "id"),
					resource.TestCheckResourceAttrSet("data.vkcs_kms_datakey.datakey", "ciphertext"),
					resource.TestCheckResourceAttr("data.vkcs_kms_datakey.datakey", "plaintext", ""),
					resource.TestCheckResourceAttrSet("data.vkcs_kms_key_decrypt.decrypted", "plaintext"),
				),
			},
		},
	})
}

const testAccKMSDatakeyDataSourcePlaintext = testAccKMSKeyResourceConfig + `
data "vkcs_kms_datakey" "datakey" {
  key  = vkcs_kms_key.key.name
  type = "plaintext"
}

data "vkcs_kms_key_decrypt" "decrypted" {
  key        = vkcs_kms_key.key.name
  ciphertext = data.vkcs_kms_datakey.datakey.ciphertext
}
`

const testAccKMSDatakeyDataSourceWrapped = testAccKMSKeyResourceConfig +
	`data "vkcs_kms_datakey" "datakey" {
  key  = vkcs_kms_key.key.name
  type = "wrapped"
}

data "vkcs_kms_key_decrypt" "decrypted" {
  key        = vkcs_kms_key.key.name
  ciphertext = data.vkcs_kms_datakey.datakey.ciphertext
}`
