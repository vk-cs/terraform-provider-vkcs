package kubernetes_test

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccKubernetesClusterApplicationSpecsV2DataSource_basic(t *testing.T) {
	t.Parallel()
	testApplicationSpecSteps(t, resource.TestStep{
		Config: applicationSpecClusterConfig() + `
data "vkcs_kubernetes_cluster_application_specs_v2" "available" {
  cluster_id = vkcs_kubernetes_cluster_v2.base.id
}
data "vkcs_kubernetes_cluster_application_spec_v2" "autoscaler" {
  cluster_id = vkcs_kubernetes_cluster_v2.base.id
  application_spec_identifier = one([
    for spec in data.vkcs_kubernetes_cluster_application_specs_v2.available.application_specs :
    spec.id if spec.name == "cluster-autoscaler"
  ])
}
`,
		Check: resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttrPair("data.vkcs_kubernetes_cluster_application_specs_v2.available", "id", "vkcs_kubernetes_cluster_v2.base", "id"),
			resource.TestCheckResourceAttrPair(applicationSpecDataAddress, "application_spec_identifier", applicationSpecDataAddress, "id"),
			resource.TestCheckResourceAttr(applicationSpecDataAddress, "name", "cluster-autoscaler"),
		),
	})
}
