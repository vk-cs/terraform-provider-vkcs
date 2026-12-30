variable "cluster_id" {
  description = "ID of an existing Managed Kubernetes cluster with user-managed applications."
  type        = string
}

data "vkcs_kubernetes_cluster_application_specs_v2" "available" {
  cluster_id = var.cluster_id
}

data "vkcs_kubernetes_cluster_application_spec_v2" "application" {
  for_each = {
    for spec in data.vkcs_kubernetes_cluster_application_specs_v2.available.application_specs :
    spec.name => spec.id
  }

  cluster_id                  = var.cluster_id
  application_spec_identifier = each.value
}

output "applications" {
  value = {
    for name, spec in data.vkcs_kubernetes_cluster_application_spec_v2.application :
    name => merge(spec, { user_values = jsondecode(spec.user_values) })
  }
}
