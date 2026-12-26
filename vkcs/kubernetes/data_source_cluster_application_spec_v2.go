package kubernetes

import (
	"context"
	"encoding/json"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/clients"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/kubernetes/containerinfra/v2/applicationspecs"
	model "github.com/vk-cs/terraform-provider-vkcs/vkcs/kubernetes/datasource_kubernetes_cluster_application_spec_v2"
)

type applicationSpecDataSource struct{ applicationSpecClient }

func NewClusterApplicationSpecV2DataSource() datasource.DataSource {
	return &applicationSpecDataSource{}
}

func (d *applicationSpecDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_kubernetes_cluster_application_spec_v2"
}

func (d *applicationSpecDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = model.KubernetesClusterApplicationSpecV2DataSourceSchema(ctx)
}

func (d *applicationSpecDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData != nil {
		d.config = req.ProviderData.(clients.Config)
	}
}

func (d *applicationSpecDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m model.KubernetesClusterApplicationSpecV2Model
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	c := d.client(&m.Region, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	s, err := applicationspecs.Get(c, m.ClusterId.ValueString(), m.ApplicationSpecIdentifier.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading application specification", err.Error())
		return
	}
	if s.UserValues == nil {
		s.UserValues = map[string]json.RawMessage{}
	}
	values, err := json.Marshal(s.UserValues)
	if err != nil {
		resp.Diagnostics.AddError("Error reading application settings", err.Error())
		return
	}
	m.UserValues = types.StringValue(string(values))
	m.Id = types.StringValue(s.ID)
	m.Name = types.StringValue(s.Name)
	m.Status = types.StringValue(s.Status)
	m.StatusMessage = types.StringValue(s.StatusMessage)
	m.StatusMessageCode = types.Int64Value(s.StatusMessageCode)
	m.ResourceVersion = types.Int64Value(s.ResourceVersion)
	m.AppTemplateId = types.StringValue(s.TemplateID)
	m.Type = types.StringValue(s.Type)
	m.CreationTimestamp = types.StringValue(s.CreationTimestamp)
	m.UpdateTimestamp = types.StringValue(s.UpdateTimestamp)
	labels, diags := types.MapValueFrom(ctx, types.StringType, s.Labels)
	resp.Diagnostics.Append(diags...)
	m.Labels = labels
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
	}
}
