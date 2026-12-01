package db

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/db/v1/datastores"
)

type BackupDataStoreModel struct {
	Type    types.String `tfsdk:"type"`
	Version types.String `tfsdk:"version"`
}

func (m BackupDataStoreModel) AttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"type":    types.StringType,
		"version": types.StringType,
	}
}

func flattenBackupDatastore(ctx context.Context, d datastores.DatastoreShort, respDiags *diag.Diagnostics) types.List {
	datastores, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: BackupDataStoreModel{}.AttrTypes()}, []BackupDataStoreModel{
		{
			Type:    types.StringValue(d.Type),
			Version: types.StringValue(d.Version),
		},
	})
	respDiags.Append(diags...)
	return datastores
}
