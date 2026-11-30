package backup

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

var _ validator.Object = objectLockConfigValidator{}

type objectLockConfigValidator struct{}

func (objectLockConfigValidator) Description(context.Context) string {
	return "retention fields must match the configured Object Lock mode"
}

func (v objectLockConfigValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (objectLockConfigValidator) ValidateObject(ctx context.Context, req validator.ObjectRequest, resp *validator.ObjectResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	var config PlanResourceObjectLockModel
	resp.Diagnostics.Append(req.ConfigValue.As(ctx, &config, basetypes.ObjectAsOptions{})...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(validateObjectLockSettings(req.Path, config)...)
}

func validateObjectLockSettings(attributePath path.Path, config PlanResourceObjectLockModel) diag.Diagnostics {
	var diagnostics diag.Diagnostics
	if config.Type.IsNull() || config.Type.IsUnknown() {
		return diagnostics
	}

	daysConfigured := !config.Days.IsNull()
	switch config.Type.ValueString() {
	case "compliance", "governance":
		if !daysConfigured {
			diagnostics.AddAttributeError(
				attributePath.AtName("days"),
				"Invalid Object Lock retention configuration",
				"For compliance or governance mode, set `days` between 1 and 1095.",
			)
		} else if !config.Days.IsUnknown() && (config.Days.ValueInt64() < 1 || config.Days.ValueInt64() > 1095) {
			diagnostics.AddAttributeError(
				attributePath.AtName("days"),
				"Invalid Object Lock retention configuration",
				"`days` must be between 1 and 1095.",
			)
		}
	case "legalhold":
		if daysConfigured {
			diagnostics.AddAttributeError(
				attributePath.AtName("days"),
				"Invalid Object Lock retention configuration",
				"`days` must not be set when Object Lock type is `legalhold`.",
			)
		}
	}

	return diagnostics
}
