package db_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/db"
)

func TestBackupResourceHasDeprecationMessage(t *testing.T) {
	var resp resource.SchemaResponse

	db.NewBackupResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)

	if got, want := resp.Schema.DeprecationMessage, "Use vkcs_backup_plan to create DBaaS backups through Cloud Backup. This resource will be removed in a future major version."; got != want {
		t.Fatalf("unexpected resource deprecation message: got %q, want %q", got, want)
	}
}
