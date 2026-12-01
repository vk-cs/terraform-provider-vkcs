package db_test

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/acctest"
)

func TestAccDatabaseDataSourceBackup_basic(t *testing.T) {
	datasourceName := "data.vkcs_db_backup.basic"
	backupID := os.Getenv("OS_DB_BACKUP_ID")
	if backupID == "" {
		t.Skip("OS_DB_BACKUP_ID must be set to run this acceptance test")
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.AccTestPreCheck(t) },
		ProtoV6ProviderFactories: acctest.AccTestProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(testAccDataSourceDatabaseBackupBasic, backupID),
				Check: resource.ComposeTestCheckFunc(
					testAccDataSourceDatabaseBackupID(datasourceName),
				),
			},
		},
	})
}

func testAccDataSourceDatabaseBackupID(n string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[n]
		if !ok {
			return fmt.Errorf("Can't find backup data source: %s", n)
		}

		if rs.Primary.ID == "" {
			return fmt.Errorf("Backup data source ID not set")
		}

		return nil
	}
}

const testAccDataSourceDatabaseBackupBasic = `
data "vkcs_db_backup" "basic" {
	id = %q
}
`
