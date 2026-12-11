package compute

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/hashicorp/go-cty/cty"
	imonitoring "github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/monitoring/templater"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/monitoring"

	"github.com/gophercloud/gophercloud"
	"github.com/gophercloud/gophercloud/openstack/blockstorage/extensions/volumeactions"
	"github.com/gophercloud/gophercloud/openstack/compute/v2/extensions/availabilityzones"
	"github.com/gophercloud/gophercloud/openstack/compute/v2/extensions/bootfromvolume"
	"github.com/gophercloud/gophercloud/openstack/compute/v2/extensions/extendedstatus"
	"github.com/gophercloud/gophercloud/openstack/compute/v2/extensions/keypairs"
	"github.com/gophercloud/gophercloud/openstack/compute/v2/extensions/schedulerhints"
	"github.com/gophercloud/gophercloud/openstack/compute/v2/extensions/servergroups"
	"github.com/gophercloud/gophercloud/openstack/compute/v2/extensions/shelveunshelve"
	"github.com/gophercloud/gophercloud/openstack/compute/v2/extensions/tags"
	"github.com/gophercloud/gophercloud/openstack/compute/v2/servers"
	flavorsutils "github.com/gophercloud/utils/openstack/compute/v2/flavors"
	imagesutils "github.com/gophercloud/utils/openstack/imageservice/v2/images"
	"github.com/gophercloud/utils/terraform/hashcode"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/clients"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/backup/v1/checkpoints"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/backup/v1/restores"
	ivolumeactions "github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/blockstorage/v3/volumeactions"
	ivolumes "github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/blockstorage/v3/volumes"
	ibootfromvolume "github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/compute/v2/bootfromvolume"
	iflavors "github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/compute/v2/flavors"
	iimages "github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/compute/v2/images"
	isecgroups "github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/compute/v2/secgroups"
	iserveraz "github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/compute/v2/serveraz"
	iservergroups "github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/compute/v2/servergroups"
	iservers "github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/compute/v2/servers"
	ishelveunshelve "github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/compute/v2/shelveunshelve"
	istartstop "github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/compute/v2/startstop"
	itags "github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/compute/v2/tags"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/util/errutil"

	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/util"
)

func ResourceComputeInstance() *schema.Resource {
	return &schema.Resource{
		CustomizeDiff: resourceComputeInstanceCustomizeDiff,
		ValidateRawResourceConfigFuncs: []schema.ValidateRawResourceConfigFunc{
			validateCheckpointRestoreRawConfig,
		},

		CreateContext: resourceComputeInstanceCreate,
		ReadContext:   resourceComputeInstanceRead,
		UpdateContext: resourceComputeInstanceUpdate,
		DeleteContext: resourceComputeInstanceDelete,

		Importer: &schema.ResourceImporter{
			StateContext: resourceComputeInstanceImportState,
		},
		Timeouts: &schema.ResourceTimeout{
			Create: schema.DefaultTimeout(30 * time.Minute),
			Update: schema.DefaultTimeout(30 * time.Minute),
			Delete: schema.DefaultTimeout(30 * time.Minute),
		},

		Schema: map[string]*schema.Schema{
			"region": {
				Type:        schema.TypeString,
				Optional:    true,
				Computed:    true,
				ForceNew:    true,
				Description: "The region in which to create the server instance. If omitted, the `region` argument of the provider is used. Changing this creates a new server.",
			},
			"checkpoint_id": {
				Type:     schema.TypeString,
				Optional: true,
				ForceNew: true,
				ConflictsWith: []string{
					"image_id",
					"image_name",
					"user_data",
					"cloud_monitoring",
					"network_mode",
					"config_drive",
					"block_device",
					"security_groups",
					"security_group_ids",
					"flavor_id",
					"flavor_name",
					"preemptible",
					"metadata",
					"scheduler_hints",
					"personality",
				},
				Description: "ID of the backup checkpoint to restore. When set, this resource creates a new VM from the checkpoint instead of creating it from an image. Set exactly one `network` block and `key_pair` for the restored VM. The flavor and security groups are restored from the checkpoint; `availability_zone` can override the checkpoint value. The restored VM is managed and deleted by this resource. Changing this ID, `source_resource_id`, or `name` starts a new restore operation.",
			},
			"source_resource_id": {
				Type:         schema.TypeString,
				Optional:     true,
				Computed:     true,
				ForceNew:     true,
				RequiredWith: []string{"checkpoint_id"},
				Description:  "ID of the Nova server resource inside the checkpoint. Required only when the checkpoint contains multiple VMs; otherwise the single VM is selected automatically.",
			},
			"restore_id": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "ID of the backup restore operation created for checkpoint_id. Use it with the vkcs_backup_restore data source to read per-resource restore status.",
			},

			"name": {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    false,
				Description: "A unique name for the resource.",
			},
			"image_id": {
				Type:        schema.TypeString,
				Optional:    true,
				ForceNew:    true,
				Computed:    true,
				Description: "The image ID of the desired image for the server. Required if `image_name` is empty and not booting from a volume. Do not specify if booting from a volume. Changing this creates a new server.",
			},
			"image_name": {
				Type:        schema.TypeString,
				Optional:    true,
				ForceNew:    true,
				Computed:    true,
				Description: "The name of the desired image for the server. Required if `image_id` is empty and not booting from a volume. Do not specify if booting from a volume. Changing this creates a new server.",
			},
			"flavor_id": {
				Type:        schema.TypeString,
				Optional:    true,
				ForceNew:    false,
				Computed:    true,
				Description: "The flavor ID of the desired flavor for the server. Required if `flavor_name` is empty. Changing this resizes the existing server. The resize is considered complete when the server reports the target flavor and is in the ACTIVE, SHUTOFF or SHELVED_OFFLOADED state.",
			},
			"flavor_name": {
				Type:        schema.TypeString,
				Optional:    true,
				ForceNew:    false,
				Computed:    true,
				Description: "The name of the desired flavor for the server. Required if `flavor_id` is empty. Changing this resizes the existing server. The resize is considered complete when the server reports the target flavor and is in the ACTIVE, SHUTOFF or SHELVED_OFFLOADED state.",
			},
			"preemptible": {
				Type:        schema.TypeBool,
				Optional:    true,
				Computed:    true,
				ForceNew:    true,
				Description: "Whether the platform may stop and offload this server. An explicit value overrides the flavor's `mcs:preemptible` setting. Omit to inherit it. Preemptible servers require a volume-backed root disk and a flavor without a CPU quota. Changing this value creates a new server. Conflicts with `checkpoint_id`.",
			},
			"user_data": {
				Type:     schema.TypeString,
				Optional: true,
				ForceNew: true,
				// just stash the hash for state & diff comparisons
				StateFunc: func(v any) string {
					switch v := v.(type) {
					case string:
						hash := sha1.Sum([]byte(v))
						return hex.EncodeToString(hash[:])
					default:
						return ""
					}
				},
				Description: "The user data to provide when launching the instance. When cloud_monitoring enabled only #!/bin/bash, #cloud-config, #ps1 user_data formats are supported. Changing this creates a new server.",
			},
			"cloud_monitoring": {
				Type:     schema.TypeSet,
				Optional: true,
				ForceNew: true,
				MinItems: 1,
				MaxItems: 1,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"script": {
							Type:        schema.TypeString,
							Required:    true,
							Sensitive:   true,
							Description: "The script of the cloud monitoring.",
						},
						"service_user_id": {
							Type:        schema.TypeString,
							Required:    true,
							Description: "The id of the service monitoring user.",
						},
					},
				},
				Description: "The settings of the cloud monitoring, it is recommended to set this field with the values of `vkcs_cloud_monitoring` resource fields. Changing this creates a new server.",
			},
			"security_groups": {
				Type:          schema.TypeSet,
				Optional:      true,
				ForceNew:      false,
				Computed:      true,
				Elem:          &schema.Schema{Type: schema.TypeString},
				Set:           schema.HashString,
				Deprecated:    "Configure `security_group_ids` instead.",
				ConflictsWith: []string{"security_group_ids"},
				Description:   "An array of one or more security group names to associate with the server. Changing this results in adding/removing security groups from the existing server. _note_ When attaching the instance to networks using Ports, place the security groups on the Port and not the instance.",
			},
			"security_group_ids": {
				Type:          schema.TypeSet,
				Optional:      true,
				ForceNew:      false,
				Computed:      true,
				Elem:          &schema.Schema{Type: schema.TypeString},
				Set:           schema.HashString,
				ConflictsWith: []string{"security_groups"},
				Description:   "An array of one or more security group ids to associate with the server. Changing this results in adding/removing security groups from the existing server. _note_ When attaching the instance to networks using Ports, place the security groups on the Port and not the instance.",
			},
			"availability_zone": {
				Type:             schema.TypeString,
				Optional:         true,
				Computed:         true,
				DiffSuppressFunc: suppressAvailabilityZoneDetailDiffs,
				Description:      "The availability zone in which to create the server. Changing this moves the existing server to the specified availability zone without recreating it. An `active` server is live-migrated, a `shutoff` or `shelved_offloaded` server is cold-migrated. Note that the server's volumes are not moved and should be migrated separately.",
			},
			"network_mode": {
				Type:          schema.TypeString,
				Optional:      true,
				ForceNew:      true,
				Computed:      false,
				ConflictsWith: []string{"network"},
				ValidateFunc: validation.StringInSlice([]string{
					"auto", "none",
				}, true),
				Description: "Special string for `network` option to create the server. `network_mode` can be `\"auto\"` or `\"none\"`. Please see the following [reference](https://docs.openstack.org/api-ref/compute/?expanded=create-server-detail#id11) for more information. Conflicts with `network`.",
			},
			"network": {
				Type:     schema.TypeList,
				Optional: true,
				ForceNew: true,
				Computed: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"uuid": {
							Type:        schema.TypeString,
							Optional:    true,
							ForceNew:    true,
							Computed:    true,
							Description: "The network UUID to attach to the server. Optional if `port` or `name` is provided. Changing this creates a new server.",
						},
						"name": {
							Type:        schema.TypeString,
							Optional:    true,
							ForceNew:    true,
							Description: "The human-readable name of the network. Optional if `uuid` or `port` is provided. Changing this creates a new server.",
							Computed:    true,
						},
						"port": {
							Type:        schema.TypeString,
							Optional:    true,
							ForceNew:    true,
							Computed:    true,
							Description: "The port UUID of a network to attach to the server. Optional if `uuid` or `name` is provided. Changing this creates a new server. _note_ If port is used, only its security groups will be applied instead of security_groups instance argument.",
						},
						"fixed_ip_v4": {
							Type:        schema.TypeString,
							Optional:    true,
							ForceNew:    true,
							Computed:    true,
							Description: "Specifies a fixed IPv4 address to be used on this network. Changing this creates a new server.",
						},
						"mac": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The MAC address of the NIC on that network.",
						},
						"access_network": {
							Type:        schema.TypeBool,
							Optional:    true,
							Default:     false,
							Description: "Specifies if this network should be used for provisioning access. Accepts true or false. Defaults to false.",
						},
					},
				},
				Description: "An array of one or more networks to attach to the instance. The network object structure is documented below. Changing this creates a new server.",
			},
			"metadata": {
				Type:        schema.TypeMap,
				Optional:    true,
				ForceNew:    false,
				Description: "Metadata key/value pairs to make available from within the instance. Changing this updates the existing server metadata.",
			},
			"config_drive": {
				Type:        schema.TypeBool,
				Optional:    true,
				ForceNew:    true,
				Description: "Whether to use the config_drive feature to configure the instance. Changing this creates a new server.",
			},
			"admin_pass": {
				Type:        schema.TypeString,
				Optional:    true,
				Sensitive:   true,
				ForceNew:    false,
				Description: "The administrative password to assign to the server. For some images, the password must meet certain requirements, which can be found here: https://cloud.vk.com/docs/en/computing/iaas/service-management/vm/vm-manage. _note_ If the password does not meet these requirements, the resource creation may hang until the timeout due to repeated attempts to set the password. The same happens if the QEMU guest agent is not running in the instance or the image does not have the `hw_qemu_guest_agent` property enabled.",
			},
			"password_data": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "Base-64 encoded encrypted password data for the instance. Use this attribute only for instances running Microsoft Windows. This attribute is only exported if `get_password_data` is true. If you change the password after creating the instance, these changes will not be visible in this field.",
			},
			"access_ip_v4": {
				Type:        schema.TypeString,
				Computed:    true,
				Optional:    true,
				ForceNew:    false,
				Description: "The first detected Fixed IPv4 address.",
			},
			"key_pair": {
				Type:        schema.TypeString,
				Optional:    true,
				ForceNew:    true,
				Description: "The name of a key pair to put on the server. The key pair must already be created and associated with the tenant's account. Changing this creates a new server.",
			},
			"block_device": {
				Type:     schema.TypeList,
				Optional: true,
				Computed: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"source_type": {
							Type:        schema.TypeString,
							Required:    true,
							ForceNew:    true,
							Description: "The source type of the device. Must be one of \"blank\", \"image\", \"volume\", or \"snapshot\". Changing this creates a new server.",
						},
						"uuid": {
							Type:        schema.TypeString,
							Optional:    true,
							ForceNew:    true,
							Description: "The UUID of the image, volume, or snapshot. Optional if `source_type` is set to `\"blank\"`. Changing this creates a new server.",
						},
						"volume_size": {
							Type:        schema.TypeInt,
							Optional:    true,
							Description: "The size of the volume to create (in gigabytes). Required in the following combinations: source=image and destination=volume, source=blank and destination=local, and source=blank and destination=volume. Increasing this value extends the existing volume without recreating the server, which is only possible for destination_type=volume. Decreasing the value is not supported. Note that the partition and the filesystem inside the guest OS are not grown, so they must be extended separately. Changing source_type, uuid or boot_index creates a new server. For source_type=volume the size is managed by the vkcs_blockstorage_volume resource, so changing this value is ignored.",
						},
						"destination_type": {
							Type:        schema.TypeString,
							Optional:    true,
							ForceNew:    true,
							Description: "The type that gets created. Possible values are \"volume\" and \"local\". Changing this creates a new server.",
						},
						"boot_index": {
							Type:        schema.TypeInt,
							Optional:    true,
							Computed:    true,
							ForceNew:    true,
							Description: "The boot index of the volume. It defaults to 0 if only one `block_device` is specified, and to -1 if more than one is configured. Changing this creates a new server. _note_ You must set the boot index to 0 for one of the block devices if more than one is defined.",
						},
						"delete_on_termination": {
							Type:        schema.TypeBool,
							Optional:    true,
							Default:     false,
							ForceNew:    true,
							Description: "Delete the volume / block device upon termination of the instance. Defaults to false. Changing this creates a new server. __note__ It is important to enable `delete_on_termination` for volumes created with instance. If `delete_on_termination` is disabled for such volumes, then after instance deletion such volumes will stay orphaned and uncontrolled by terraform. __note__ It is important to disable `delete_on_termination` if volume is created as separate terraform resource and is attached to instance. Enabling `delete_on_termination` for such volumes will result in mismanagement between two terraform resources in case of instance deletion",
						},
						"guest_format": {
							Type:        schema.TypeString,
							Optional:    true,
							ForceNew:    true,
							Description: "Specifies the guest server disk file system format, such as `ext2`, `ext3`, `ext4`, `xfs` or `swap`. Swap block device mappings have the following restrictions: source_type must be blank and destination_type must be local and only one swap disk per server and the size of the swap disk must be less than or equal to the swap size of the flavor. Changing this creates a new server.",
						},
						"volume_type": {
							Type:        schema.TypeString,
							Optional:    true,
							Description: "The volume type that will be used. Changing this value retypes the existing volume without recreating the server, which is only possible for destination_type=volume. For source_type=volume the type is managed by the vkcs_blockstorage_volume resource, so changing this value is ignored.",
						},
						"device_type": {
							Type:        schema.TypeString,
							Optional:    true,
							ForceNew:    true,
							Description: "The low-level device type that will be used. Most common thing is to leave this empty. Changing this creates a new server.",
						},
						"disk_bus": {
							Type:        schema.TypeString,
							Optional:    true,
							ForceNew:    true,
							Description: "The low-level disk bus that will be used. Most common thing is to leave this empty. Changing this creates a new server.",
						},
					},
				},
				Description: "Configuration of block devices. The block_device structure is documented below. Changing this creates a new server. You can specify multiple block devices which will create an instance with multiple disks. This configuration is very flexible, so please see the following [reference](https://docs.openstack.org/nova/latest/user/block-device-mapping.html) for more information.",
			},
			"scheduler_hints": {
				Type:     schema.TypeSet,
				Optional: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"group": {
							Type:        schema.TypeString,
							Optional:    true,
							ForceNew:    true,
							Deprecated:  "Use the `server_group_id` argument instead.",
							Description: "A UUID of a Server Group. The instance will be placed into that group. Deprecated, use `server_group_id` instead.",
						},
					},
				},
				Set:         resourceComputeSchedulerHintsHash,
				Description: "Provide the Nova scheduler with hints on how the instance should be launched. The available hints are described below.",
			},
			"server_group_id": {
				Type:          schema.TypeString,
				Optional:      true,
				ConflictsWith: []string{"scheduler_hints"},
				ValidateFunc:  validation.IsUUID,
				Description:   "The UUID of a Server Group to place the instance into. Unlike `scheduler_hints.group`, this can be changed without recreating the server: the server is added to or removed from the group. Adding a server to a group requires the server to be stopped or shelved; enable `vendor_options.stop_before_server_group_change` to let the provider stop and start an active server automatically. Removing this argument removes the server from the group. Conflicts with `scheduler_hints`.",
			},
			"personality": {
				Type:     schema.TypeSet,
				Optional: true,
				ForceNew: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"file": {
							Type:        schema.TypeString,
							Required:    true,
							Description: "The absolute path of the destination file. Limited to 255 bytes.",
						},
						"content": {
							Type:        schema.TypeString,
							Required:    true,
							Description: "The contents of the file.",
						},
					},
				},
				Set:         resourceComputeInstancePersonalityHash,
				Description: "Customize the personality of an instance by defining one or more files and their contents. The personality structure is described below. _note_ 'config_drive' must be enabled.",
			},
			"stop_before_destroy": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     false,
				Description: "Whether to try stop instance gracefully before destroying it, thus giving chance for guest OS daemons to stop correctly. If instance doesn't stop within timeout, it will be destroyed anyway.",
			},
			"force_delete": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     false,
				Description: "Whether to force the compute instance to be forcefully deleted. This is useful for environments that have reclaim / soft deletion enabled.",
			},
			"all_metadata": {
				Type:        schema.TypeMap,
				Computed:    true,
				Description: "Contains all instance metadata, even metadata not set by Terraform.",
			},
			"power_state": {
				Type:     schema.TypeString,
				Optional: true,
				ForceNew: false,
				Default:  "active",
				ValidateFunc: validation.StringInSlice([]string{
					"active", "shutoff", "shelved_offloaded",
				}, true),
				DiffSuppressFunc: suppressPowerStateDiffs,
				Description:      "Provide the VM state. Only 'active' and 'shutoff' are supported values. _note_ If the initial power_state is the shutoff the VM will be stopped immediately after build and the provisioners like remote-exec or files are not supported.",
			},
			"tags": {
				Type:        schema.TypeSet,
				Optional:    true,
				Elem:        &schema.Schema{Type: schema.TypeString},
				Description: "A set of string tags for the instance. Changing this updates the existing instance tags.",
			},
			"all_tags": {
				Type:        schema.TypeSet,
				Computed:    true,
				Elem:        &schema.Schema{Type: schema.TypeString},
				Description: "The collection of tags assigned on the instance, which have been explicitly and implicitly added.",
			},
			"vendor_options": {
				Type:     schema.TypeSet,
				Optional: true,
				MinItems: 1,
				MaxItems: 1,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"ignore_resize_confirmation": {
							Type:        schema.TypeBool,
							Default:     false,
							Optional:    true,
							Description: "Boolean to control whether to ignore manual confirmation of the instance resizing. In VK Cloud resizes are confirmed automatically, so this option is not required and is kept for backward compatibility.",
						},
						"detach_ports_before_destroy": {
							Type:        schema.TypeBool,
							Default:     false,
							Optional:    true,
							Description: "Whether to try to detach all attached ports to the vm before destroying it to make sure the port state is correct after the vm destruction. This is helpful when the port is not deleted.",
						},
						"get_password_data": {
							Type:        schema.TypeBool,
							Optional:    true,
							Default:     false,
							Description: "If true, wait for initial windows admin password to be generated and retrieve it. Use this attribute only for instances running Microsoft Windows. The password data is exported to the `password_data` attribute. The password will be generated only if you specify the instance `key_pair`. The password will be read only once when the instance is created. Linux images usually do not publish an initial password, so the instance creation fails after a timeout; use `key_pair` or `admin_pass` for them instead.",
						},
						"stop_before_server_group_change": {
							Type:        schema.TypeBool,
							Optional:    true,
							Default:     false,
							Description: "If true, the provider stops an active instance before changing its server group membership via `server_group_id` and starts it back afterwards.",
						},
					},
				},
				Description: "Map of additional vendor-specific options. Supported options are described below.",
			},
		},
		Description: "Manages a compute VM instance resource._note_ All arguments including the instance admin password will be stored in the raw state as plain-text. [Read more about sensitive data in state](https://www.terraform.io/docs/language/state/sensitive-data.html).",
	}
}

func resourceComputeInstanceCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	startTime := time.Now()
	config := meta.(clients.Config)
	computeClient, err := config.ComputeV2Client(util.GetRegion(d, config))
	if err != nil {
		return diag.Errorf("Error creating VKCS compute client: %s", err)
	}

	if checkpointID := d.Get("checkpoint_id").(string); checkpointID != "" {
		return resourceComputeInstanceCreateFromCheckpoint(ctx, d, meta, config, computeClient, checkpointID, startTime)
	}

	imageClient, err := config.ImageV2Client(util.GetRegion(d, config))
	if err != nil {
		return diag.Errorf("Error creating VKCS image client: %s", err)
	}

	var diags diag.Diagnostics
	var createOpts servers.CreateOptsBuilder
	var availabilityZone string
	var networks interface{}

	// Determines the Image ID using the following rules:
	// If a bootable block_device was specified, ignore the image altogether.
	// If an image_id was specified, use it.
	// If an image_name was specified, look up the image ID, report if error.
	imageID, err := getImageIDFromConfig(imageClient, d)
	if err != nil {
		return diag.FromErr(err)
	}

	// Determines the Flavor ID using the following rules:
	// If a flavor_id was specified, use it.
	// If a flavor_name was specified, lookup the flavor ID, report if error.
	flavorID, err := getFlavorID(computeClient, d)
	if err != nil {
		return diag.FromErr(err)
	}

	// determine if block_device configuration is correct
	// this includes valid combinations and required attributes
	diags = append(diags, checkBlockDeviceConfig(d)...)
	if diags.HasError() {
		return diags
	}

	if networkMode := d.Get("network_mode").(string); networkMode == "auto" || networkMode == "none" {
		// Use special string for network option
		networks = networkMode
		log.Printf("[DEBUG] Create with network options %s", networks)
	} else {
		log.Printf("[DEBUG] Create with specified network options")
		// Build a list of networks with the information given upon creation.
		// Error out if an invalid network configuration was used.
		allInstanceNetworks, err := getAllInstanceNetworks(d, meta)
		if err != nil {
			return diag.FromErr(err)
		}

		// Build a []servers.Network to pass into the create options.
		networks = expandInstanceNetworks(allInstanceNetworks)
	}

	configDrive := d.Get("config_drive").(bool)

	// Retrieve tags and set microversion if they're provided.
	instanceTags := ComputeInstanceTags(d)

	if v, ok := d.GetOk("availability_zone"); ok {
		availabilityZone = v.(string)
	}

	monitoringSettings, err := resourceInstanceCloudMonitoring(d)
	if err != nil {
		return diag.Diagnostics{{
			Severity: diag.Error,
			Summary:  fmt.Sprintf("Error creating VKCS server: %s", err),
			AttributePath: cty.Path{
				cty.GetAttrStep{Name: "cloud_monitoring"},
			},
		}}
	}

	metadata := resourceInstanceMetadataV2(d)
	if err = addServiceUserIDToMetadata(metadata, monitoringSettings); err != nil {
		return diag.Diagnostics{{
			Severity: diag.Error,
			Summary:  fmt.Sprintf("Error creating VKCS server: %s", err),
			AttributePath: cty.Path{
				cty.GetAttrStep{Name: "metadata"},
				cty.IndexStep{Key: cty.StringVal("service_user_id")},
			},
		}}
	}

	userData, err := resourceInstanceUserData(d, monitoringSettings)
	if err != nil {
		return diag.FromErr(err)
	}

	createOpts = &servers.CreateOpts{
		Name:             d.Get("name").(string),
		ImageRef:         imageID,
		FlavorRef:        flavorID,
		SecurityGroups:   resourceInstanceSecGroupsV2(d),
		AvailabilityZone: availabilityZone,
		Networks:         networks,
		Metadata:         metadata,
		ConfigDrive:      &configDrive,
		AdminPass:        d.Get("admin_pass").(string),
		UserData:         []byte(userData),
		Personality:      resourceInstancePersonalityV2(d),
		Tags:             instanceTags,
	}

	// Only an omitted value inherits the flavor setting. An explicit false overrides it.
	if v := d.GetRawConfig().GetAttr("preemptible"); !v.IsNull() {
		createOpts = iservers.ServerCreateOpts{
			CreateOptsBuilder: createOpts,
			Preemptible:       v.True(),
		}
	}

	if keyName, ok := d.Get("key_pair").(string); ok && keyName != "" {
		createOpts = &keypairs.CreateOptsExt{
			CreateOptsBuilder: createOpts,
			KeyName:           keyName,
		}
	}

	if vL, ok := d.GetOk("block_device"); ok {
		blockDevices, err := ResourceInstanceBlockDevicesV2(d, vL.([]interface{}))
		if err != nil {
			return diag.FromErr(err)
		}

		createOpts = &bootfromvolume.CreateOptsExt{
			CreateOptsBuilder: createOpts,
			BlockDevice:       blockDevices,
		}
	}

	schedulerHintsRaw := d.Get("scheduler_hints").(*schema.Set).List()
	if len(schedulerHintsRaw) > 0 {
		log.Printf("[DEBUG] schedulerhints: %+v", schedulerHintsRaw)
		schedulerHints := resourceInstanceSchedulerHintsV2(d, schedulerHintsRaw[0].(map[string]interface{}))
		createOpts = &schedulerhints.CreateOptsExt{
			CreateOptsBuilder: createOpts,
			SchedulerHints:    schedulerHints,
		}
	} else if groupID := d.Get("server_group_id").(string); groupID != "" {
		log.Printf("[DEBUG] server group: %s", groupID)
		createOpts = &schedulerhints.CreateOptsExt{
			CreateOptsBuilder: createOpts,
			SchedulerHints:    schedulerhints.SchedulerHints{Group: groupID},
		}
	}

	log.Printf("[DEBUG] Create Options: %#v", createOpts)

	// If a block_device is used, use the bootfromvolume.Create function as it allows an empty ImageRef.
	// Otherwise, use the normal servers.Create function.
	var server *servers.Server
	if _, ok := d.GetOk("block_device"); ok {
		server, err = ibootfromvolume.Create(computeClient, createOpts).Extract()
	} else {
		server, err = iservers.Create(computeClient, createOpts).Extract()
	}

	if err != nil {
		return diag.Errorf("Error creating VKCS server: %s", err)
	}
	return finishComputeInstanceCreate(ctx, d, meta, computeClient, server.ID, d.Timeout(schema.TimeoutCreate), false, startTime, "", diags)
}

func resourceComputeInstanceCreateFromCheckpoint(ctx context.Context, d *schema.ResourceData, meta interface{}, config clients.Config, computeClient *gophercloud.ServiceClient, checkpointID string, startTime time.Time) diag.Diagnostics {
	// Schema validation defers this check if checkpoint_id is unknown during planning.
	if err := validateCheckpointRestoreNetworkConfig(d.GetRawConfig()); err != nil {
		return diag.Errorf("Invalid compute instance checkpoint restore configuration: %s", err)
	}

	backupClient, err := config.BackupV1Client(util.GetRegion(d, config), config.GetProjectID())
	if err != nil {
		return diag.Errorf("Error creating VKCS backup client for checkpoint %q: %s", checkpointID, err)
	}
	providerID, err := findNovaBackupProviderID(backupClient)
	if err != nil {
		return diag.Errorf("Error finding Nova backup provider: %s", err)
	}
	checkpoint, err := checkpoints.Get(backupClient, providerID, checkpointID).Extract()
	if err != nil {
		return diag.Errorf("Error retrieving checkpoint %q: %s", checkpointID, err)
	}
	sourceResourceID, err := selectCheckpointRestoreSourceID(checkpoint.Resources, d.Get("source_resource_id").(string))
	if err != nil {
		return diag.Errorf("Invalid backup checkpoint %q: %s", checkpointID, err)
	}

	networkID, err := computeRestoreNetworkID(d, meta)
	if err != nil {
		return diag.Errorf("Error resolving network for checkpoint restore: %s", err)
	}

	parameters, err := computeRestoreParameters(d, networkID)
	if err != nil {
		return diag.Errorf("Invalid compute instance checkpoint restore configuration: %s", err)
	}

	resourceKey := fmt.Sprintf("%s#%s", novaBackupResourceType, sourceResourceID)
	restoreOptions := restores.RestoreCreateOpts{
		ProviderID:   providerID,
		CheckpointID: checkpointID,
		Parameters:   map[string]restores.RestoreParameters{resourceKey: parameters},
	}
	mutexKey := fmt.Sprintf("compute-backup-restore:%s:%s:%s", checkpointID, sourceResourceID, parameters.RestoreName)
	mutex := config.GetMutex()
	mutex.Lock(mutexKey)
	restoreResponse, err := func() (*restores.Restore, error) {
		defer mutex.Unlock(mutexKey)
		existingRestores, err := restores.ListAll(backupClient)
		if err != nil {
			return nil, fmt.Errorf("check existing restore operations: %w", err)
		}
		return getOrCreateRestore(ctx, backupClient, computeClient, existingRestores, restoreOptions, sourceResourceID)
	}()
	if err != nil {
		return diag.Errorf("Error creating checkpoint restore: %s", err)
	}
	if restoreResponse == nil || restoreResponse.ID == "" {
		return diag.Errorf("Error creating checkpoint restore: backup API returned an empty restore ID")
	}
	// Preserve the asynchronous operation in state if waiting fails before Nova
	// reports the restored VM ID.
	d.SetId(pendingRestoreID(restoreResponse.ID))
	if err := d.Set("restore_id", restoreResponse.ID); err != nil {
		return diag.Errorf("Error storing restore operation ID: %s", err)
	}
	if err := d.Set("source_resource_id", sourceResourceID); err != nil {
		return diag.Errorf("Error storing checkpoint source resource ID: %s", err)
	}

	createTimeout := d.Timeout(schema.TimeoutCreate) - time.Since(startTime)
	serverID, err := getRestoredComputeInstanceID(ctx, backupClient, restoreResponse.ID, sourceResourceID, createTimeout)
	if err != nil {
		return diag.Errorf("Error waiting for checkpoint restore %q: %s", restoreResponse.ID, err)
	}
	d.SetId(serverID)
	createTimeout = d.Timeout(schema.TimeoutCreate) - time.Since(startTime)
	if createTimeout <= 0 {
		return diag.Errorf("Timed out waiting for restored VKCS instance %q to become active", serverID)
	}

	return finishComputeInstanceCreate(ctx, d, meta, computeClient, serverID, createTimeout, true, startTime, restoreResponse.ID, nil)
}

func finishComputeInstanceCreate(ctx context.Context, d *schema.ResourceData, meta interface{}, computeClient *gophercloud.ServiceClient, serverID string, createTimeout time.Duration, restoring bool, startTime time.Time, restoreID string, diags diag.Diagnostics) diag.Diagnostics {
	var err error
	if restoreID != "" {
		if err = d.Set("restore_id", restoreID); err != nil {
			return diag.Errorf("Error storing restore operation ID: %s", err)
		}
	}
	log.Printf("[INFO] Instance ID: %s", serverID)
	d.SetId(serverID)

	// Wait for the instance to become running so we can get some attributes
	// that aren't available until later.
	log.Printf(
		"[DEBUG] Waiting for instance (%s) to become running",
		serverID)

	var refreshInstanceState retry.StateRefreshFunc
	if restoring {
		refreshInstanceState = serverStateRestoringRefreshFunc(computeClient, serverID)
	} else {
		refreshInstanceState = ServerStateRefreshFunc(computeClient, serverID)
	}
	stateConf := &retry.StateChangeConf{
		Pending:    []string{"BUILD"},
		Target:     []string{"ACTIVE"},
		Refresh:    refreshInstanceState,
		Timeout:    createTimeout,
		Delay:      10 * time.Second,
		MinTimeout: 3 * time.Second,
	}

	err = retry.RetryContext(ctx, stateConf.Timeout, func() *retry.RetryError {
		_, err = stateConf.WaitForStateContext(ctx)
		if err != nil {
			log.Printf("[DEBUG] Retrying after error: %s", err)
			return util.CheckForRetryableError(err)
		}
		return nil
	})

	if err != nil {
		return diag.Errorf(
			"Error waiting for instance (%s) to become ready: %s",
			serverID, err)
	}

	vmState := d.Get("power_state").(string)
	if strings.ToLower(vmState) == "shutoff" {
		err = istartstop.Stop(computeClient, d.Id()).ExtractErr()
		if err != nil {
			return diag.Errorf("Error stopping VKCS instance: %s", err)
		}
		stopStateConf := &retry.StateChangeConf{
			// Pending:    []string{"ACTIVE"},
			Target:     []string{"SHUTOFF"},
			Refresh:    ServerStateRefreshFunc(computeClient, d.Id()),
			Timeout:    createTimeout,
			Delay:      10 * time.Second,
			MinTimeout: 3 * time.Second,
		}

		log.Printf("[DEBUG] Waiting for instance (%s) to stop", d.Id())
		_, err = stopStateConf.WaitForStateContext(ctx)
		if err != nil {
			return diag.Errorf("Error waiting for instance (%s) to become inactive(shutoff): %s", d.Id(), err)
		}
	}

	vendorOptionsRaw := d.Get("vendor_options").(*schema.Set)
	if shouldGetServerPassword(vendorOptionsRaw) {
		passwordData, err := getServerPasswordData(ctx, computeClient, serverID, d.Timeout(schema.TimeoutRead))
		if err != nil {
			return diag.FromErr(fmt.Errorf("failed to get server password: %w", err))
		}
		d.Set("password_data", passwordData)
	}

	if password, ok := d.GetOk("admin_pass"); ok {
		err = setAdminPassword(ctx, computeClient, serverID, password.(string), d.Timeout(schema.TimeoutCreate)-time.Since(startTime))
		if err != nil {
			return diag.FromErr(fmt.Errorf("failed to set admin password: %w", err))
		}
	}

	diags = append(diags, resourceComputeInstanceRead(ctx, d, meta)...)
	return diags
}

func resourceComputeInstanceRead(_ context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	config := meta.(clients.Config)
	checkpointID := d.Get("checkpoint_id").(string)
	sourceResourceID := d.Get("source_resource_id").(string)
	restoreID := d.Get("restore_id").(string)
	computeClient, err := config.ComputeV2Client(util.GetRegion(d, config))
	if err != nil {
		return diag.Errorf("Error creating VKCS compute client: %s", err)
	}

	var server *servers.Server
	if pendingID, pending := restoreOperationIDFromPendingResourceID(d.Id()); pending {
		backupClient, err := config.BackupV1Client(util.GetRegion(d, config), config.GetProjectID())
		if err != nil {
			return diag.Errorf("Error creating VKCS backup client for restore %q: %s", pendingID, err)
		}
		pendingRestore, err := resolvePendingRestore(backupClient, pendingID, sourceResourceID)
		if err != nil {
			if errutil.IsNotFound(err) {
				return diag.Errorf("Backup restore %q is not visible yet; retry Terraform refresh", pendingID)
			}
			return diag.Errorf("Error resolving pending backup restore %q: %s", pendingID, err)
		}
		if err := d.Set("restore_id", pendingID); err != nil {
			return diag.Errorf("Error storing restore operation ID: %s", err)
		}
		if !pendingRestore.done {
			return diag.Errorf("Backup restore %q is still in progress; rerun Terraform after the restore reaches a terminal status", pendingID)
		}
		if pendingRestore.serverID == "" {
			if pendingRestore.failed {
				// No Nova server was restored, so there is no compute instance for
				// this resource to manage or clean up.
				d.SetId("")
				return nil
			}
			// Preserve the operation ID so users can inspect the terminal result
			// through vkcs_backup_restore instead of exposing it as a VM ID.
			return diag.Errorf("Backup restore %q completed without a restored VM; inspect the operation with vkcs_backup_restore", pendingID)
		}
		server, err = iservers.Get(computeClient, pendingRestore.serverID).Extract()
		if err != nil {
			if errutil.IsNotFound(err) {
				return diag.Errorf("Restored VM %q is not visible in Nova yet; Terraform kept restore operation %q in state, retry refresh later", pendingRestore.serverID, pendingID)
			}
			return diag.FromErr(err)
		}
		d.SetId(pendingRestore.serverID)
	}
	if server == nil {
		server, err = iservers.Get(computeClient, d.Id()).Extract()
		if err != nil {
			return diag.FromErr(util.CheckDeleted(d, err, "server"))
		}
	}

	log.Printf("[DEBUG] Retrieved Server %s: %+v", d.Id(), server)

	d.Set("name", server.Name)

	// Get the instance network and address information
	networks, err := flattenInstanceNetworks(d, meta)
	if err != nil {
		return diag.FromErr(err)
	}

	// Determine the best IPv4 addresses to access the instance with
	hostv4 := getInstanceAccessAddresses(d, networks)

	// AccessIPv4 isn't standard in OpenStack, but there have been reports
	// of them being used in some environments.
	if server.AccessIPv4 != "" && hostv4 == "" {
		hostv4 = server.AccessIPv4
	}

	d.Set("network", networks)
	d.Set("access_ip_v4", hostv4)

	// Determine the best IP address to use for SSH connectivity.
	// Prefer IPv4.
	var preferredSSHAddress string
	if hostv4 != "" {
		preferredSSHAddress = hostv4
	}

	if preferredSSHAddress != "" {
		// Initialize the connection info
		d.SetConnInfo(map[string]string{
			"type": "ssh",
			"host": preferredSSHAddress,
		})
	}

	d.Set("all_metadata", server.Metadata)

	sgNames := make([]string, len(server.SecurityGroups))
	sgIDs := make([]string, len(server.SecurityGroups))
	for i, sg := range server.SecurityGroups {
		sgNames[i] = sg["name"].(string)
		sgIDs[i] = sg["id"].(string)
	}
	d.Set("security_groups", sgNames)
	d.Set("security_group_ids", sgIDs)

	flavorID, ok := server.Flavor["id"].(string)
	if !ok {
		return diag.Errorf("Error setting VKCS server's flavor: %v", server.Flavor)
	}
	d.Set("flavor_id", flavorID)

	d.Set("key_pair", server.KeyName)
	flavor, err := iflavors.Get(computeClient, flavorID).Extract()
	if err != nil {
		return diag.FromErr(err)
	}
	d.Set("flavor_name", flavor.Name)

	// Set the instance's image information appropriately
	if err := setImageInformation(computeClient, server, d); err != nil {
		return diag.FromErr(err)
	}

	var serverWithExt struct {
		servers.Server
		availabilityzones.ServerAvailabilityZoneExt
		iservers.PreemptibleExt
	}

	// Do another Get so the above work is not disturbed.
	err = iservers.Get(computeClient, d.Id()).ExtractInto(&serverWithExt)
	if err != nil {
		return diag.FromErr(util.CheckDeleted(d, err, "server"))
	}
	d.Set("preemptible", serverWithExt.Preemptible)

	// Set the availability zone. Offloaded instances do not report it, so keep
	// the value already known from the configuration or the previous read.
	if serverWithExt.AvailabilityZone != "" {
		d.Set("availability_zone", serverWithExt.AvailabilityZone)
	} else {
		log.Printf("[DEBUG] Availability zone is not reported for instance %s, keeping the current value", d.Id())
	}

	// Set the region
	d.Set("region", util.GetRegion(d, config))

	// Set the current power_state
	currentStatus := strings.ToLower(server.Status)
	d.Set("power_state", currentStatus)

	// Populate tags.
	instanceTags, err := itags.List(computeClient, server.ID).Extract()
	if err != nil {
		log.Printf("[DEBUG] Unable to get tags for vkcs_compute_instance: %s", err)
	} else {
		ComputeInstanceReadTags(d, instanceTags)
	}

	if err := resourceComputeInstanceReadServerGroup(computeClient, d); err != nil {
		return diag.FromErr(err)
	}
	if checkpointID != "" {
		if err := d.Set("checkpoint_id", checkpointID); err != nil {
			return diag.FromErr(err)
		}
	}
	if sourceResourceID != "" {
		if err := d.Set("source_resource_id", sourceResourceID); err != nil {
			return diag.FromErr(err)
		}
	}
	if restoreID != "" {
		if err := d.Set("restore_id", restoreID); err != nil {
			return diag.FromErr(err)
		}
	}

	return nil
}

func resourceComputeInstanceUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	if restoreID, pending := restoreOperationIDFromPendingResourceID(d.Id()); pending {
		return diag.Errorf("Cannot update vkcs_compute_instance while backup restore %q is pending", restoreID)
	}

	config := meta.(clients.Config)
	computeClient, err := config.ComputeV2Client(util.GetRegion(d, config))
	if err != nil {
		return diag.Errorf("Error creating VKCS compute client: %s", err)
	}

	var updateOpts servers.UpdateOpts
	if d.HasChange("name") {
		updateOpts.Name = d.Get("name").(string)
	}

	if updateOpts != (servers.UpdateOpts{}) {
		_, err := iservers.Update(computeClient, d.Id(), updateOpts).Extract()
		if err != nil {
			return diag.Errorf("Error updating VKCS server: %s", err)
		}
	}

	if d.HasChange("power_state") {
		powerStateOldRaw, powerStateNewRaw := d.GetChange("power_state")
		powerStateOld := powerStateOldRaw.(string)
		powerStateNew := powerStateNewRaw.(string)
		if strings.ToLower(powerStateNew) == "shelved_offloaded" {
			err = ishelveunshelve.Shelve(computeClient, d.Id()).ExtractErr()
			if err != nil {
				return diag.Errorf("Error shelve VKCS instance: %s", err)
			}
			shelveStateConf := &retry.StateChangeConf{
				// Pending:    []string{"ACTIVE"},
				Target:     []string{"SHELVED_OFFLOADED"},
				Refresh:    ServerStateRefreshFunc(computeClient, d.Id()),
				Timeout:    d.Timeout(schema.TimeoutUpdate),
				Delay:      10 * time.Second,
				MinTimeout: 3 * time.Second,
			}

			log.Printf("[DEBUG] Waiting for instance (%s) to shelve", d.Id())
			_, err = shelveStateConf.WaitForStateContext(ctx)
			if err != nil {
				return diag.Errorf("Error waiting for instance (%s) to become shelve: %s", d.Id(), err)
			}
		}
		if strings.ToLower(powerStateNew) == "shutoff" {
			err = istartstop.Stop(computeClient, d.Id()).ExtractErr()
			if err != nil {
				return diag.Errorf("Error stopping VKCS instance: %s", err)
			}
			stopStateConf := &retry.StateChangeConf{
				// Pending:    []string{"ACTIVE"},
				Target:     []string{"SHUTOFF"},
				Refresh:    ServerStateRefreshFunc(computeClient, d.Id()),
				Timeout:    d.Timeout(schema.TimeoutUpdate),
				Delay:      10 * time.Second,
				MinTimeout: 3 * time.Second,
			}

			log.Printf("[DEBUG] Waiting for instance (%s) to stop", d.Id())
			_, err = stopStateConf.WaitForStateContext(ctx)
			if err != nil {
				return diag.Errorf("Error waiting for instance (%s) to become inactive(shutoff): %s", d.Id(), err)
			}
		}
		if strings.ToLower(powerStateNew) == "active" {
			if strings.ToLower(powerStateOld) == "shelved" || strings.ToLower(powerStateOld) == "shelved_offloaded" {
				unshelveOpt := &shelveunshelve.UnshelveOpts{
					AvailabilityZone: d.Get("availability_zone").(string),
				}
				err = ishelveunshelve.Unshelve(computeClient, d.Id(), unshelveOpt).ExtractErr()
				if err != nil {
					return diag.Errorf("Error unshelving VKCS instance: %s", err)
				}
			} else {
				err = istartstop.Start(computeClient, d.Id()).ExtractErr()
				if err != nil {
					return diag.Errorf("Error starting VKCS instance: %s", err)
				}
			}
			startStateConf := &retry.StateChangeConf{
				// Pending:    []string{"SHUTOFF"},
				Target:     []string{"ACTIVE"},
				Refresh:    ServerStateRefreshFunc(computeClient, d.Id()),
				Timeout:    d.Timeout(schema.TimeoutUpdate),
				Delay:      10 * time.Second,
				MinTimeout: 3 * time.Second,
			}

			log.Printf("[DEBUG] Waiting for instance (%s) to start/unshelve", d.Id())
			_, err = startStateConf.WaitForStateContext(ctx)
			if err != nil {
				return diag.Errorf("Error waiting for instance (%s) to become active: %s", d.Id(), err)
			}
		}
	}

	if d.HasChange("block_device") {
		if diags := resourceComputeInstanceUpdateBlockDevices(ctx, d, config); diags != nil {
			return diags
		}
	}

	if d.HasChange("availability_zone") {
		_, newAZRaw := d.GetChange("availability_zone")
		targetAZ := availabilityZoneName(newAZRaw.(string))

		currentAZ, err := getServerAvailabilityZone(computeClient, d.Id())
		if err != nil {
			return diag.FromErr(err)
		}

		// Do not trigger a migration when the server is already in the target
		// availability zone, e.g. it has been moved by another actor or the
		// change has already been applied.
		if targetAZ == "" || currentAZ == targetAZ {
			log.Printf("[DEBUG] Instance (%s) is already in availability zone %s, skipping change", d.Id(), targetAZ)
		} else {
			log.Printf("[DEBUG] Changing availability zone of instance (%s) from %s to %s", d.Id(), currentAZ, targetAZ)

			err = iserveraz.ChangeAvailabilityZone(computeClient, d.Id(), iserveraz.ChangeOpts{AvailabilityZone: targetAZ}).ExtractErr()
			if err != nil {
				return diag.Errorf("Error changing availability zone of VKCS instance %s: %s", d.Id(), err)
			}

			stateConf := &retry.StateChangeConf{
				Pending:    []string{"pending"},
				Target:     []string{"changed"},
				Refresh:    serverAvailabilityZoneStateRefreshFunc(computeClient, d.Id(), targetAZ),
				Timeout:    d.Timeout(schema.TimeoutUpdate),
				Delay:      10 * time.Second,
				MinTimeout: 3 * time.Second,
			}

			log.Printf("[DEBUG] Waiting for instance (%s) availability zone to become %s", d.Id(), targetAZ)
			_, err = stateConf.WaitForStateContext(ctx)
			if err != nil {
				return diag.Errorf("Error waiting for availability zone of instance (%s) to change: %s", d.Id(), err)
			}
		}
	}

	if diags := resourceComputeInstanceUpdateServerGroup(ctx, d, computeClient); diags != nil {
		return diags
	}

	if d.HasChange("metadata") {
		oldMetadata, newMetadataRaw := d.GetChange("metadata")

		newMetadata := util.ExpandToMapStringString(newMetadataRaw.(map[string]any))
		monitoringSettings, err := resourceInstanceCloudMonitoring(d)
		if err != nil {
			return diag.Diagnostics{{
				Severity: diag.Error,
				Summary:  fmt.Sprintf("Error updating VKCS server (%s): %s", d.Id(), err),
				AttributePath: cty.Path{
					cty.GetAttrStep{Name: "cloud_monitoring"},
				},
			}}
		}
		if err = addServiceUserIDToMetadata(newMetadata, monitoringSettings); err != nil {
			return diag.Diagnostics{{
				Severity: diag.Error,
				Summary:  fmt.Sprintf("Error updating VKCS server (%s) metadata: %s", d.Id(), err),
				AttributePath: cty.Path{
					cty.GetAttrStep{Name: "metadata"},
					cty.IndexStep{Key: cty.StringVal("service_user_id")},
				},
			}}
		}

		var metadataToDelete []string

		// Determine if any metadata keys were removed from the configuration.
		// Then request those keys to be deleted.
		for oldKey := range oldMetadata.(map[string]any) {
			_, found := newMetadata[oldKey]
			if !found {
				metadataToDelete = append(metadataToDelete, oldKey)
			}
		}

		for _, key := range metadataToDelete {
			err := iservers.DeleteMetadatum(computeClient, d.Id(), key).ExtractErr()
			if err != nil {
				return diag.Errorf("Error deleting metadata (%s) from server (%s): %s", key, d.Id(), err)
			}
		}

		// Update existing metadata and add any new metadata.
		metadataOpts := make(servers.MetadataOpts)
		for k, v := range newMetadata {
			metadataOpts[k] = v
		}

		_, err = iservers.UpdateMetadata(computeClient, d.Id(), metadataOpts).Extract()
		if err != nil {
			return diag.Errorf("Error updating VKCS server (%s) metadata: %s", d.Id(), err)
		}
	}

	if d.HasChange("security_groups") {
		oldSGRaw, newSGRaw := d.GetChange("security_groups")
		oldSGSet := oldSGRaw.(*schema.Set)
		newSGSet := newSGRaw.(*schema.Set)
		sgToAdd := util.ExpandToStringSlice(newSGSet.Difference(oldSGSet).List())
		sgToRemove := util.ExpandToStringSlice(oldSGSet.Difference(newSGSet).List())

		log.Printf("[DEBUG] Security groups to add: %v", sgToAdd)
		log.Printf("[DEBUG] Security groups to remove: %v", sgToRemove)

		updateSecGroups(computeClient, d.Id(), sgToAdd, sgToRemove)
	}

	if d.HasChange("security_group_ids") {
		oldSGRaw, newSGRaw := d.GetChange("security_group_ids")
		oldSGSet := oldSGRaw.(*schema.Set)
		newSGSet := newSGRaw.(*schema.Set)
		sgIDsToAdd := util.ExpandToStringSlice(newSGSet.Difference(oldSGSet).List())
		sgIDsToRemove := util.ExpandToStringSlice(oldSGSet.Difference(newSGSet).List())

		log.Printf("[DEBUG] Security group ids to add: %v", sgIDsToAdd)
		log.Printf("[DEBUG] Security group ids to remove: %v", sgIDsToRemove)

		updateSecGroups(computeClient, d.Id(), sgIDsToAdd, sgIDsToRemove)
	}

	if d.HasChange("admin_pass") {
		if newPwd, ok := d.Get("admin_pass").(string); ok {
			err := iservers.ChangeAdminPassword(computeClient, d.Id(), newPwd).ExtractErr()
			if err != nil {
				old, _ := d.GetChange("admin_pass")
				d.Set("admin_pass", old)
				return diag.Errorf("Error changing admin password of VKCS server %s: %s", d.Id(), err)
			}
		}
	}

	if d.HasChange("flavor_id") || d.HasChange("flavor_name") {
		// Get vendor_options
		vendorOptionsRaw := d.Get("vendor_options").(*schema.Set)
		var ignoreResizeConfirmation bool
		if vendorOptionsRaw.Len() > 0 {
			vendorOptions := util.ExpandVendorOptions(vendorOptionsRaw.List())
			ignoreResizeConfirmation = vendorOptions["ignore_resize_confirmation"].(bool)
		}

		var newFlavorID string
		var err error
		flavorName, flavorNameConfigured := configuredFlavorName(d)
		switch {
		case flavorNameConfigured && d.HasChange("flavor_name"):
			newFlavorID, err = flavorsutils.IDFromName(computeClient, flavorName)
		case d.HasChange("flavor_id"):
			newFlavorID = d.Get("flavor_id").(string)
		case flavorNameConfigured:
			newFlavorID, err = flavorsutils.IDFromName(computeClient, flavorName)
		default:
			newFlavorName := d.Get("flavor_name").(string)
			newFlavorID, err = flavorsutils.IDFromName(computeClient, newFlavorName)
		}
		if err != nil {
			return diag.FromErr(err)
		}

		server, err := iservers.Get(computeClient, d.Id()).Extract()
		if err != nil {
			return diag.Errorf("Error retrieving VKCS server %s: %s", d.Id(), err)
		}

		currentFlavorID, _ := server.Flavor["id"].(string)
		needsWait := true
		if currentFlavorID == newFlavorID {
			switch server.Status {
			case "ACTIVE", "SHUTOFF", "SHELVED_OFFLOADED":
				needsWait = false
			}
		}

		if currentFlavorID == newFlavorID {
			// The resize may have already completed, for example when a previous
			// apply failed after the flavor was changed. Do not start another
			// resize in that case.
			log.Printf("[DEBUG] Instance %s already has flavor %s, skipping resize", d.Id(), newFlavorID)
		} else {
			resizeOpts := &servers.ResizeOpts{
				FlavorRef: newFlavorID,
			}
			log.Printf("[DEBUG] Resize configuration: %#v", resizeOpts)
			err = iservers.Resize(computeClient, d.Id(), resizeOpts).ExtractErr()
			if err != nil {
				return diag.Errorf("Error resizing VKCS server: %s", err)
			}
		}

		if needsWait {
			log.Printf("[DEBUG] Waiting for instance (%s) to finish resizing to flavor %s", d.Id(), newFlavorID)
			if err := waitForInstanceResize(ctx, computeClient, d.Id(), newFlavorID, ignoreResizeConfirmation, d.Timeout(schema.TimeoutUpdate)); err != nil {
				return diag.Errorf("Error waiting for instance (%s) to resize: %s", d.Id(), err)
			}
		}
	}

	// 	Perform any required updates to the tags.
	if d.HasChange("tags") {
		instanceTags := ComputeInstanceUpdateTags(d)
		instanceTagsOpts := tags.ReplaceAllOpts{Tags: instanceTags}
		instanceTags, err := tags.ReplaceAll(computeClient, d.Id(), instanceTagsOpts).Extract()
		if err != nil {
			return diag.Errorf("Error setting tags on vkcs_compute_instance %s: %s", d.Id(), err)
		}
		log.Printf("[DEBUG] Set tags %s on vkcs_compute_instance %s", instanceTags, d.Id())
	}

	return resourceComputeInstanceRead(ctx, d, meta)
}

func updateSecGroups(computeClient *gophercloud.ServiceClient, resourceID string, sgToAdd, sgToRemove []string) diag.Diagnostics {
	for _, groupName := range sgToRemove {
		err := isecgroups.RemoveServer(computeClient, resourceID, groupName).ExtractErr()
		if err != nil && err.Error() != "EOF" {
			if errutil.IsNotFound(err) {
				continue
			}

			return diag.Errorf("Error removing security group (%s) from VKCS server (%s): %s", groupName, resourceID, err)
		}
		log.Printf("[DEBUG] Removed security group (%s) from instance (%s)", groupName, resourceID)
	}

	for _, groupName := range sgToAdd {
		err := isecgroups.AddServer(computeClient, resourceID, groupName).ExtractErr()
		if err != nil && err.Error() != "EOF" {
			return diag.Errorf("Error adding security group (%s) to VKCS server (%s): %s", groupName, resourceID, err)
		}
		log.Printf("[DEBUG] Added security group (%s) to instance (%s)", groupName, resourceID)
	}

	return nil
}

// resourceComputeInstanceUpdateBlockDevices applies block_device volume changes
// in place. Changes that cannot be applied this way are forced to a new instance
// during the plan phase.
func resourceComputeInstanceUpdateBlockDevices(
	ctx context.Context,
	d *schema.ResourceData,
	config clients.Config,
) diag.Diagnostics {
	oldRaw, newRaw := d.GetChange("block_device")
	oldBds, _ := oldRaw.([]interface{})
	newBds, _ := newRaw.([]interface{})

	if len(oldBds) != len(newBds) {
		return diag.Errorf("changing the number of block devices requires recreating the instance")
	}

	region := util.GetRegion(d, config)
	var computeClient, blockStorageClient *gophercloud.ServiceClient
	var volumes []blockDeviceVolume
	volumesLoaded := false

	for i := range newBds {
		oldEntry, ok := oldBds[i].(map[string]interface{})
		if !ok {
			continue
		}
		newEntry, ok := newBds[i].(map[string]interface{})
		if !ok {
			continue
		}

		update, inPlace, err := planBlockDeviceVolumeUpdate(oldEntry, newEntry)
		if err != nil {
			return diag.Errorf("Error updating block device %d of VKCS instance %s: %s", i, d.Id(), err)
		}
		if update.empty() {
			continue
		}
		if !inPlace {
			return diag.Errorf(
				"Error updating block device %d of VKCS instance %s: %s",
				i, d.Id(), errBlockDeviceVolumeUnsupported,
			)
		}

		if !volumesLoaded {
			computeClient, err = config.ComputeV2Client(region)
			if err != nil {
				return diag.Errorf("Error creating VKCS compute client: %s", err)
			}

			blockStorageClient, err = config.BlockStorageV3Client(region)
			if err != nil {
				return diag.Errorf("Error creating VKCS block storage client: %s", err)
			}

			server, err := iservers.Get(computeClient, d.Id()).Extract()
			if err != nil {
				return diag.Errorf("Error getting VKCS instance %s: %s", d.Id(), err)
			}

			for _, attached := range server.AttachedVolumes {
				volume, err := ivolumes.Get(blockStorageClient, attached.ID).Extract()
				if err != nil {
					return diag.Errorf("Error getting volume %s: %s", attached.ID, err)
				}

				volumes = append(volumes, blockDeviceVolume{
					ID:         volume.ID,
					Size:       volume.Size,
					VolumeType: volume.VolumeType,
					ImageID:    volume.VolumeImageMetadata["image_id"],
				})
			}

			volumesLoaded = true
		}

		if len(volumes) == 0 {
			return diag.Errorf(
				"Error updating block device %d of VKCS instance %s: %s: the instance has no attached volumes, unshelve it or wait for it to become active",
				i, d.Id(), errBlockDeviceVolumeUnsupported,
			)
		}

		volume, err := resolveBlockDeviceVolume(volumes, oldEntry)
		if err != nil {
			return diag.Errorf("Error updating block device %d of VKCS instance %s: %s", i, d.Id(), err)
		}

		if update.ExtendTo != 0 && update.ExtendTo != volume.Size {
			if update.ExtendTo < volume.Size {
				return diag.Errorf(
					"Error updating block device %d of VKCS instance %s: %s: %d -> %d GB",
					i, d.Id(), errBlockDeviceVolumeShrink, volume.Size, update.ExtendTo,
				)
			}

			err = ivolumeactions.ExtendSize(
				blockStorageClient,
				volume.ID,
				volumeactions.ExtendSizeOpts{NewSize: update.ExtendTo},
			).ExtractErr()
			if err != nil {
				return diag.Errorf("Error extending volume %s to %d GB: %s", volume.ID, update.ExtendTo, err)
			}

			err = waitForInstanceVolumeReady(ctx, blockStorageClient, volume.ID, d.Timeout(schema.TimeoutUpdate))
			if err != nil {
				return diag.FromErr(err)
			}

			volume.Size = update.ExtendTo
		}

		if update.RetypeTo != "" && update.RetypeTo != volume.VolumeType {
			opts := volumeactions.ChangeTypeOpts{
				NewType:         update.RetypeTo,
				MigrationPolicy: volumeactions.MigrationPolicyOnDemand,
			}

			err = ivolumeactions.ChangeType(blockStorageClient, volume.ID, opts).ExtractErr()
			if err != nil {
				return diag.Errorf("Error changing type of volume %s to %q: %s", volume.ID, update.RetypeTo, err)
			}

			err = waitForInstanceVolumeReady(ctx, blockStorageClient, volume.ID, d.Timeout(schema.TimeoutUpdate))
			if err != nil {
				return diag.FromErr(err)
			}
		}
	}

	return nil
}

func resourceComputeInstanceDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	config := meta.(clients.Config)
	if restoreID, pending := restoreOperationIDFromPendingResourceID(d.Id()); pending {
		backupClient, err := config.BackupV1Client(util.GetRegion(d, config), config.GetProjectID())
		if err != nil {
			return diag.Errorf("Error creating VKCS backup client for restore %q: %s", restoreID, err)
		}
		pendingRestore, err := resolvePendingRestore(backupClient, restoreID, d.Get("source_resource_id").(string))
		if err != nil {
			if errutil.IsNotFound(err) {
				return diag.Errorf("Backup restore %q is not visible yet; retry destroy after it appears", restoreID)
			}
			return diag.Errorf("Cannot safely resolve pending backup restore %q before deleting the compute instance: %s", restoreID, err)
		}
		if !pendingRestore.done {
			return diag.Errorf("Cannot delete vkcs_compute_instance while backup restore %q is still in progress; retry destroy after the restore reaches a terminal status", restoreID)
		}
		if pendingRestore.serverID == "" {
			if pendingRestore.failed {
				d.SetId("")
				return nil
			}
			return diag.Errorf("Cannot delete pending backup restore %q: the terminal operation did not report a Nova server ID; restore state was kept for recovery", restoreID)
		}
		d.SetId(pendingRestore.serverID)
	}

	computeClient, err := config.ComputeV2Client(util.GetRegion(d, config))
	if err != nil {
		return diag.Errorf("Error creating VKCS compute client: %s", err)
	}

	if d.Get("stop_before_destroy").(bool) {
		err = istartstop.Stop(computeClient, d.Id()).ExtractErr()
		if err != nil {
			log.Printf("[WARN] Error stopping vkcs_compute_instance: %s", err)
		} else {
			stopStateConf := &retry.StateChangeConf{
				Pending:    []string{"ACTIVE"},
				Target:     []string{"SHUTOFF"},
				Refresh:    ServerStateRefreshFunc(computeClient, d.Id()),
				Timeout:    d.Timeout(schema.TimeoutDelete),
				Delay:      10 * time.Second,
				MinTimeout: 3 * time.Second,
			}
			log.Printf("[DEBUG] Waiting for instance (%s) to stop", d.Id())
			_, err = stopStateConf.WaitForStateContext(ctx)
			if err != nil {
				log.Printf("[WARN] Error waiting for instance (%s) to stop: %s, proceeding to delete", d.Id(), err)
			}
		}
	}
	vendorOptionsRaw := d.Get("vendor_options").(*schema.Set)
	var detachPortBeforeDestroy bool
	if vendorOptionsRaw.Len() > 0 {
		vendorOptions := util.ExpandVendorOptions(vendorOptionsRaw.List())
		detachPortBeforeDestroy = vendorOptions["detach_ports_before_destroy"].(bool)
	}
	if detachPortBeforeDestroy {
		allInstanceNetworks, err := getAllInstanceNetworks(d, meta)
		if err != nil {
			log.Printf("[WARN] Unable to get vkcs_compute_instance ports: %s", err)
		} else {
			for _, network := range allInstanceNetworks {
				if network.Port != "" {
					stateConf := &retry.StateChangeConf{
						Pending:    []string{""},
						Target:     []string{"DETACHED"},
						Refresh:    computeInterfaceAttachDetachFunc(computeClient, d.Id(), network.Port),
						Timeout:    d.Timeout(schema.TimeoutDelete),
						Delay:      5 * time.Second,
						MinTimeout: 5 * time.Second,
					}
					if _, err = stateConf.WaitForStateContext(ctx); err != nil {
						return diag.Errorf("Error detaching vkcs_compute_instance %s: %s", d.Id(), err)
					}
				}
			}
		}
	}
	if d.Get("force_delete").(bool) {
		log.Printf("[DEBUG] Force deleting VKCS Instance %s", d.Id())
		err = iservers.ForceDelete(computeClient, d.Id()).ExtractErr()
		if err != nil {
			return diag.FromErr(util.CheckDeleted(d, err, "Error force deleting vkcs_compute_instance"))
		}
	} else {
		log.Printf("[DEBUG] Deleting VKCS Instance %s", d.Id())
		err = iservers.Delete(computeClient, d.Id()).ExtractErr()
		if err != nil {
			return diag.FromErr(util.CheckDeleted(d, err, "Error deleting vkcs_compute_instance"))
		}
	}

	log.Printf("[DEBUG] Deleting VKCS Instance %s", d.Id())
	err = iservers.Delete(computeClient, d.Id()).ExtractErr()
	if err != nil {
		return diag.FromErr(util.CheckDeleted(d, err, "Error deleting vkcs_compute_instance"))
	}
	// Wait for the instance to delete before moving on.
	log.Printf("[DEBUG] Waiting for instance (%s) to delete", d.Id())

	stateConf := &retry.StateChangeConf{
		Pending:    []string{"ACTIVE", "SHUTOFF"},
		Target:     []string{"DELETED", "SOFT_DELETED"},
		Refresh:    ServerStateRefreshFunc(computeClient, d.Id()),
		Timeout:    d.Timeout(schema.TimeoutDelete),
		Delay:      10 * time.Second,
		MinTimeout: 3 * time.Second,
	}

	_, err = stateConf.WaitForStateContext(ctx)
	if err != nil {
		return diag.Errorf(
			"Error waiting for instance (%s) to Delete:  %s",
			d.Id(), err)
	}

	return nil
}

func resourceComputeInstanceCustomizeDiff(ctx context.Context, diff *schema.ResourceDiff, v interface{}) error {
	if !diff.GetRawState().IsNull() && diff.Get("checkpoint_id").(string) != "" && diff.HasChange("name") {
		return diff.ForceNew("name")
	}

	bdsRaw := diff.Get("block_device").([]interface{})
	bds := make([]map[string]interface{}, len(bdsRaw))
	for i, v := range bdsRaw {
		defaultBootIdx := -1
		if i == 0 && len(bds) == 1 {
			defaultBootIdx = 0
		}
		bd := v.(map[string]interface{})
		key := fmt.Sprintf("block_device.%d.boot_index", i)
		if _, ok := diff.GetOkExists(key); !ok {
			bd["boot_index"] = defaultBootIdx
		}
		bds[i] = bd
	}

	if diff.Id() != "" {
		forceNewKeys, err := resourceComputeInstanceCustomizeBlockDevices(diff, bds)
		if err != nil {
			return err
		}

		if err := diff.SetNew("block_device", bds); err != nil {
			log.Printf("[DEBUG] failed to set diff for `block_device`: %s", err)
		}

		for _, key := range forceNewKeys {
			if err := diff.ForceNew(key); err != nil {
				return fmt.Errorf("error forcing a new instance for %s: %w", key, err)
			}
		}
	} else if err := diff.SetNew("block_device", bds); err != nil {
		log.Printf("[DEBUG] failed to set diff for `block_device`: %s", err)
	}

	if diff.GetRawState().IsNull() {
		vendorOptionsRaw := diff.Get("vendor_options").(*schema.Set)
		if shouldGetServerPassword(vendorOptionsRaw) {
			if _, ok := diff.GetOk("key_pair"); !ok {
				return errors.New("key_pair must be set if you would to get password of the server")
			}
			if _, ok := diff.GetOk("admin_pass"); ok {
				return errors.New("admin_pass must not be set if you would to get password of the server")
			}
		}
	}

	return nil
}

func validateCheckpointRestoreRawConfig(_ context.Context, req schema.ValidateResourceConfigFuncRequest, resp *schema.ValidateResourceConfigFuncResponse) {
	if err := validateCheckpointRestoreConfig(req.RawConfig); err != nil {
		resp.Diagnostics = append(resp.Diagnostics, diag.Diagnostic{
			Severity: diag.Error,
			Summary:  "Invalid checkpoint restore network configuration",
			Detail:   err.Error(),
		})
	}
}

func validateCheckpointRestoreConfig(config cty.Value) error {
	if config.IsNull() || !config.IsKnown() || !config.Type().IsObjectType() || !config.Type().HasAttribute("checkpoint_id") {
		return nil
	}

	checkpointID := config.GetAttr("checkpoint_id")
	if checkpointID.IsNull() || !checkpointID.IsKnown() || checkpointID.AsString() == "" {
		return nil
	}
	return validateCheckpointRestoreNetworkConfig(config)
}

func validateCheckpointRestoreNetworkConfig(config cty.Value) error {
	if config.IsNull() || !config.IsKnown() || !config.Type().IsObjectType() {
		return nil
	}
	if !config.Type().HasAttribute("network") {
		return nil
	}
	networks := config.GetAttr("network")
	if networks.IsNull() {
		return nil
	}
	if !networks.IsKnown() {
		return fmt.Errorf("network configuration must be known when restoring a checkpoint")
	}

	for _, network := range networks.AsValueSlice() {
		if network.IsNull() {
			continue
		}
		if !network.IsKnown() {
			return fmt.Errorf("network block configuration must be known when restoring a checkpoint")
		}
		if !network.Type().IsObjectType() {
			continue
		}
		for _, attribute := range []string{"port", "fixed_ip_v4"} {
			if !network.Type().HasAttribute(attribute) {
				continue
			}
			value := network.GetAttr(attribute)
			if value.IsNull() {
				continue
			}
			if !value.IsKnown() || value.AsString() != "" {
				return fmt.Errorf("network.%s is not supported when checkpoint_id is set", attribute)
			}
		}
	}

	return nil
}

// resourceComputeInstanceCustomizeBlockDevices adjusts the block_device diff for
// volume changes that can be applied without recreating the instance. It returns
// the keys that still require the instance to be recreated.
func resourceComputeInstanceCustomizeBlockDevices(
	diff *schema.ResourceDiff,
	bds []map[string]interface{},
) ([]string, error) {
	oldRaw, _ := diff.GetChange("block_device")
	oldBds, ok := oldRaw.([]interface{})
	if !ok || len(oldBds) != len(bds) {
		// The number of block devices changed, which the schema forces to a new
		// instance.
		return nil, nil
	}

	ambiguousBlank := ambiguousBlankBlockDevices(oldBds)

	var forceNewKeys []string
	for i := range bds {
		oldEntry, ok := oldBds[i].(map[string]interface{})
		if !ok {
			continue
		}
		newEntry := bds[i]

		// Another argument of this block device creates a new instance, so its
		// volume is not changed in place.
		if blockDeviceForceNewChanged(oldEntry, newEntry) {
			continue
		}

		sourceType, _ := oldEntry["source_type"].(string)

		// A volume created as a separate resource is resized and retyped on that
		// resource, so the instance ignores these arguments.
		if sourceType == "volume" {
			newEntry["volume_size"] = oldEntry["volume_size"]
			newEntry["volume_type"] = oldEntry["volume_type"]
			continue
		}

		// volume_size is optional, so keep the current size when the argument is
		// removed from the configuration.
		if newSize, _ := newEntry["volume_size"].(int); newSize == 0 {
			newEntry["volume_size"] = oldEntry["volume_size"]
		}

		update, inPlace, err := planBlockDeviceVolumeUpdate(oldEntry, newEntry)
		if err != nil {
			return nil, fmt.Errorf("block_device.%d: %w", i, err)
		}
		if update.empty() {
			continue
		}

		if !inPlace || ambiguousBlank[i] {
			forceNewKeys = append(forceNewKeys, blockDeviceVolumeChangedKeys(i, oldEntry, newEntry)...)
		}
	}

	return forceNewKeys, nil
}

// ambiguousBlankBlockDevices returns the indexes of blank block devices that
// cannot be mapped to an attached volume unambiguously.
func ambiguousBlankBlockDevices(oldBds []interface{}) map[int]bool {
	sizes := make(map[int]int)
	for _, raw := range oldBds {
		entry, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		if sourceType, _ := entry["source_type"].(string); sourceType == "blank" {
			size, _ := entry["volume_size"].(int)
			sizes[size]++
		}
	}

	ambiguous := make(map[int]bool)
	for i, raw := range oldBds {
		entry, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		if sourceType, _ := entry["source_type"].(string); sourceType != "blank" {
			continue
		}
		size, _ := entry["volume_size"].(int)
		if sizes[size] > 1 {
			ambiguous[i] = true
		}
	}

	return ambiguous
}

// blockDeviceVolumeChangedKeys returns the changed volume arguments of a block
// device that require a new instance.
func blockDeviceVolumeChangedKeys(i int, oldEntry, newEntry map[string]interface{}) []string {
	var keys []string
	if oldEntry["volume_size"] != newEntry["volume_size"] {
		keys = append(keys, fmt.Sprintf("block_device.%d.volume_size", i))
	}
	if oldEntry["volume_type"] != newEntry["volume_type"] {
		keys = append(keys, fmt.Sprintf("block_device.%d.volume_type", i))
	}

	return keys
}

func resourceComputeInstanceImportState(ctx context.Context, d *schema.ResourceData, meta interface{}) ([]*schema.ResourceData, error) {
	var serverWithAttachments struct {
		VolumesAttached []map[string]interface{} `json:"os-extended-volumes:volumes_attached"`
	}

	config := meta.(clients.Config)
	computeClient, err := config.ComputeV2Client(util.GetRegion(d, config))
	if err != nil {
		return nil, fmt.Errorf("error creating VKCS compute client: %s", err)
	}

	results := make([]*schema.ResourceData, 1)
	diagErr := resourceComputeInstanceRead(ctx, d, meta)
	if diagErr != nil {
		return nil, fmt.Errorf("error reading vkcs_compute_instance %s: %v", d.Id(), diagErr)
	}

	raw := iservers.Get(computeClient, d.Id())
	if raw.Err != nil {
		return nil, util.CheckDeleted(d, raw.Err, "vkcs_compute_instance")
	}

	if err := raw.ExtractInto(&serverWithAttachments); err != nil {
		log.Printf("[DEBUG] unable to unmarshal raw struct to serverWithAttachments: %s", err)
	}

	log.Printf("[DEBUG] Retrieved vkcs_compute_instance %s volume attachments: %#v",
		d.Id(), serverWithAttachments)

	var bds []map[string]interface{}
	if len(serverWithAttachments.VolumesAttached) > 0 {
		blockStorageClient, err := config.BlockStorageV3Client(util.GetRegion(d, config))
		if err != nil {
			return nil, fmt.Errorf("error creating VKCS volume client: %s", err)
		}
		var volMetaData = struct {
			VolumeImageMetadata map[string]interface{} `json:"volume_image_metadata"`
			ID                  string                 `json:"id"`
			Size                int                    `json:"size"`
			Bootable            string                 `json:"bootable"`
			VolumeType          string                 `json:"volume_type"`
		}{}
		for _, b := range serverWithAttachments.VolumesAttached {
			rawVolume := ivolumes.Get(blockStorageClient, b["id"].(string))
			if err := rawVolume.ExtractInto(&volMetaData); err != nil {
				log.Printf("[DEBUG] unable to unmarshal raw struct to volume metadata: %s", err)
			}

			log.Printf("[DEBUG] retrieved volume%+v", volMetaData)

			v := map[string]interface{}{
				"delete_on_termination": true,
				"boot_index":            -1,
				"destination_type":      "volume",
				"disk_bus":              "",
				"device_type":           "",
			}

			if imageID, ok := volMetaData.VolumeImageMetadata["image_id"]; ok && imageID != "" {
				v["uuid"] = imageID.(string)
				v["source_type"] = "image"
				v["volume_size"] = volMetaData.Size
				v["volume_type"] = volMetaData.VolumeType
			} else {
				v["uuid"] = volMetaData.ID
				v["source_type"] = "volume"
			}

			if volMetaData.Bootable == "true" {
				bds = append(bds, v)
			}
		}
		if len(bds) != 0 {
			bds[0]["boot_index"] = 0
		}

		d.Set("block_device", bds)
	}

	metadata, err := iservers.Metadata(computeClient, d.Id()).Extract()
	if err != nil {
		return nil, fmt.Errorf("unable to read metadata for vkcs_compute_instance %s: %s", d.Id(), err)
	}

	d.Set("metadata", metadata)

	results[0] = d

	return results, nil
}

// ServerStateRefreshFunc returns a retry.StateRefreshFunc that is used to watch
// an VKCS instance.
func ServerStateRefreshFunc(client *gophercloud.ServiceClient, instanceID string) retry.StateRefreshFunc {
	return func() (interface{}, string, error) {
		s, err := iservers.Get(client, instanceID).Extract()
		if err != nil {
			if errutil.IsNotFound(err) {
				return s, "DELETED", nil
			}
			return nil, "", err
		}

		if s.Status == "ERROR" {
			return s, s.Status, errors.New(s.Fault.Message)
		}

		return s, s.Status, nil
	}
}

// serverStateRestoringRefreshFunc keeps a restored instance pending while Nova
// has not exposed it yet, and fails if Nova reports it was deleted.
func serverStateRestoringRefreshFunc(client *gophercloud.ServiceClient, instanceID string) retry.StateRefreshFunc {
	serverStateRefresh := ServerStateRefreshFunc(client, instanceID)
	return func() (interface{}, string, error) {
		result, state, err := serverStateRefresh()
		if err == nil && state == "DELETED" {
			server, found := result.(*servers.Server)
			if !found || server == nil {
				return nil, "BUILD", nil
			}
			return server, "", fmt.Errorf("restored VKCS instance %q: VM was deleted before becoming active", instanceID)
		}
		return result, state, err
	}
}

// configuredFlavorName returns flavor_name from the resource configuration.
// Unlike d.Get, it does not return the value previously read into the state,
// so an explicitly configured name can be distinguished from a computed one.
func configuredFlavorName(d *schema.ResourceData) (string, bool) {
	raw := d.GetRawConfig()
	if raw.IsNull() || !raw.IsKnown() || !raw.Type().IsObjectType() ||
		!raw.Type().HasAttribute("flavor_name") {
		return "", false
	}

	value := raw.GetAttr("flavor_name")
	if value.IsNull() || !value.IsKnown() {
		return "", false
	}

	return value.AsString(), true
}

const (
	instanceResizeStatePending = "PENDING"
	instanceResizeStateDone    = "DONE"
)

// instanceResizeState returns the state of the resize operation. A resize is
// complete when the server reports the target flavor and is in a stable state.
// Shelved offloaded servers are resized synchronously by the compute API: they
// keep the SHELVED_OFFLOADED status, so it is a valid terminal state for them.
func instanceResizeState(s *servers.Server, targetFlavorID string) (string, error) {
	switch s.Status {
	case "ERROR":
		if s.Fault.Message != "" {
			return "", errors.New(s.Fault.Message)
		}
		return "", errors.New("instance entered ERROR state during resize")
	case "DELETED", "SOFT_DELETED":
		return "", errors.New("instance was deleted during resize")
	case "REVERT_RESIZE":
		return "", errors.New("resize was reverted")
	}

	flavorID, _ := s.Flavor["id"].(string)
	if flavorID != targetFlavorID {
		return instanceResizeStatePending, nil
	}

	switch s.Status {
	case "ACTIVE", "SHUTOFF", "SHELVED_OFFLOADED":
		return instanceResizeStateDone, nil
	}

	return instanceResizeStatePending, nil
}

func isResizeAlreadyConfirmed(err error) bool {
	return errutil.Is(err, 409)
}

// waitForInstanceResize waits for a resize to finish. VK Cloud confirms resizes
// automatically, so the instance may skip VERIFY_RESIZE and go straight to
// ACTIVE. The confirmation is only sent when VERIFY_RESIZE is observed, and a
// 409 response means the resize was already confirmed by the compute service.
func waitForInstanceResize(ctx context.Context, client *gophercloud.ServiceClient, instanceID, targetFlavorID string, ignoreConfirmation bool, timeout time.Duration) error {
	var confirmed bool
	var staleFlavorChecks int
	var lastStatus, lastFlavorID string
	var lastConfirmErr error

	stateConf := &retry.StateChangeConf{
		Pending:    []string{instanceResizeStatePending},
		Target:     []string{instanceResizeStateDone},
		Timeout:    timeout,
		Delay:      0,
		MinTimeout: 3 * time.Second,
		Refresh: func() (interface{}, string, error) {
			s, err := iservers.Get(client, instanceID).Extract()
			if err != nil {
				if errutil.IsNotFound(err) {
					return nil, "", fmt.Errorf("instance %s was deleted during resize", instanceID)
				}
				return nil, "", err
			}

			lastStatus = s.Status
			lastFlavorID, _ = s.Flavor["id"].(string)

			state, err := instanceResizeState(s, targetFlavorID)
			if err != nil {
				return nil, "", fmt.Errorf("instance %s: %w", instanceID, err)
			}
			if state == instanceResizeStateDone {
				return s, state, nil
			}

			switch s.Status {
			case "RESIZE", "VERIFY_RESIZE":
				staleFlavorChecks = 0
			case "ACTIVE", "SHUTOFF":
				// The waiter is only used when a resize has been requested or is
				// already in progress. A resize that fails is reverted
				// automatically in VK Cloud. Require a few consecutive
				// observations to avoid treating a stale read that still
				// reports the old flavor as a revert.
				staleFlavorChecks++
				if staleFlavorChecks >= 3 {
					return nil, "", fmt.Errorf("instance %s returned to %s state with the original flavor %s; resize was reverted", instanceID, s.Status, lastFlavorID)
				}
			}

			if s.Status == "VERIFY_RESIZE" && lastFlavorID == targetFlavorID && !ignoreConfirmation && !confirmed {
				confirmed = true
				log.Printf("[DEBUG] Confirming resize of instance %s", instanceID)
				lastConfirmErr = iservers.ConfirmResize(client, instanceID).ExtractErr()
				if lastConfirmErr != nil {
					if isResizeAlreadyConfirmed(lastConfirmErr) {
						log.Printf("[WARN] Confirm resize of instance %s returned 409, assuming the resize is already confirmed: %s", instanceID, lastConfirmErr)
					} else {
						return nil, "", fmt.Errorf("error confirming resize of instance %s: %w", instanceID, lastConfirmErr)
					}
				}
			}

			return s, instanceResizeStatePending, nil
		},
	}

	if _, err := stateConf.WaitForStateContext(ctx); err != nil {
		details := fmt.Sprintf("last status: %s, last flavor: %s", lastStatus, lastFlavorID)
		if lastConfirmErr != nil {
			details += fmt.Sprintf(", last confirm error: %s", lastConfirmErr)
		}
		return fmt.Errorf("%w (%s)", err, details)
	}

	return nil
}

type serverWithAvailabilityZone struct {
	servers.Server
	availabilityzones.ServerAvailabilityZoneExt
	extendedstatus.ServerExtendedStatusExt
}

func getServerAvailabilityZone(client *gophercloud.ServiceClient, id string) (string, error) {
	var server serverWithAvailabilityZone
	if err := iservers.Get(client, id).ExtractInto(&server); err != nil {
		return "", err
	}

	return server.AvailabilityZone, nil
}

// serverAvailabilityZoneStateRefreshFunc returns a retry.StateRefreshFunc that
// waits until the server is located in the requested availability zone and no
// asynchronous task is in progress.
func serverAvailabilityZoneStateRefreshFunc(client *gophercloud.ServiceClient, instanceID, zone string) retry.StateRefreshFunc {
	return func() (interface{}, string, error) {
		var s serverWithAvailabilityZone
		err := iservers.Get(client, instanceID).ExtractInto(&s)
		if err != nil {
			if errutil.IsNotFound(err) {
				return s, "DELETED", nil
			}
			return nil, "", err
		}

		if s.Status == "ERROR" {
			return s, s.Status, errors.New(s.Fault.Message)
		}

		if s.AvailabilityZone == zone && s.TaskState == "" && isServerStatusSettled(s.Status) {
			return s, "changed", nil
		}

		return s, "pending", nil
	}
}

// isServerStatusSettled reports whether the server has no task in progress,
// including a migration or resize.
func isServerStatusSettled(status string) bool {
	switch status {
	case "ACTIVE", "SHUTOFF", "PAUSED", "SHELVED", "SHELVED_OFFLOADED":
		return true
	default:
		return false
	}
}

// availabilityZoneName strips the optional host and node parts from an
// availability zone value in the `az:host:node` format. The Compute API
// accepts only the availability zone name when changing it.
func availabilityZoneName(az string) string {
	if idx := strings.Index(az, ":"); idx != -1 {
		return az[:idx]
	}

	return az
}

// resourceComputeInstanceReadServerGroup resolves the server group the instance
// currently belongs to and stores it in the `server_group_id` attribute. It is
// a no-op when the attribute is not set, so refreshing instances that do not
// manage server group membership does not issue extra requests.
func resourceComputeInstanceReadServerGroup(client *gophercloud.ServiceClient, d *schema.ResourceData) error {
	groupID := d.Get("server_group_id").(string)
	if groupID == "" {
		return nil
	}

	sg, err := iservergroups.Get(client, groupID).Extract()
	switch {
	case err == nil:
		if serverGroupHasMember(sg.Members, d.Id()) {
			return nil
		}
	case errutil.IsNotFound(err):
		// The group is gone; fall through and look the actual membership up.
	default:
		return fmt.Errorf("error retrieving server group %s: %w", groupID, err)
	}

	// The instance is not in the configured group. Find the group it actually
	// belongs to so the next plan can reconcile the membership.
	actualGroupID, err := findServerGroupByInstance(client, d.Id())
	if err != nil {
		return err
	}

	return d.Set("server_group_id", actualGroupID)
}

func findServerGroupByInstance(client *gophercloud.ServiceClient, instanceID string) (string, error) {
	allPages, err := iservergroups.List(client, servergroups.ListOpts{}).AllPages()
	if err != nil {
		return "", fmt.Errorf("error listing server groups: %w", err)
	}

	groups, err := servergroups.ExtractServerGroups(allPages)
	if err != nil {
		return "", fmt.Errorf("error extracting server groups: %w", err)
	}

	for _, sg := range groups {
		if serverGroupHasMember(sg.Members, instanceID) {
			return sg.ID, nil
		}
	}

	return "", nil
}

func serverGroupHasMember(members []string, instanceID string) bool {
	for _, m := range members {
		if m == instanceID {
			return true
		}
	}

	return false
}

func resourceComputeInstanceUpdateServerGroup(ctx context.Context, d *schema.ResourceData, client *gophercloud.ServiceClient) diag.Diagnostics {
	if !d.HasChange("server_group_id") {
		return nil
	}

	oldGroupRaw, newGroupRaw := d.GetChange("server_group_id")
	oldGroup := oldGroupRaw.(string)
	newGroup := newGroupRaw.(string)

	if oldGroup == newGroup {
		return nil
	}

	log.Printf("[DEBUG] Changing server group of instance %s from %q to %q", d.Id(), oldGroup, newGroup)

	addNeeded := newGroup != ""
	if addNeeded {
		// Keep the operation idempotent: the instance may already be a member
		// of the target group (e.g. it was added outside of Terraform).
		sg, err := iservergroups.Get(client, newGroup).Extract()
		if err == nil {
			addNeeded = !serverGroupHasMember(sg.Members, d.Id())
		} else if !errutil.IsNotFound(err) {
			return diag.Errorf("Error retrieving server group %s: %s", newGroup, err)
		}
	}

	// Nova only allows adding stopped or shelved servers to a group, so make
	// sure the instance is in an addable state before mutating membership.
	var stopAndRestart bool
	if addNeeded {
		server, err := iservers.Get(client, d.Id()).Extract()
		if err != nil {
			return diag.FromErr(err)
		}

		switch strings.ToLower(server.Status) {
		case "shutoff", "shelved", "shelved_offloaded":
			// already addable, nothing to do
		case "active":
			if !shouldStopBeforeServerGroupChange(d.Get("vendor_options").(*schema.Set)) {
				return diag.Errorf("Cannot add instance %s to server group %s while it is active: stop or shelve the server first, or enable `vendor_options.stop_before_server_group_change`", d.Id(), newGroup)
			}
			if err := stopComputeInstance(ctx, d, client); err != nil {
				return diag.FromErr(err)
			}
			stopAndRestart = true
		default:
			return diag.Errorf("Cannot add instance %s to server group %s: instance state is %q, but only stopped or shelved servers can be added to a server group", d.Id(), newGroup, server.Status)
		}
	}

	// Remove the instance from the old group first: nova rejects adding a
	// server that still belongs to another group.
	if oldGroup != "" && oldGroup != newGroup {
		if err := iservergroups.RemoveMember(client, oldGroup, d.Id()).ExtractErr(); err != nil && !errutil.IsNotFound(err) {
			if stopAndRestart {
				restartComputeInstance(ctx, d, client)
			}
			return diag.Errorf("Error removing instance %s from server group %s: %s", d.Id(), oldGroup, err)
		}
	}

	if addNeeded {
		if err := iservergroups.AddMember(client, newGroup, d.Id()).ExtractErr(); err != nil {
			// Best-effort restore of the previous membership so a failed move
			// does not leave the instance without a group.
			if oldGroup != "" && oldGroup != newGroup {
				if rbErr := iservergroups.AddMember(client, oldGroup, d.Id()).ExtractErr(); rbErr != nil {
					log.Printf("[DEBUG] Failed to restore instance %s membership in server group %s: %s", d.Id(), oldGroup, rbErr)
				}
			}
			if stopAndRestart {
				restartComputeInstance(ctx, d, client)
			}
			return diag.Errorf("Error adding instance %s to server group %s: %s", d.Id(), newGroup, err)
		}
	}

	if stopAndRestart {
		if err := startComputeInstance(ctx, d, client); err != nil {
			return diag.FromErr(err)
		}
	}

	return nil
}

func shouldStopBeforeServerGroupChange(vendorOptionsRaw *schema.Set) bool {
	if vendorOptionsRaw.Len() == 0 {
		return false
	}

	vendorOptions := util.ExpandVendorOptions(vendorOptionsRaw.List())
	stop, _ := vendorOptions["stop_before_server_group_change"].(bool)

	return stop
}

func stopComputeInstance(ctx context.Context, d *schema.ResourceData, client *gophercloud.ServiceClient) error {
	if err := istartstop.Stop(client, d.Id()).ExtractErr(); err != nil {
		return fmt.Errorf("error stopping VKCS instance: %w", err)
	}

	stateConf := &retry.StateChangeConf{
		Target:     []string{"SHUTOFF"},
		Refresh:    ServerStateRefreshFunc(client, d.Id()),
		Timeout:    d.Timeout(schema.TimeoutUpdate),
		Delay:      10 * time.Second,
		MinTimeout: 3 * time.Second,
	}

	if _, err := stateConf.WaitForStateContext(ctx); err != nil {
		return fmt.Errorf("error waiting for VKCS instance to become shutoff: %w", err)
	}

	return nil
}

// startComputeInstance starts the instance back and waits until it is active,
// unless the configured power_state is not active.
func startComputeInstance(ctx context.Context, d *schema.ResourceData, client *gophercloud.ServiceClient) error {
	switch strings.ToLower(d.Get("power_state").(string)) {
	case "shutoff", "shelved_offloaded":
		return nil
	}

	if err := istartstop.Start(client, d.Id()).ExtractErr(); err != nil {
		return fmt.Errorf("error starting VKCS instance: %w", err)
	}

	stateConf := &retry.StateChangeConf{
		Target:     []string{"ACTIVE"},
		Refresh:    ServerStateRefreshFunc(client, d.Id()),
		Timeout:    d.Timeout(schema.TimeoutUpdate),
		Delay:      10 * time.Second,
		MinTimeout: 3 * time.Second,
	}

	if _, err := stateConf.WaitForStateContext(ctx); err != nil {
		return fmt.Errorf("error waiting for VKCS instance to become active: %w", err)
	}

	return nil
}

// restartComputeInstance is a best-effort start used on error paths.
func restartComputeInstance(ctx context.Context, d *schema.ResourceData, client *gophercloud.ServiceClient) {
	if err := startComputeInstance(ctx, d, client); err != nil {
		log.Printf("[DEBUG] Failed to start instance %s after a server group change error: %s", d.Id(), err)
	}
}

func resourceInstanceSecGroupsV2(d *schema.ResourceData) []string {
	rawSecGroups := d.Get("security_groups").(*schema.Set).List()
	if len(rawSecGroups) > 0 {
		return util.ExpandToStringSlice(rawSecGroups)
	}

	return util.ExpandToStringSlice(d.Get("security_group_ids").(*schema.Set).List())
}

func resourceInstanceMetadataV2(d *schema.ResourceData) map[string]string {
	m := make(map[string]string)
	for key, val := range d.Get("metadata").(map[string]interface{}) {
		m[key] = val.(string)
	}
	return m
}

func addServiceUserIDToMetadata(metadata map[string]string, monitoringSettings *imonitoring.Settings) error {
	if monitoringSettings == nil {
		return nil
	}

	if _, ok := metadata["service_user_id"]; ok {
		return fmt.Errorf("use of the \"service_user_id\" key is prohibited when cloud monitoring is enabled")
	}

	metadata["service_user_id"] = monitoringSettings.UserID

	return nil
}

func ResourceInstanceBlockDevicesV2(_ *schema.ResourceData, bds []interface{}) ([]bootfromvolume.BlockDevice, error) {
	blockDeviceOpts := make([]bootfromvolume.BlockDevice, len(bds))
	for i, bd := range bds {
		bdM := bd.(map[string]interface{})
		blockDeviceOpts[i] = bootfromvolume.BlockDevice{
			UUID:                bdM["uuid"].(string),
			VolumeSize:          bdM["volume_size"].(int),
			BootIndex:           bdM["boot_index"].(int),
			DeleteOnTermination: bdM["delete_on_termination"].(bool),
			GuestFormat:         bdM["guest_format"].(string),
			VolumeType:          bdM["volume_type"].(string),
			DeviceType:          bdM["device_type"].(string),
			DiskBus:             bdM["disk_bus"].(string),
		}
		sourceType := bdM["source_type"].(string)
		switch sourceType {
		case "blank":
			blockDeviceOpts[i].SourceType = bootfromvolume.SourceBlank
		case "image":
			blockDeviceOpts[i].SourceType = bootfromvolume.SourceImage
		case "snapshot":
			blockDeviceOpts[i].SourceType = bootfromvolume.SourceSnapshot
		case "volume":
			blockDeviceOpts[i].SourceType = bootfromvolume.SourceVolume
		default:
			return blockDeviceOpts, fmt.Errorf("unknown block device source type %s", sourceType)
		}

		destinationType := bdM["destination_type"].(string)
		switch destinationType {
		case "local":
			blockDeviceOpts[i].DestinationType = bootfromvolume.DestinationLocal
		case "volume":
			blockDeviceOpts[i].DestinationType = bootfromvolume.DestinationVolume
		default:
			return blockDeviceOpts, fmt.Errorf("unknown block device destination type %s", destinationType)
		}
	}

	if len(blockDeviceOpts) == 1 {
		blockDeviceOpts[0].BootIndex = 0
	}

	log.Printf("[DEBUG] Block Device Options: %+v", blockDeviceOpts)
	return blockDeviceOpts, nil
}

func resourceInstanceSchedulerHintsV2(_ *schema.ResourceData, schedulerHintsRaw map[string]interface{}) schedulerhints.SchedulerHints {
	schedulerHints := schedulerhints.SchedulerHints{
		Group: schedulerHintsRaw["group"].(string),
	}

	return schedulerHints
}

func getImageIDFromConfig(imageClient *gophercloud.ServiceClient, d *schema.ResourceData) (string, error) {
	// If block_device was used, an Image does not need to be specified, unless an image/local
	// combination was used. This emulates normal boot behavior. Otherwise, ignore the image altogether.
	if vL, ok := d.GetOk("block_device"); ok {
		needImage := false
		for _, v := range vL.([]interface{}) {
			vM := v.(map[string]interface{})
			if vM["source_type"] == "image" && vM["destination_type"] == "local" {
				needImage = true
			}
		}
		if !needImage {
			return "", nil
		}
	}

	if imageID := d.Get("image_id").(string); imageID != "" {
		return imageID, nil
	}
	// try the OS_IMAGE_ID environment variable
	if v := os.Getenv("OS_IMAGE_ID"); v != "" {
		return v, nil
	}

	imageName := d.Get("image_name").(string)
	if imageName == "" {
		// try the OS_IMAGE_NAME environment variable
		if v := os.Getenv("OS_IMAGE_NAME"); v != "" {
			imageName = v
		}
	}

	if imageName != "" {
		imageID, err := imagesutils.IDFromName(imageClient, imageName)
		if err != nil {
			return "", err
		}
		return imageID, nil
	}

	return "", fmt.Errorf("neither a boot device, image ID, or image name were able to be determined")
}

func setImageInformation(computeClient *gophercloud.ServiceClient, server *servers.Server, d *schema.ResourceData) error {
	// If block_device was used, an Image does not need to be specified, unless an image/local
	// combination was used. This emulates normal boot behavior. Otherwise, ignore the image altogether.
	if vL, ok := d.GetOk("block_device"); ok {
		needImage := false
		for _, v := range vL.([]interface{}) {
			vM := v.(map[string]interface{})
			if vM["source_type"] == "image" && vM["destination_type"] == "local" {
				needImage = true
			}
		}
		if !needImage {
			d.Set("image_id", "Attempt to boot from volume - no image supplied")
			return nil
		}
	}

	if server.Image["id"] != nil {
		imageID := server.Image["id"].(string)
		if imageID != "" {
			d.Set("image_id", imageID)
			image, err := iimages.Get(computeClient, imageID).Extract()
			if err != nil {
				if errutil.IsNotFound(err) {
					// If the image name can't be found, set the value to "Image not found".
					// The most likely scenario is that the image no longer exists in the Image Service
					// but the instance still has a record from when it existed.
					d.Set("image_name", "Image not found")
					return nil
				}
				return err
			}
			d.Set("image_name", image.Name)
		}
	}

	return nil
}

func getFlavorID(computeClient *gophercloud.ServiceClient, d *schema.ResourceData) (string, error) {
	if flavorID := d.Get("flavor_id").(string); flavorID != "" {
		return flavorID, nil
	}
	// Try the OS_FLAVOR_ID environment variable
	if v := os.Getenv("OS_FLAVOR_ID"); v != "" {
		return v, nil
	}

	flavorName := d.Get("flavor_name").(string)
	if flavorName == "" {
		// Try the OS_FLAVOR_NAME environment variable
		if v := os.Getenv("OS_FLAVOR_NAME"); v != "" {
			flavorName = v
		}
	}

	if flavorName != "" {
		flavorID, err := flavorsutils.IDFromName(computeClient, flavorName)
		if err != nil {
			return "", err
		}
		return flavorID, nil
	}

	return "", fmt.Errorf("neither a flavor_id or flavor_name could be determined")
}

func resourceComputeSchedulerHintsHash(v interface{}) int {
	var buf bytes.Buffer

	m, ok := v.(map[string]interface{})
	if !ok {
		return hashcode.String(buf.String())
	}
	if m == nil {
		return hashcode.String(buf.String())
	}

	if m["group"] != nil {
		fmt.Fprintf(&buf, "%s-", m["group"].(string))
	}

	return hashcode.String(buf.String())
}

func checkBlockDeviceConfig(d *schema.ResourceData) diag.Diagnostics {
	vL, ok := d.GetOk("block_device")
	if !ok {
		return nil
	}

	vLs := vL.([]interface{})
	isBootIdxZeroSet := len(vLs) <= 1
	diags := diag.Diagnostics{}
	getAttrPath := func(idx int, attributeName string) cty.Path {
		return cty.Path{
			cty.GetAttrStep{Name: "block_device"},
			cty.IndexStep{Key: cty.NumberIntVal(int64(idx))},
			cty.GetAttrStep{Name: attributeName},
		}
	}
	for idx, v := range vLs {
		vM := v.(map[string]interface{})

		if vM["source_type"] != "blank" && vM["uuid"] == "" {
			diags = append(diags, diag.Diagnostic{
				Severity:      diag.Error,
				Summary:       fmt.Sprintf("you must specify a uuid for %s block device types", vM["source_type"]),
				AttributePath: getAttrPath(idx, "uuid"),
			})
		}

		if vM["source_type"] == "image" && vM["destination_type"] == "volume" {
			if vM["volume_size"] == 0 {
				diags = append(diags, diag.Diagnostic{
					Severity:      diag.Error,
					Summary:       "you must specify a volume_size when creating a volume from an image",
					AttributePath: getAttrPath(idx, "volume_size"),
				})
			}
		}

		if vM["source_type"] == "blank" && vM["destination_type"] == "local" {
			if vM["volume_size"] == 0 {
				diags = append(diags, diag.Diagnostic{
					Severity:      diag.Error,
					Summary:       "you must specify a volume_size when creating a blank block device",
					AttributePath: getAttrPath(idx, "volume_size"),
				})
			}
		}

		if vM["boot_index"] == 0 {
			isBootIdxZeroSet = true
		}

		deleteOnTermination := vM["delete_on_termination"].(bool)
		sourceType := vM["source_type"].(string)
		switch sourceType {
		case "blank", "image", "snapshot":
			if !deleteOnTermination {
				diags = append(diags, diag.Diagnostic{
					Severity:      diag.Warning,
					Summary:       fmt.Sprintf("delete_on_termination should be true, when source_type is %s", sourceType),
					AttributePath: getAttrPath(idx, "delete_on_termination"),
				})
			}
		case "volume":
			if deleteOnTermination {
				diags = append(diags, diag.Diagnostic{
					Severity:      diag.Warning,
					Summary:       "delete_on_termination should be false, when source_type is volume",
					AttributePath: getAttrPath(idx, "delete_on_termination"),
				})
			}
		}
	}

	if !isBootIdxZeroSet {
		diags = append(diags, diag.Diagnostic{
			Severity:      diag.Error,
			Summary:       "you must set boot_index to 0 for one of block_devices",
			AttributePath: cty.Path{cty.GetAttrStep{Name: "block_device"}},
		})
	}

	return diags
}

func resourceComputeInstancePersonalityHash(v interface{}) int {
	var buf bytes.Buffer
	m := v.(map[string]interface{})
	fmt.Fprintf(&buf, "%s-", m["file"].(string))

	return hashcode.String(buf.String())
}

func resourceInstancePersonalityV2(d *schema.ResourceData) servers.Personality {
	var personalities servers.Personality

	if v := d.Get("personality"); v != nil {
		personalityList := v.(*schema.Set).List()
		if len(personalityList) > 0 {
			for _, p := range personalityList {
				rawPersonality := p.(map[string]interface{})
				file := servers.File{
					Path:     rawPersonality["file"].(string),
					Contents: []byte(rawPersonality["content"].(string)),
				}

				log.Printf("[DEBUG] vkcs_compute_instance Personality: %+v", file)

				personalities = append(personalities, &file)
			}
		}
	}

	return personalities
}

// suppressAvailabilityZoneDetailDiffs will suppress diffs when a user specifies an
// availability zone in the format of `az:host:node` and Nova/Compute responds with
// only `az`.
func suppressAvailabilityZoneDetailDiffs(_, old, new string, _ *schema.ResourceData) bool {
	if strings.Contains(new, ":") {
		parts := strings.Split(new, ":")
		az := parts[0]

		if az == old {
			return true
		}
	}

	return false
}

// suppressPowerStateDiffs will allow a state of "error" or "migrating" even though we don't
// allow them as a user input.
func suppressPowerStateDiffs(_, old, _ string, _ *schema.ResourceData) bool {
	if old == "error" || old == "migrating" {
		return true
	}

	return false
}

func resourceInstanceCloudMonitoring(d *schema.ResourceData) (*imonitoring.Settings, error) {
	val, ok := d.GetOk("cloud_monitoring")
	if !ok {
		return nil, nil
	}

	settingsSet, ok := val.(*schema.Set)
	if !ok || settingsSet.Len() == 0 {
		return nil, fmt.Errorf("failed to read cloud_monitoring argument")
	}

	m, ok := settingsSet.List()[0].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("cloud_monitoring must be a map")
	}

	var settings imonitoring.Settings
	settings.UserID, ok = m["service_user_id"].(string)
	if !ok {
		return nil, fmt.Errorf("cloud_monitoring.service_user_id must be a string")
	}

	settings.Script, ok = m["script"].(string)
	if !ok {
		return nil, fmt.Errorf("cloud_monitoring.script must be a string")
	}

	return &settings, nil
}

func resourceInstanceUserData(d *schema.ResourceData, monitoringSettings *imonitoring.Settings) (string, error) {
	userData := d.Get("user_data").(string)
	userData = strings.TrimSpace(userData)
	if len(userData) > 0 && monitoringSettings != nil {
		return monitoring.MergeConfigs(monitoringSettings.Script, userData)
	}

	if len(userData) > 0 {
		return userData, nil
	}

	if monitoringSettings != nil {
		return monitoringSettings.Script, nil
	}

	return "", nil
}

func shouldGetServerPassword(vendorOptionsRaw *schema.Set) bool {
	var getPasswordData bool
	if vendorOptionsRaw.Len() > 0 {
		vendorOptions := util.ExpandVendorOptions(vendorOptionsRaw.List())
		getPasswordData = vendorOptions["get_password_data"].(bool)
	}

	return getPasswordData
}

func getServerPasswordData(ctx context.Context, computeClient *gophercloud.ServiceClient, serverID string, timeout time.Duration) (string, error) {
	log.Printf("[INFO] Wait for password for server %s", serverID)

	var passwordData string
	err := retry.RetryContext(ctx, timeout, func() *retry.RetryError {
		var err error
		passwordData, err = iservers.GetServerPassword(computeClient, serverID).ExtractPassword(nil)
		if err != nil {
			return retry.NonRetryableError(err)
		}

		if passwordData == "" {
			return retry.RetryableError(fmt.Errorf("password data is blank for server: %s. "+
				"Usually only Microsoft Windows images publish an initial password. "+
				"For Linux, remove `get_password_data` and use `key_pair` or `admin_pass` instead", serverID))
		}

		log.Printf("[INFO] Password data is read for server %s", serverID)
		return nil
	})
	if err != nil {
		return "", err
	}

	return passwordData, nil
}

func setAdminPassword(ctx context.Context, computeClient *gophercloud.ServiceClient, serverID, password string, timeout time.Duration) error {
	log.Printf("[INFO] Trying to set admin password for server %s", serverID)

	err := retry.RetryContext(ctx, timeout, func() *retry.RetryError {
		err := iservers.ChangeAdminPassword(computeClient, serverID, password).ExtractErr()
		if err != nil {
			return util.CheckForRetryableError(err)
		}

		log.Printf("[INFO] Admin password has been set for server %s", serverID)

		return nil
	})

	return err
}
