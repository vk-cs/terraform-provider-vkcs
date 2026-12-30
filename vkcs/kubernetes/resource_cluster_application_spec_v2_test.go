package kubernetes_test

import (
	"fmt"
	"testing"

	acctesthelper "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/acctest"
)

const applicationSpecAddress = "vkcs_kubernetes_cluster_application_spec_v2.autoscaler"
const applicationSpecDataAddress = "data.vkcs_kubernetes_cluster_application_spec_v2.autoscaler"

func applicationSpecClusterConfig() string {
	return acctest.AccTestRenderConfig(testAccKubernetesClusterV2Base, map[string]string{
		"TestAccKubernetesNetworkingBase": testAccKubernetesNetworkingBase,
		"ClusterName":                     "tfacc-appspec-" + acctesthelper.RandStringFromCharSet(5, acctesthelper.CharSetAlphaNum),
	})
}

func applicationSpecConfig(values, region string) string {
	return fmt.Sprintf(`
resource "vkcs_kubernetes_cluster_application_spec_v2" "autoscaler" {
  cluster_id = vkcs_kubernetes_cluster_v2.base.id
  application_spec_identifier = "cluster-autoscaler"
  user_values = jsonencode(%s)
  %s
}
`, values, region)
}

func testApplicationSpecSteps(t *testing.T, steps ...resource.TestStep) {
	t.Helper()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.AccTestPreCheck(t) },
		ProtoV6ProviderFactories: acctest.AccTestProtoV6ProviderFactories,
		Steps:                    steps,
	})
}

func TestAccKubernetesClusterApplicationSpecV2_basic(t *testing.T) {
	t.Parallel()
	testApplicationSpecSteps(t, resource.TestStep{
		Config: applicationSpecClusterConfig() + applicationSpecConfig(`{Expander="random"}`, ""),
		Check: resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttrSet(applicationSpecAddress, "id"),
			resource.TestCheckResourceAttr(applicationSpecAddress, "user_values", `{"Expander":"random"}`),
		),
	})
}

func TestAccKubernetesClusterApplicationSpecV2_full(t *testing.T) {
	t.Parallel()
	testApplicationSpecSteps(t, resource.TestStep{
		Config: applicationSpecClusterConfig() + applicationSpecConfig(`{Expander="random",ScaleDownDelayAfterAdd="12m"}`, `region = vkcs_kubernetes_cluster_v2.base.region`),
		Check: resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(applicationSpecAddress, "user_values", `{"Expander":"random","ScaleDownDelayAfterAdd":"12m"}`),
			resource.TestCheckResourceAttrPair(applicationSpecAddress, "cluster_id", "vkcs_kubernetes_cluster_v2.base", "id"),
			resource.TestCheckResourceAttrSet(applicationSpecAddress, "resource_version"),
			resource.TestCheckResourceAttrSet(applicationSpecAddress, "status"),
			resource.TestCheckResourceAttrPair(applicationSpecAddress, "region", "vkcs_kubernetes_cluster_v2.base", "region"),
		),
	})
}

func TestAccKubernetesClusterApplicationSpecV2_update(t *testing.T) {
	t.Parallel()
	cluster := applicationSpecClusterConfig()
	const read = `
data "vkcs_kubernetes_cluster_application_spec_v2" "autoscaler" {
  cluster_id = vkcs_kubernetes_cluster_v2.base.id
  application_spec_identifier = vkcs_kubernetes_cluster_application_spec_v2.autoscaler.id
  depends_on = [vkcs_kubernetes_cluster_application_spec_v2.autoscaler]
}
output "applied_expander" {
  value = jsondecode(data.vkcs_kubernetes_cluster_application_spec_v2.autoscaler.user_values).Expander
}
output "retained_delay" {
  value = jsondecode(data.vkcs_kubernetes_cluster_application_spec_v2.autoscaler.user_values).ScaleDownDelayAfterAdd
}
`
	testApplicationSpecSteps(t,
		resource.TestStep{
			Config: cluster + applicationSpecConfig(`{Expander="random",ScaleDownDelayAfterAdd="12m"}`, ""),
			Check:  resource.TestCheckResourceAttr(applicationSpecAddress, "user_values", `{"Expander":"random","ScaleDownDelayAfterAdd":"12m"}`),
		},
		resource.TestStep{
			Config: cluster + applicationSpecConfig(`{Expander="least-waste"}`, "") + read,
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(applicationSpecAddress, "user_values", `{"Expander":"least-waste"}`),
				resource.TestCheckResourceAttrPair(applicationSpecDataAddress, "id", applicationSpecAddress, "id"),
				resource.TestCheckOutput("applied_expander", "least-waste"),
				resource.TestCheckOutput("retained_delay", "12m"),
			),
		})
}
