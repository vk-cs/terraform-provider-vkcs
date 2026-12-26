package kubernetes_test

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccKubernetesClusterApplicationSpecV2DataSource_basic(t *testing.T) {
	t.Parallel()
	testApplicationSpecSteps(t, resource.TestStep{
		Config: applicationSpecClusterConfig() + `
data "vkcs_kubernetes_cluster_application_spec_v2" "autoscaler" {
  cluster_id = vkcs_kubernetes_cluster_v2.base.id
  application_spec_identifier = "cluster-autoscaler"
}
`,
		Check: resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(applicationSpecDataAddress, "name", "cluster-autoscaler"),
			resource.TestCheckResourceAttrPair(applicationSpecDataAddress, "cluster_id", "vkcs_kubernetes_cluster_v2.base", "id"),
			resource.TestCheckResourceAttr(applicationSpecDataAddress, "type", "USER_CLUSTER_APP"),
			resource.TestCheckResourceAttrSet(applicationSpecDataAddress, "id"),
			resource.TestCheckResourceAttrSet(applicationSpecDataAddress, "status"),
			resource.TestCheckResourceAttrSet(applicationSpecDataAddress, "creation_timestamp"),
			resource.TestCheckResourceAttrSet(applicationSpecDataAddress, "user_values"),
			resource.TestCheckResourceAttrSet(applicationSpecDataAddress, "app_template_id"),
		),
	})
}
