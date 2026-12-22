package compute_test

import (
	"fmt"
	"testing"

	"github.com/gophercloud/gophercloud/openstack/compute/v2/servers"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/acctest"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/clients"
	ivolumes "github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/blockstorage/v3/volumes"
	iservers "github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/compute/v2/servers"
)

// testAccCheckComputeInstanceVolume checks the actual size and type of the
// attached volume with the given boot flag.
func testAccCheckComputeInstanceVolume(
	resourceName string,
	bootable bool,
	wantSize int,
	wantType string,
) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("not found: %s", resourceName)
		}

		config := acctest.AccTestProvider.Meta().(clients.Config)

		computeClient, err := config.ComputeV2Client(acctest.OsRegionName)
		if err != nil {
			return err
		}

		server, err := iservers.Get(computeClient, rs.Primary.ID).Extract()
		if err != nil {
			return err
		}

		blockStorageClient, err := config.BlockStorageV3Client(acctest.OsRegionName)
		if err != nil {
			return err
		}

		found := 0
		for _, attached := range server.AttachedVolumes {
			volume, err := ivolumes.Get(blockStorageClient, attached.ID).Extract()
			if err != nil {
				return err
			}

			if (volume.Bootable == "true") != bootable {
				continue
			}
			found++

			if volume.Size != wantSize {
				return fmt.Errorf(
					"expected volume %s to have size %d GB, got %d GB",
					volume.ID, wantSize, volume.Size,
				)
			}
			if wantType != "" && volume.VolumeType != wantType {
				return fmt.Errorf(
					"expected volume %s to have type %q, got %q",
					volume.ID, wantType, volume.VolumeType,
				)
			}
		}

		switch found {
		case 0:
			return fmt.Errorf("no volume with bootable=%t found for instance %s", bootable, rs.Primary.ID)
		case 1:
			return nil
		default:
			return fmt.Errorf("%d volumes with bootable=%t found for instance %s", found, bootable, rs.Primary.ID)
		}
	}
}

func TestAccComputeInstance_bootVolumeResize(t *testing.T) {
	resourceName := "vkcs_compute_instance.instance_1"
	var instance servers.Server
	var instanceID string

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { acctest.AccTestPreCheck(t) },
		ProviderFactories: acctest.AccTestProviders,
		CheckDestroy:      testAccCheckComputeInstanceDestroy,
		Steps: []resource.TestStep{
			{
				Config: acctest.AccTestRenderConfig(testAccComputeInstanceResizeBase, map[string]string{
					"VolumeSize": "10",
				}),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckComputeInstanceExists(resourceName, &instance),
					testAccCheckComputeInstanceIDNotChanged(resourceName, &instanceID),
					testAccCheckComputeInstanceVolume(resourceName, true, 10, acctest.OsVolumeType),
				),
			},
			{
				Config: acctest.AccTestRenderConfig(testAccComputeInstanceResizeBase, map[string]string{
					"VolumeSize": "20",
				}),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckComputeInstanceIDNotChanged(resourceName, &instanceID),
					testAccCheckComputeInstanceVolume(resourceName, true, 20, acctest.OsVolumeType),
				),
			},
			{
				Config: acctest.AccTestRenderConfig(testAccComputeInstanceResizeBase, map[string]string{
					"VolumeSize": "20",
				}),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccComputeInstance_bootVolumeResizeAndRetype(t *testing.T) {
	if acctest.OsNewVolumeType == "" {
		t.Skip("OS_NEW_VOLUME_TYPE must be set for the boot volume resize and retype test")
	}

	resourceName := "vkcs_compute_instance.instance_1"
	var instance servers.Server
	var instanceID string

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { acctest.AccTestPreCheck(t) },
		ProviderFactories: acctest.AccTestProviders,
		CheckDestroy:      testAccCheckComputeInstanceDestroy,
		Steps: []resource.TestStep{
			{
				Config: acctest.AccTestRenderConfig(testAccComputeInstanceResizeBase, map[string]string{
					"VolumeSize": "10",
				}),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckComputeInstanceExists(resourceName, &instance),
					testAccCheckComputeInstanceIDNotChanged(resourceName, &instanceID),
					testAccCheckComputeInstanceVolume(resourceName, true, 10, acctest.OsVolumeType),
				),
			},
			{
				Config: acctest.AccTestRenderConfig(testAccComputeInstanceResizeBase, map[string]string{
					"VolumeSize": "20",
					"VolumeType": acctest.OsNewVolumeType,
				}),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckComputeInstanceIDNotChanged(resourceName, &instanceID),
					testAccCheckComputeInstanceVolume(resourceName, true, 20, acctest.OsNewVolumeType),
				),
			},
			{
				Config: acctest.AccTestRenderConfig(testAccComputeInstanceResizeBase, map[string]string{
					"VolumeSize": "20",
					"VolumeType": acctest.OsNewVolumeType,
				}),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccComputeInstance_bootVolumeMultiDevice(t *testing.T) {
	resourceName := "vkcs_compute_instance.instance_1"
	var instance servers.Server
	var instanceID string

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { acctest.AccTestPreCheck(t) },
		ProviderFactories: acctest.AccTestProviders,
		CheckDestroy:      testAccCheckComputeInstanceDestroy,
		Steps: []resource.TestStep{
			{
				Config: acctest.AccTestRenderConfig(testAccComputeInstanceBootVolumeMultiDevice, map[string]string{
					"DataVolumeSize": "10",
				}),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckComputeInstanceExists(resourceName, &instance),
					testAccCheckComputeInstanceIDNotChanged(resourceName, &instanceID),
					testAccCheckComputeInstanceVolume(resourceName, true, 10, acctest.OsVolumeType),
					testAccCheckComputeInstanceVolume(resourceName, false, 10, acctest.OsVolumeType),
				),
			},
			{
				Config: acctest.AccTestRenderConfig(testAccComputeInstanceBootVolumeMultiDevice, map[string]string{
					"DataVolumeSize": "20",
				}),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckComputeInstanceIDNotChanged(resourceName, &instanceID),
					testAccCheckComputeInstanceVolume(resourceName, true, 10, acctest.OsVolumeType),
					testAccCheckComputeInstanceVolume(resourceName, false, 20, acctest.OsVolumeType),
				),
			},
		},
	})
}

func TestAccComputeInstance_bootVolumeFromVolume(t *testing.T) {
	resourceName := "vkcs_compute_instance.instance_1"
	var instance servers.Server
	var instanceID string

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { acctest.AccTestPreCheck(t) },
		ProviderFactories: acctest.AccTestProviders,
		CheckDestroy:      testAccCheckComputeInstanceDestroy,
		Steps: []resource.TestStep{
			{
				Config: acctest.AccTestRenderConfig(testAccComputeInstanceBootVolumeFromVolume, map[string]string{
					"VolumeSize": "10",
				}),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckComputeInstanceExists(resourceName, &instance),
					testAccCheckComputeInstanceIDNotChanged(resourceName, &instanceID),
					testAccCheckComputeInstanceVolume(resourceName, true, 10, acctest.OsVolumeType),
				),
			},
			{
				Config: acctest.AccTestRenderConfig(testAccComputeInstanceBootVolumeFromVolume, map[string]string{
					"VolumeSize": "20",
				}),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckComputeInstanceIDNotChanged(resourceName, &instanceID),
					testAccCheckComputeInstanceVolume(resourceName, true, 20, acctest.OsVolumeType),
				),
			},
		},
	})
}

const testAccComputeInstanceBootVolumeMultiDevice = `
{{.BaseNetwork}}
{{.BaseImage}}
{{.BaseSecurityGroup}}

resource "vkcs_compute_instance" "instance_1" {
  depends_on = [vkcs_networking_router_interface.base]
  name = "instance-boot-volume"
  availability_zone = "{{.AvailabilityZone}}"
  security_group_ids = [data.vkcs_networking_secgroup.default_secgroup.id]
  block_device {
    source_type = "image"
    uuid = data.vkcs_images_image.base.id
    destination_type = "volume"
    volume_size = 10
    volume_type = "{{.VolumeType}}"
    boot_index = 0
    delete_on_termination = true
  }
  block_device {
    source_type = "blank"
    destination_type = "volume"
    volume_size = {{.DataVolumeSize}}
    volume_type = "{{.VolumeType}}"
    boot_index = -1
    delete_on_termination = true
  }
  network {
    uuid = vkcs_networking_network.base.id
  }
  flavor_name = "{{.FlavorName}}"
}
`

// The boot volume is managed by vkcs_blockstorage_volume, so it cannot reuse
// testAccComputeInstanceBootFromVolumeVolume which deletes the volume together
// with the instance.
const testAccComputeInstanceBootVolumeFromVolume = `
{{.BaseNetwork}}
{{.BaseImage}}
{{.BaseSecurityGroup}}

resource "vkcs_blockstorage_volume" "vol_1" {
  name = "vol_1"
  size = {{.VolumeSize}}
  image_id = data.vkcs_images_image.base.id
  availability_zone = "{{.AvailabilityZone}}"
  volume_type = "{{.VolumeType}}"
}

resource "vkcs_compute_instance" "instance_1" {
  depends_on = [vkcs_networking_router_interface.base]
  name = "instance-boot-volume"
  availability_zone = "{{.AvailabilityZone}}"
  security_group_ids = [data.vkcs_networking_secgroup.default_secgroup.id]
  block_device {
    uuid = vkcs_blockstorage_volume.vol_1.id
    source_type = "volume"
    boot_index = 0
    destination_type = "volume"
  }
  network {
    uuid = vkcs_networking_network.base.id
  }
  flavor_name = "{{.FlavorName}}"
}
`
