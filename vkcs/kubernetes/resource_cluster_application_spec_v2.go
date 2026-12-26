package kubernetes

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/clients"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/kubernetes/containerinfra/v2/applicationspecs"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/util/errutil"
	model "github.com/vk-cs/terraform-provider-vkcs/vkcs/kubernetes/resource_kubernetes_cluster_application_spec_v2"
)

type applicationSpecResource struct{ applicationSpecClient }

func NewClusterApplicationSpecV2Resource() resource.Resource { return &applicationSpecResource{} }

func (r *applicationSpecResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_kubernetes_cluster_application_spec_v2"
}

func (r *applicationSpecResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = model.KubernetesClusterApplicationSpecV2ResourceSchema(ctx)
}

func (r *applicationSpecResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData != nil {
		r.config = req.ProviderData.(clients.Config)
	}
}

func parseApplicationValues(value types.String) (map[string]json.RawMessage, error) {
	var values map[string]json.RawMessage
	if err := json.Unmarshal([]byte(value.ValueString()), &values); err != nil || len(values) == 0 {
		return nil, fmt.Errorf("user_values must contain a nonempty JSON object")
	}
	return values, nil
}

func (r *applicationSpecResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var values types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("user_values"), &values)...)
	if resp.Diagnostics.HasError() || values.IsUnknown() || values.IsNull() {
		return
	}
	if _, err := parseApplicationValues(values); err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("user_values"), "Invalid application settings", err.Error())
	}
}

func (r *applicationSpecResource) apply(m *model.KubernetesClusterApplicationSpecV2Model, identifier string, diags *diag.Diagnostics) {
	values, err := parseApplicationValues(m.UserValues)
	if err != nil {
		diags.AddError("Invalid application settings", err.Error())
		return
	}
	c := r.client(&m.Region, diags)
	if diags.HasError() {
		return
	}
	s, err := applicationspecs.Update(c, m.ClusterId.ValueString(), identifier, values)
	if err != nil {
		diags.AddError("Error updating application specification", fmt.Sprintf("Cluster %s, specification %s: %s", m.ClusterId.ValueString(), identifier, err))
		return
	}
	m.UpdateFromSpec(s, diags)
}

func (r *applicationSpecResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m model.KubernetesClusterApplicationSpecV2Model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(&m, m.ApplicationSpecIdentifier.ValueString(), &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
	}
}

func (r *applicationSpecResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m model.KubernetesClusterApplicationSpecV2Model
	var id types.String
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(&m, id.ValueString(), &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
	}
}

func (r *applicationSpecResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m model.KubernetesClusterApplicationSpecV2Model
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	c := r.client(&m.Region, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	s, err := applicationspecs.Get(c, m.ClusterId.ValueString(), m.Id.ValueString())
	if errutil.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading application specification", err.Error())
		return
	}
	m.UpdateFromSpec(s, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
	}
}

func (r *applicationSpecResource) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
	// The framework removes the resource from state when Delete succeeds.
}

func (r *applicationSpecResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	cluster, identifier, ok := strings.Cut(req.ID, "/")
	if !ok || cluster == "" || identifier == "" || strings.Contains(identifier, "/") {
		resp.Diagnostics.AddError("Invalid import identifier", "Use <cluster_id>/<application_spec_identifier> with the specification name or KSUID.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("cluster_id"), cluster)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), identifier)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("application_spec_identifier"), identifier)...)
}
