package kubernetes

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/clients"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/kubernetes/containerinfra/v2/applicationspecs"
	model "github.com/vk-cs/terraform-provider-vkcs/vkcs/kubernetes/datasource_kubernetes_cluster_application_specs_v2"
)

type applicationSpecsDataSource struct{ applicationSpecClient }

func NewClusterApplicationSpecsV2DataSource() datasource.DataSource {
	return &applicationSpecsDataSource{}
}

func (d *applicationSpecsDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_kubernetes_cluster_application_specs_v2"
}

func (d *applicationSpecsDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = model.KubernetesClusterApplicationSpecsV2DataSourceSchema(ctx)
}

func (d *applicationSpecsDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData != nil {
		d.config = req.ProviderData.(clients.Config)
	}
}

func (d *applicationSpecsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m model.KubernetesClusterApplicationSpecsV2Model
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	c := d.client(&m.Region, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	items, err := applicationspecs.List(c, m.ClusterId.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error listing application specifications", err.Error())
		return
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	fields := model.ApplicationSpecsValue{}.AttributeTypes(ctx)
	elements := make([]attr.Value, 0, len(items))
	for _, s := range items {
		item, diags := model.NewApplicationSpecsValue(fields, map[string]attr.Value{
			"id": types.StringValue(s.ID), "name": types.StringValue(s.Name), "status": types.StringValue(s.Status),
			"resource_version": types.Int64Value(s.ResourceVersion), "status_message": types.StringValue(s.StatusMessage),
			"status_message_code": types.Int64Value(s.StatusMessageCode), "update_timestamp": types.StringValue(s.UpdateTimestamp),
		})
		resp.Diagnostics.Append(diags...)
		elements = append(elements, item)
	}
	list, diags := types.ListValue(model.ApplicationSpecsType{ObjectType: types.ObjectType{AttrTypes: fields}}, elements)
	resp.Diagnostics.Append(diags...)
	m.ApplicationSpecs = list
	m.Id = m.ClusterId
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
	}
}
