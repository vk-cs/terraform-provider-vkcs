variable "cluster_id" {
  description = "ID of an existing Managed Kubernetes cluster with user-managed applications."
  type        = string
}

resource "vkcs_kubernetes_cluster_application_spec_v2" "autoscaler" {
  cluster_id                  = var.cluster_id
  application_spec_identifier = "cluster-autoscaler"

  user_values = jsonencode({
    Expander = "random"
  })
}
