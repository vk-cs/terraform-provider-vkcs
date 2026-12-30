package resource_kubernetes_cluster_application_spec_v2

import (
	"encoding/json"
	"reflect"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/kubernetes/containerinfra/v2/applicationspecs"
)

// Preserve configured JSON formatting when the API returned equivalent values.
// On refresh, report only top-level keys owned by this resource.
func (m *KubernetesClusterApplicationSpecV2Model) UpdateFromSpec(s *applicationspecs.Spec, diags *diag.Diagnostics) {
	m.Id = types.StringValue(s.ID)
	m.ResourceVersion = types.Int64Value(s.ResourceVersion)
	m.Status = types.StringValue(s.Status)
	values := s.UserValues
	if values == nil {
		values = map[string]json.RawMessage{}
	}
	if !m.UserValues.IsNull() && !m.UserValues.IsUnknown() {
		var owned map[string]json.RawMessage
		if err := json.Unmarshal([]byte(m.UserValues.ValueString()), &owned); err != nil {
			diags.AddError("Invalid application settings in state", err.Error())
			return
		}
		values = make(map[string]json.RawMessage, len(owned))
		for k := range owned {
			if v, ok := s.UserValues[k]; ok {
				values[k] = v
			}
		}
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		diags.AddError("Error reading application settings", err.Error())
		return
	}
	var before, after any
	if json.Unmarshal([]byte(m.UserValues.ValueString()), &before) == nil && json.Unmarshal(encoded, &after) == nil && reflect.DeepEqual(before, after) {
		return
	}
	m.UserValues = types.StringValue(string(encoded))
}
