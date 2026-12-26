variable "cluster_id" {
  description = "ID of an existing Managed Kubernetes cluster with user-managed applications."
  type        = string
}

data "vkcs_kubernetes_cluster_application_spec_v2" "autoscaler" {
  cluster_id                  = var.cluster_id
  application_spec_identifier = "cluster-autoscaler"
}

output "autoscaler_settings" {
  value = jsondecode(data.vkcs_kubernetes_cluster_application_spec_v2.autoscaler.user_values)
}
