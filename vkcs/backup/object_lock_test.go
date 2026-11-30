package backup

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/backup/v1/checkpoints"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/backup/v1/plans"
)

func TestExpandObjectLock(t *testing.T) {
	config := &PlanResourceObjectLockModel{
		Type: types.StringValue("governance"),
		Days: types.Int64Value(30),
	}

	got := expandObjectLock(config)
	if got == nil {
		t.Fatal("expandObjectLock() returned nil")
	}
	want := &plans.ObjectLock{
		Type: "governance",
		Days: int64Pointer(30),
	}
	if got.Type != want.Type || got.Days == nil || *got.Days != *want.Days || got.RetainUntil != nil {
		t.Fatalf("expandObjectLock() = %#v, want %#v", got, want)
	}
}

func TestFlattenObjectLock(t *testing.T) {
	days := int64(30)
	got := flattenObjectLock(&plans.ObjectLock{Type: "compliance", Days: &days})
	if got == nil || got.Type.ValueString() != "compliance" || got.Days.ValueInt64() != days {
		t.Fatalf("flattenObjectLock() = %#v, want compliance lock for 30 days", got)
	}
	if got := flattenObjectLock(nil); got != nil {
		t.Fatalf("flattenObjectLock(nil) = %#v, want nil", got)
	}
	if got := flattenObjectLock(&plans.ObjectLock{}); got != nil {
		t.Fatalf("flattenObjectLock(empty object) = %#v, want nil", got)
	}
}

func TestObjectLockFromResponsePreservesStateWhenAPIOmitsLock(t *testing.T) {
	days := int64(30)
	previous := &PlanResourceObjectLockModel{
		Type: types.StringValue("compliance"),
		Days: types.Int64Value(days),
	}

	for _, response := range []*plans.ObjectLock{nil, {}} {
		if got := objectLockFromResponse(previous, response); got != previous {
			t.Fatalf("objectLockFromResponse() = %#v, want previous value %#v", got, previous)
		}
	}
}

func TestObjectLockFromResponseUsesAPIValuesWhenReturned(t *testing.T) {
	previous := &PlanResourceObjectLockModel{
		Type: types.StringValue("compliance"),
		Days: types.Int64Value(30),
	}
	days := int64(60)
	response := &plans.ObjectLock{Type: "compliance", Days: &days}

	got := objectLockFromResponse(previous, response)
	if got == previous || got == nil || got.Days.ValueInt64() != days {
		t.Fatalf("objectLockFromResponse() = %#v, want API-returned days value", got)
	}
}

func TestExpandObjectLockUpdateDistinguishesOmittedAndClearedLock(t *testing.T) {
	previous := &PlanResourceObjectLockModel{
		Type: types.StringValue("compliance"),
		Days: types.Int64Value(30),
	}

	if got := expandObjectLockUpdate(nil, nil); got != nil {
		t.Fatalf("expandObjectLockUpdate(nil, nil) = %#v, want field omitted", got)
	}
	if got := expandObjectLockUpdate(nil, previous); got == nil || *got != nil {
		t.Fatalf("expandObjectLockUpdate(nil, previous) = %#v, want explicit null to clear", got)
	}
	updated := &PlanResourceObjectLockModel{
		Type: types.StringValue("governance"),
		Days: types.Int64Value(60),
	}
	if got := expandObjectLockUpdate(updated, previous); got == nil || *got == nil || (*got).Type != "governance" {
		t.Fatalf("expandObjectLockUpdate(updated, previous) = %#v, want governance lock", got)
	}
}

func TestValidateObjectLockSettings(t *testing.T) {
	tests := []struct {
		name       string
		objectLock PlanResourceObjectLockModel
		wantErrors int
	}{
		{
			name: "compliance with days",
			objectLock: PlanResourceObjectLockModel{
				Type: types.StringValue("compliance"), Days: types.Int64Value(30),
			},
		},
		{
			name: "legalhold without retention",
			objectLock: PlanResourceObjectLockModel{
				Type: types.StringValue("legalhold"), Days: types.Int64Null(),
			},
		},
		{
			name: "compliance requires days",
			objectLock: PlanResourceObjectLockModel{
				Type: types.StringValue("compliance"), Days: types.Int64Null(),
			},
			wantErrors: 1,
		},
		{
			name: "governance rejects zero days",
			objectLock: PlanResourceObjectLockModel{
				Type: types.StringValue("governance"), Days: types.Int64Value(0),
			},
			wantErrors: 1,
		},
		{
			name: "compliance rejects more than 1095 days",
			objectLock: PlanResourceObjectLockModel{
				Type: types.StringValue("compliance"), Days: types.Int64Value(1096),
			},
			wantErrors: 1,
		},
		{
			name: "legalhold rejects retention days",
			objectLock: PlanResourceObjectLockModel{
				Type: types.StringValue("legalhold"), Days: types.Int64Value(30),
			},
			wantErrors: 1,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			diagnostics := validateObjectLockSettings(path.Root("object_lock"), test.objectLock)
			if diagnostics.ErrorsCount() != test.wantErrors {
				t.Fatalf("validateObjectLockSettings() returned %d errors, want %d: %v", diagnostics.ErrorsCount(), test.wantErrors, diagnostics)
			}
		})
	}
}

func TestObjectLockConfigValidator(t *testing.T) {
	ctx := context.Background()
	objectType := map[string]attr.Type{
		"type": types.StringType,
		"days": types.Int64Type,
	}

	for _, test := range []struct {
		name       string
		attributes map[string]attr.Value
		wantError  bool
	}{
		{
			name: "valid compliance retention",
			attributes: map[string]attr.Value{
				"type": types.StringValue("compliance"),
				"days": types.Int64Value(30),
			},
		},
		{
			name: "compliance missing retention",
			attributes: map[string]attr.Value{
				"type": types.StringValue("compliance"),
				"days": types.Int64Null(),
			},
			wantError: true,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			configValue, diags := types.ObjectValue(objectType, test.attributes)
			if diags.HasError() {
				t.Fatalf("build object config: %v", diags)
			}

			response := &validator.ObjectResponse{}
			objectLockConfigValidator{}.ValidateObject(ctx, validator.ObjectRequest{
				Path:        path.Root("object_lock"),
				ConfigValue: configValue,
			}, response)
			if response.Diagnostics.HasError() != test.wantError {
				t.Fatalf("Object Lock validator errors = %v, want error=%t", response.Diagnostics, test.wantError)
			}
		})
	}
}

func TestFlattenCheckpointResourcesKeepsLegalHold(t *testing.T) {
	resources := []checkpoints.CheckpointResource{
		{
			ID:   "server-id",
			Name: "server",
			Backups: []checkpoints.CheckpointBackup{
				{
					CheckpointID: "checkpoint-id",
					ObjectLock:   &plans.ObjectLock{Type: "legalhold"},
				},
			},
		},
	}

	flattened := flattenCheckpointResources(resources)
	if len(flattened) != 1 || len(flattened[0].Backups) != 1 {
		t.Fatalf("unexpected flattened resources: %#v", flattened)
	}
	if got := flattened[0].Backups[0].ObjectLock; got == nil || got.Type.ValueString() != "legalhold" {
		t.Fatalf("unexpected flattened object_lock: %#v", got)
	}
}

func TestFlattenCheckpointObjectLockKeepsRetainUntilReadOnly(t *testing.T) {
	retainUntil := int64(1900000000)
	got := flattenCheckpointObjectLock(&plans.ObjectLock{Type: "compliance", RetainUntil: &retainUntil})
	if got == nil || got.Type.ValueString() != "compliance" || got.RetainUntil.ValueInt64() != retainUntil || !got.Days.IsNull() {
		t.Fatalf("flattenCheckpointObjectLock() = %#v, want compliance lock with retain_until", got)
	}
}

func int64Pointer(value int64) *int64 {
	return &value
}
