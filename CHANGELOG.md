---
layout: "vkcs"
page_title: "VKCS provider changelog"
description: |-
  The VKCS provider's changelog.
---

# VKCS Provider's changelog

#### v0.21.0 (unreleased)
- Add data source `vkcs_kms_datakey` for generating data encryption keys (envelope encryption)
- Add `preemptible` to the `vkcs_compute_instance` resource and data source.

#### v0.20.0
- Add `options.static_response_headers` to `vkcs_cdn_resource`; deprecate `options.static_headers` while preserving its legacy API behavior.
- Fix spurious in-place updates for unchanged `vkcs_cdn_resource` values after refresh.
- Add Object Lock retention period and Legal Hold configuration to `vkcs_backup_plan`.
- Add the `vkcs_backup_checkpoints` data source to read a plan's backup checkpoints and their Object Lock details.
- Add VM restore from backup checkpoints to `vkcs_compute_instance` via `checkpoint_id`.
- Add the `vkcs_backup_restore` data source to read per-resource restore statuses.
- Fix checkpoint restore retry/adoption, reject unsupported instance overrides, and read back backup plan Object Lock settings.
- Add `deletion_protection` argument to `vkcs_kubernetes_cluster_v2` resource and attribute to `vkcs_kubernetes_cluster_v2` data source.
- Fix: "Provider produced inconsistent final plan" in vkcs_lb_members when a member address becomes known only during apply, e.g. after replacement of an instance used as a member.
- Add: `vkcs_compute_instance` updates `block_device.volume_size` and `volume_type` of volume-backed disks in place instead of recreating the server.
- Add `vkcs_kubernetes_cluster_application_spec_v2` resource to manage settings of an existing Kubernetes cluster application, and the `vkcs_kubernetes_cluster_application_spec_v2` and `vkcs_kubernetes_cluster_application_specs_v2` data sources to read and list application specifications.

#### v0.19.1
- Add `extra_security_groups` argument to `vkcs_kubernetes_node_group_v2` resource and attribute to `vkcs_kubernetes_node_group_v2` data source.
- Add import for KMS resources
- Fix: reuse of the cached image file of vkcs_images_image when compression_format or archiving_format is changed.
- Fix: partially downloaded image file of vkcs_images_image could be reused from the cache after the provider was interrupted.
- Fix: vkcs_networking_port no longer sends port_security_enabled when it is not set in configuration, which allows creating ports in a shared network of another project.

#### v0.19.0
- Add support for KMS service (secrets and keys)
- Add data source `vkcs_compute_servergroup`.
- Add ability to manage server group membership of `vkcs_compute_instance` via the `server_group_id` argument without recreating the server.
- Deprecate the `group` argument of `vkcs_compute_instance.scheduler_hints` in favor of `server_group_id`.
- Fix: `vkcs_compute_instance` resize with automatic confirmation in VK Cloud, including servers in the `shelved_offloaded` state.
- Fix: protocol of vkcs_networking_secgroup_rule specified as a number causing recreation of the rule on Sprut SDN.
- Fix: allow the creation of an insecure registry without dots in the domain name.

#### v0.18.0
- Add ability to change availability_zone of vkcs_compute_instance without recreating the instance.
- Fix Kubernetes cluster version comparison to handle multi-digit components correctly and restrict upgrades to patch and minor only

#### v0.17.3
- Fix backup_schedule causing update of db resources when it was not present in configuration.
- Fix applying capabilities to db multiaz cluster
- Add opportunity to update lb allowed cidrs of vkcs_kubernetes_cluster_v2 resource

#### v0.17.2
- Update default identity endpoint
- Add guides for Kubernetes: kubernetes_cluster_v2_getting_started and kubernetes_cluster_v2_updating.

#### v0.17.1
- Add ability to create resource vkcs_kubernetes_cluster_v2 with cilium network plugin.
- Fix: Add the ability to create resource vkcs_kubernetes_node_group_v2 with a taint having an empty value.
- Fix: Add the ability to create resource vkcs_kubernetes_node_group_v2 with auto_scale_min_size equal to zero.
- Fix: Add the ability to create resource vkcs_kubernetes_node_group_v2 with fixed_scale_node_count equal to zero.
- Add the ability to update labels in resource vkcs_kubernetes_cluster_v2.
- Marked `k8s_config` and `values` attributes as `Sensitive` in affected Kubernetes resources and data sources.
 
#### v0.17.0
- Add resource vkcs_kubernetes_security_policy_v2
- Add resource vkcs_kubernetes_cluster_addon_v2
- Add datasource vkcs_kubernetes_security_policy_template_v2
- Add datasource vkcs_kubernetes_security_policy_templates_v2
- Add datasource vkcs_kubernetes_addons_v2
- Add datasource vkcs_kubernetes_addon_v2
- Add datasource vkcs_kubernetes_cluster_addon_v2

#### v0.16.0
- Mark configs.users and configs.warehouses as required for vkcs_dataplatform_cluster, with plan-time validation of at least one user and exactly one warehouse
- Restrict floating_ip_pool of vkcs_dataplatform_cluster to "auto" or omitted; reject any other value at plan time
- Fix: Always include configs.users[].settings and configs.warehouses[].extensions in vkcs_dataplatform_cluster create requests, even when empty
- Fix: Always include pod_groups[].volumes in vkcs_dataplatform_cluster create requests, even when empty
- Fix: Send required sdn field with hardcoded value "SPRUT" in vkcs_dataplatform_cluster create requests
- Fix: Automatically propagate configs.users[].username into configs.warehouses[].users to grant database access via Atom's explicit user list
- Add make generate-dataplatform target that regenerates cluster_resource_gen.go via a wrapper around tfplugingen-framework, working around upstream nested-type name collisions

#### v0.15.0
- Add resource vkcs_kubernetes_cluster_v2
- Add resource vkcs_kubernetes_node_group_v2
- Add datasource vkcs_kubernetes_cluster_v2
- Add datasource vkcs_kubernetes_node_group_v2
- Add datasource vkcs_kubernetes_versions_v2
- Add datasource vkcs_kubernetes_volume_types_v2

#### v0.14.1
-  Changed defaultIdentityEndpoint env

#### v0.14.0
- Add vkcs_iam_s3_account resource
- Add vkcs_iam_s3_account data source
- Add endpoint overrides and passthrough token authentication
- Add tls_versions option to vkcs_cdn_resource
- Mark pod_groups.name and product_name arguments of resource vkcs_dataplatform_cluster, that changing them will recreate the cluster
- Fix reading default settings for vkcs_dataplatform_cluster resource

#### v0.13.2
- Add details to the vkcs_compute_instance creation error
- Add crontabs to vkcs_dataplatform_product
- Add disk scaling for vkcs_dataplatform_cluster
- Add ignoring the order in instance_ids and backup_targets for vkcs_backup_plan

#### v0.13.1
- Support adding and removing connections for vkcs_dataplatform_cluster
- Add backup_targets argument for vkcs_backup_plan resource
- Add enable_private_dns argument and attribute to vkcs_networking_subnet resource and data source
- Support external users import for vkcs_dataplatform_cluster
- Fix the ability to specify settings and cronTabs.settings for vkcs_dataplatform_cluster resource
- Correctly mark some vkcs_kubernetes_node_group data source arguments as attributes
- Add the ability to update configs.maintenance for vkcs_dataplatform_cluster resource
- Wait for network ports to become active during vkcs_network_router_interface creation
- Retry 409 error on vkcs_network_network creation

#### v0.13.0 
- Add vkcs_iam_service_user resource
- Add vkcs_iam_service_user data source
- Add vkcs_dataplatform_template data source
- Add configs.users argument for vkcs_dataplatform_cluster
- Support adding and removing users for vkcs_dataplatform_cluster
- Add user_roles attribute to vkcs_dataplatform_product data source
- Support horizontal scaling for vkcs_dataplatform_cluster
- Fix changing region in resources (backup_plan, db_backup, dc_bgp_instance, dc_bgp_neighbor, dc_bgp_static_announce, dc_conntrack_helper, dc_interface, dc_ip_port_forwarding, dc_router, dc_static_route, dc_vrrp, dc_vrrp_address, dc_vrrp_interface)
- Fill properties computed argument for vkcs_images_image datasource
- Add deprecation warning for vkcs_networking_floatingip address argument
- Add getting vkcs_images_image datasource by id
- Decrease vkcs_dataplatform_cluster create and update default timeouts
- Support backup and crontabs in maintenance for dataplatform_cluster

#### v0.12.1
- Add info attribute for vkcs_dataplatfrom_cluster resource
- Add floating_ip_pool argument for vkcs_dataplatform_cluster resource
- Increase vkcs_dataplatform_cluster delete default timeout
- Mark non-updateable arguments of vkcs_dataplatform_cluster resource as requiring replace

#### v0.12.0
- Add vkcs_dataplatform_products data source
- Add vkcs_dataplatform_product data source
- Support vkcs_dataplatform_cluster resource settings update
- Add external_network_id create option for Kubernetes cluster
- Fix validation for postgrespro_enterprise datastore

#### v0.11.2
- Support stack_id parameter for vkcs_dataplatform_cluster creation
- Fix importing VM booted on a disk was not created from an image

#### v0.11.1
- Fix updating wal_disk_autoexpand field of resource vkcs_database_cluster

#### v0.11.0
- Add vkcs_dataplatform_cluster resource

#### v0.10.0
- Add vkcs_networking_anycastip resource
- Add ability to set admin password for vkcs_compute_instance when creating
- Disable forced re-creation when updating cloud_monitoring_enabled for the vkcs_db_instance with MongoDB datastore type
- Fix deleting vkcs_compute_volume_attach when volume is deleted

#### v0.9.3
- Add secure_key option to cdn resource
- Add gzip_compression option to cdn resource
- Add availability_zones and vrrp_port_id fields to vkcs_db_cluster resource
- Add ability go get admin password of compute instance with windows
- Support multi-AZ PostgreSQL clusters
- Fix filtering in the vkcs_cdn_shielding_pop data source
- Mark api_lb_vip field of vkcs_kubernetes_cluster resource as read-only
- Deprecate fixed_ip_v4 field of vkcs_db_instance resource

#### v0.9.2
- Reduce the minimum number of DHCP ports to wait for a subnet to be ready from 2 to 1
- Remove retries for bad request error when attaching a volume to a Compute instance

#### v0.9.1
- Fix panic on VKCS Kubernetes API error in vkcs_kubernetes_security_policy
- Update Let's Encrypt certificate issuance process in vkcs_cdn_resource

#### v0.9.0
- Add vkcs_cloud_monitoring resource
- Add cloud_monitoring argument to vkcs_compute_instance
- Add support for CDN service
- Fix an issue with marking subnet as ready while DHCP service is not configured yet
- Fix panic on empty taint to vkcs_kubernetes_node_group resource
- Fix order-induced changes in the plan for "databases" of the vkcs_db_user resource
- Fix panic on VKCS Kubernetes API error in vkcs_kubernetes_clustertemplates data source
- Fix an error when changing several Kubernetes cluster node groups in parallel
- Fix an error when reading the state of a compute instance with the build status
- Fix unexpected state error when the database cluster was performing backups after creation
- Add the ability to specify the id field instead of \<resource\>_id in data sources.
- Deprecate \<resource\>_id field of data sources.
- Deprecate ingress_floating_ip field of vkcs_kubernetes_cluster resource and data source
- Deprecate keypair field of vkcs_kubernetes_cluster resource and data source

#### v0.8.4
- Add ability to import vkcs_kubernetes_security_policy into the state 
- Fix forced re-creation of the vkcs_kubernetes_cluster due to redundant planned changes for availability_zones argument
- Fix order-induced changes in the plan for "availability_zones" of the vkcs_kubernetes_node_group resource

#### v0.8.3
- Add ability to choose type of kubernetes cluster, standard or regional
- Add cluster_type and availability_zones argument to vkcs_kubernetes_cluster
- Fix unexpected state error when updating volume_type of attached vkcs_blockstorage_volume
- Add a new pending status for the vkcs_blockstorage_volume extending
- Add all_metadata computed field to vkcs_blockstorage_volume resource
- Suppress out-of-scope plan changes in vkcs_blockstorage_volume metadata
- Increased the timeout for create and update operations for vkcs_sharedfilesystem_share

#### v0.8.2
- Add retry on duplicate IpamAllocation error when creating a networking router
- Stabilize vkcs_kubernetes_nodegroup creation

#### v0.8.1
- Add "k8s_config" attribute to vkcs_kubernetes_cluster resource
- Fix order-induced changes in the plan for "allowed_cidrs" of the vkcs_lb_listener resource
- Fix an error when filtering by pool name in the vkcs_networking_floatingip data source in SDN Sprut

#### v0.8.0
- Add vkcs_dc_conntrack_helper resource
- Add vkcs_dc_ip_port_forwarding resource
- Add full_security_groups_control argument to vkcs_networking_port resource.
- Deprecate no_security_groups argument of vkcs_networking_port resource.
- Added waiting for roles to be assigned to instance when creating a db cluster. 

#### v0.7.4
- Add vkcs_networking_sdn data source for getting a list of available SDNs.
- Add traffic_selector_ep_merge argument to vkcs_vpnaas_site_connection resource.
- Add external_fixed_ips computed field to vkcs_networking_router resource and data source.
- Update the Compute API client micro version to 2.42
- Fix searching for a subnet with a filter by "tags" in the vkcs_networking_subnet data source
- Fix unnecessary resource recreation due to shelve/unshelve operations on vkcs_compute_instance

#### v0.7.3
- Add security_group_ids argument to vkcs_compute_instance resource
- Add ability to filter by extra_specs attribute in vkcs_compute_flavor data source.
- Enhancement searching the closest appropriate flavor by min_ram argument in vkcs_compute_flavor data source.

#### v0.7.2
- Allow 'ip_address' parameter for vkcs_dc_interface resource creation

#### v0.7.1
- Remove reading of security groups on VIP port of load balancer
- Fix error on reading vkcs_networking_floatingip_associate resource
- Omit sending SDN header for operations on existing resources

#### v0.7.0
- Add vkcs_kubernetes_security_policy resource
- Add vkcs_kubernetes_security_policy_template and vkcs_kubernetes_security_policy_templates data sources
- Add 'sync_security_policy' parameter for vkcs_kubernetes_cluster resource and data source
- Allow getting deprecated images by vkcs_images_image data source
- Add vkcs_mlplatform_spark_k8s and vkcs_mlplatform_k8s_registry resources

#### v0.6.1
- Allow usage of Postgres Pro Enterprise and Postgres Pro Enterprise 1C datastore for database clusters and instance with replicas
- Make 'private_key' attribute of resource vkcs_compute_keypair sensitive

#### v0.6.0
- Add mlplatform jupyterhub, mlflow, mlflow_deploy resources
- Use chart name as Kubernetes addon's default name

#### v0.5.5
- Add force_deletion option to vkcs_db_database resource

#### v0.5.4
- Fix creating vkcs_db_backup for clusters
- Fix error when trying to read vkcs_db_cluster without instances
- Fix provider crash if there was a problem with authentication

#### v0.5.3
- Add 'sdn' parameter for vpnaas resources
- Add "skip_deletion" option to control the deletion strategy for Databases user resource
- Add retrying for 5xx http errors
- Fix error of inconsistent result on apply when creating a Kubernetes addon
- Fix error with creating large number of resources at once

#### v0.5.2
- Fixed issue when vkcs_networking_router_route could not be read

#### v0.5.1
- Fixed issue of root password not working for vkcs_db_cluster and vkcs_db_cluster_with_shards resources
- Remove default sdn value from firewall and networking resources and data sources
- Support updating Kubernetes cluster labels without recreating it
- Add "all_labels" attribute to Kubernetes cluster
- Support updating Kubernetes node group's flavor
- Wait for volume to finish detaching when deleting resource vkcs_compute_volume_attach

#### v0.5.0
- Add Direct Connect resources and data sources
- Fix Kubernetes addon state refresh panic on error
- Fix error of unexpected Kubernetes cluster status after creating/deleting an addon
- Fix panic on Kubernetes cluster "status" attribute change 

#### v0.4.2
- Add data source for images
- Add "default" attribute to Images data sources
- Add options to unzip and decompress downloaded image in Images image resource
- Fix leaving a damaged file in cache when an error ocurred during downloading an image from source
- Fix schedule.time format of vkcs_backup_plan datasource

#### v0.4.1
- Fix crash on errored vkcs_backup_plan creation
- Fix overriding userDomainName with defaults on devstack environment

#### v0.4.0
- Add Cloud Backup resource and datasources
- Add restart_confirmed vendor option to DB clusters and instance
- Allow set vkcs_images_image properties with os_ prefix
- Fix creating/updating DB clusters with specified configuration_id
- Fix error of unexpected "restart_required" status for DB instance

#### v0.3.0
- Provide support for Kubernetes cluster addons
- Mark resources created with error as "tainted" which allows their deleting via terraform
- Fix duplicate entry error on recreating Kubernetes cluster
- Fix error when creating DB instance with specified configuration_id
- Prevent panic when reading whether root user is enabled for DB instance

#### v0.2.2
- Remove "optional" property from ip attribute of DB instance
- Add validation and default value for block_device.boot_index of Compute instance resource
- Structure the documentation by grouping it by service
- Fix error of concurrent file read/write in Image resource
- Fix error when creating DB instance replica with specified configuration_id
- Fix errors related to unexpected new statuses for DB instance and DB backup resources

#### v0.2.1
- Support shards/instances/volumes resizing in DB cluster with shards
- Format the "ip" attribute of the Public DNS AAAA record to keep plan and after-apply state in sync
- Fix reading state of secgroup rule with specified ethertype
- Fix reading state of DB cluster with shards

#### v0.2.0
- Provide support for Public DNS service
- Add datasources for DB datastores
- Add datasources for DB datastore capabilities and configuration parameters
- Support cloud monitoring for DB instances/clusters
- Add security_group argument to DB instance/cluster resources
- Fix searching of shared network with datasource

#### v0.1.16
- Add config option to run against clouds with old cloud containers API

#### v0.1.15
- Fix error of incorrect setting a value of resource_vkcs_compute_instance.access_ip_v4 to an empty string
- Add "subnet_id" argument to resource_vkcs_db_instance.network, resource_vkcs_db_cluster.network, and resource_vkcs_db_cluster_with_shards.shard.network
- Add a warning that is thrown when arguments "network.fixed_ip_v4" and "replica_of" of resource_vkcs_db_instance are set simultaneously
- Deprecate "port" argument of resource_vkcs_db_instance.network, resource_vkcs_db_cluster.network, and resource_vkcs_db_cluster_with_shards.shard.network
- Fix error of not resolving referenced network resources that were created with sdn = "sprut"
- Deprecate "security_group_ids" argument of resource_vkcs_lb_loadbalancer
- Add "instances" computed attribute to resource_vkcs_db_cluster_with_shards.shard
- Add "loadbalancer_id" computed attribute to resource_vkcs_db_cluster
- Fix error of not expecting "retyping" status when modifying resource_vkcs_blockstorage_volume.volume_type
- Add vkcs_lb_loadbalancer datasource
- Make "export_location_path" attribute of data_source_vkcs_sharedfilesystem_share computed
- Add "export_location_path" computed attribute to resource_vkcs_sharedfilesystem_share
- Fix error of ignoring "restore_point" argument in resource_vkcs_db_instance and resource_vkcs_db_cluster

#### v0.1.14
- Add "instances" computed field to resource_vkcs_kubernetes_cluster
- Add ability to control which cluster instances should remain after shrinking cluster via "shrink_options" field of resource_vkcs_kubernetes_cluster
- Add "ip" computed field to resource_vkcs_db_instance
- Allow creation of resource_vkcs_images_image in clouds without s3 support
- Added description for cluster_node_volume_type labels field in resource_vkcs_kubernetes_cluster

#### v0.1.13
- Updated description for labels field in resource_vkcs_kubernetes_cluster 
- Added conflicts_with property to remote_group_id and remote_ip_prefix fields of resource_vkcs_networking_secgroup_rule
- Added deprecation warning to ethertype field of resource_vkcs_networking_secgroup_rule
- Removed dns_name and dns_domain attributes from resource_vkcs_networking_floatingip
- Removed ip_version parameter from networking resources
- Removed ipv6 related parameters from vkcs_compute_instance resource and data_source, from networking resources and data_sources
- Removed sort_key and sort_direction arguments from data_source_vkcs_images_image
- Removed parent_region_id argument from data_source_vkcs_regions
- Removed cacert_file, cert, insecure, key fields from provider config

#### v0.1.12
- Removed image_id attribute from resource_vkcs_images_image and hidden attribute from vkcs_images_image resource and data_source
- Removed tags attribute from vkcs_networking_floatingip resource and data_source
- Fix getting OS_USERNAME, OS_REGION_NAME and OS_USER_DOMAIN_NAME from environment

#### v0.1.11
- Fixed error of creating resource_vkcs_blockstorage_volume with high-iops volume type

#### v0.1.10
- Minor updates for resource_vkcs_kubernetes_cluster, resource_vkcs_kubernetes_node_group,
- data_source_vkcs_kubernetes_cluster and examples

#### v0.1.9
- Fix re-creation of db user after re-creation of db instance 

#### v0.1.8
- Minor updates for resource_vkcs_kubernetes_cluster, resource_vkcs_kubernetes_node_group, 
- data_source_vkcs_kubernetes_cluster and examples

#### v0.1.7
- Add vkcs_db_config_group resource and datasource

#### v0.1.6
- Fixed error handling of creating root user for resource_vkcs_db_instance
- Minor updates to resource_vkcs_db_user and resource_vkcs_db_database documentation

#### v0.1.5
- Add dns_domain field to vkcs_kubernetes_cluster

#### v0.1.4
- Add vkcs_db_backup resource and datasource
- Add restore_point field to vkcs_db_instance, vkcs_db_cluster and vkcs_db_cluster_with_shards resources
- Add backup_schedule field to vkcs_db_instance resource and data_source and to vkcs_db_cluster resource

#### v0.1.3
- Add max_node_unavailable option for node group

#### v0.1.2
- Fix creation of db databases and users

#### v0.1.1
- Fix typo in data-sources docs location
- Fix database instances import: databases & users

#### v0.1.0
- Initial release
