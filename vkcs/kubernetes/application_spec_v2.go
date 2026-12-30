package kubernetes

import (
	"github.com/gophercloud/gophercloud"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/clients"
)

type applicationSpecClient struct{ config clients.Config }

func (s *applicationSpecClient) client(region *types.String, diags *diag.Diagnostics) *gophercloud.ServiceClient {
	if region.ValueString() == "" {
		*region = types.StringValue(s.config.GetRegion())
	}
	client, err := s.config.ManagedK8SClient(region.ValueString())
	if err != nil {
		diags.AddError("Error creating Managed Kubernetes client", err.Error())
	}
	return client
}
