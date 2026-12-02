package compute

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gophercloud/gophercloud"
	"github.com/gophercloud/gophercloud/openstack/blockstorage/extensions/volumeactions"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/blockstorage"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/clients"
	ivolumeactions "github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/blockstorage/v3/volumeactions"
	ivolumes "github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/blockstorage/v3/volumes"
	iservers "github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/compute/v2/servers"
)

const (
	instanceVolumeResizeDelay      = 10 * time.Second
	instanceVolumeResizeMinTimeout = 3 * time.Second
)

var (
	// errBlockDeviceVolumeShrink is returned when a volume size is decreased,
	// which VK Cloud does not support.
	errBlockDeviceVolumeShrink = errors.New("shrinking a volume is not supported by VK Cloud")
	// errBlockDeviceVolumeUnsupported is returned when a block device change
	// cannot be mapped to an attached volume and applied in place.
	errBlockDeviceVolumeUnsupported = errors.New("block device change cannot be applied in place")
)

// instanceVolumePendingStatuses are the block storage volume statuses that
// indicate an operation is still running.
var instanceVolumePendingStatuses = []string{"creating", "extending", "retyping", "attaching"}

// instanceVolumeTargetStatuses are the block storage volume statuses that
// indicate an operation is finished.
var instanceVolumeTargetStatuses = []string{blockstorage.BSVolumeStatusActive, blockstorage.BSVolumeStatusInUse}

// blockDeviceVolume is the part of a block storage volume needed to update an
// instance block device.
type blockDeviceVolume struct {
	ID         string
	Size       int
	VolumeType string
	ImageID    string
}

// instanceStorageAPI abstracts block storage operations so that block device
// updates can be unit-tested.
type instanceStorageAPI interface {
	AttachedVolumes(serverID string) ([]blockDeviceVolume, error)
	ExtendVolume(ctx context.Context, volumeID string, newSize int, timeout time.Duration) error
	RetypeVolume(ctx context.Context, volumeID, newVolumeType string, timeout time.Duration) error
}

// instanceStorage implements instanceStorageAPI using VK Cloud APIs.
type instanceStorage struct {
	config clients.Config
	region string
}

func newInstanceStorage(config clients.Config, region string) *instanceStorage {
	return &instanceStorage{
		config: config,
		region: region,
	}
}

func (s *instanceStorage) AttachedVolumes(serverID string) ([]blockDeviceVolume, error) {
	computeClient, err := s.config.ComputeV2Client(s.region)
	if err != nil {
		return nil, fmt.Errorf("error creating VKCS compute client: %w", err)
	}

	server, err := iservers.Get(computeClient, serverID).Extract()
	if err != nil {
		return nil, fmt.Errorf("error getting VKCS instance %s: %w", serverID, err)
	}

	if len(server.AttachedVolumes) == 0 {
		return nil, nil
	}

	blockStorageClient, err := s.config.BlockStorageV3Client(s.region)
	if err != nil {
		return nil, fmt.Errorf("error creating VKCS block storage client: %w", err)
	}

	volumes := make([]blockDeviceVolume, 0, len(server.AttachedVolumes))
	for _, attached := range server.AttachedVolumes {
		volume, err := ivolumes.Get(blockStorageClient, attached.ID).Extract()
		if err != nil {
			return nil, fmt.Errorf("error getting volume %s: %w", attached.ID, err)
		}

		volumes = append(volumes, blockDeviceVolume{
			ID:         volume.ID,
			Size:       volume.Size,
			VolumeType: volume.VolumeType,
			ImageID:    volume.VolumeImageMetadata["image_id"],
		})
	}

	return volumes, nil
}

func (s *instanceStorage) ExtendVolume(ctx context.Context, volumeID string, newSize int, timeout time.Duration) error {
	client, err := s.config.BlockStorageV3Client(s.region)
	if err != nil {
		return fmt.Errorf("error creating VKCS block storage client: %w", err)
	}

	err = ivolumeactions.ExtendSize(client, volumeID, volumeactions.ExtendSizeOpts{NewSize: newSize}).ExtractErr()
	if err != nil {
		return fmt.Errorf("error extending volume %s to %d GB: %w", volumeID, newSize, err)
	}

	return waitForInstanceVolumeReady(ctx, client, volumeID, timeout)
}

func (s *instanceStorage) RetypeVolume(ctx context.Context, volumeID, newVolumeType string, timeout time.Duration) error {
	client, err := s.config.BlockStorageV3Client(s.region)
	if err != nil {
		return fmt.Errorf("error creating VKCS block storage client: %w", err)
	}

	opts := volumeactions.ChangeTypeOpts{
		NewType:         newVolumeType,
		MigrationPolicy: volumeactions.MigrationPolicyOnDemand,
	}
	err = ivolumeactions.ChangeType(client, volumeID, opts).ExtractErr()
	if err != nil {
		return fmt.Errorf("error changing type of volume %s to %q: %w", volumeID, newVolumeType, err)
	}

	return waitForInstanceVolumeReady(ctx, client, volumeID, timeout)
}

func waitForInstanceVolumeReady(
	ctx context.Context,
	client *gophercloud.ServiceClient,
	volumeID string,
	timeout time.Duration,
) error {
	stateConf := &retry.StateChangeConf{
		Pending:    instanceVolumePendingStatuses,
		Target:     instanceVolumeTargetStatuses,
		Refresh:    blockstorage.BlockStorageVolumeStateRefreshFunc(client, volumeID),
		Timeout:    timeout,
		Delay:      instanceVolumeResizeDelay,
		MinTimeout: instanceVolumeResizeMinTimeout,
	}

	_, err := stateConf.WaitForStateContext(ctx)
	if err != nil {
		return fmt.Errorf("error waiting for volume %s to become ready: %w", volumeID, err)
	}

	return nil
}

// blockDeviceForceNewChanged reports whether an argument of a block device that
// always creates a new instance was changed.
func blockDeviceForceNewChanged(oldEntry, newEntry map[string]interface{}) bool {
	for _, key := range [...]string{
		"source_type",
		"uuid",
		"destination_type",
		"boot_index",
		"delete_on_termination",
		"guest_format",
		"device_type",
		"disk_bus",
	} {
		if fmt.Sprint(oldEntry[key]) != fmt.Sprint(newEntry[key]) {
			return true
		}
	}

	return false
}

// blockDeviceVolumeUpdate describes in-place changes of a single block device.
type blockDeviceVolumeUpdate struct {
	ExtendTo int
	RetypeTo string
}

func (u blockDeviceVolumeUpdate) empty() bool {
	return u.ExtendTo == 0 && u.RetypeTo == ""
}

// planBlockDeviceVolumeUpdate returns in-place actions for a block device and
// whether they can be applied without recreating the instance.
//
// It is a pure function so that it can be unit-tested without cloud access.
func planBlockDeviceVolumeUpdate(
	oldEntry, newEntry map[string]interface{},
) (blockDeviceVolumeUpdate, bool, error) {
	var update blockDeviceVolumeUpdate

	oldSize, _ := oldEntry["volume_size"].(int)
	newSize, _ := newEntry["volume_size"].(int)
	oldType, _ := oldEntry["volume_type"].(string)
	newType, _ := newEntry["volume_type"].(string)

	if newSize != 0 && oldSize != 0 && newSize < oldSize {
		return update, false, fmt.Errorf("%w: %d -> %d GB", errBlockDeviceVolumeShrink, oldSize, newSize)
	}

	if newSize > oldSize {
		update.ExtendTo = newSize
	}
	if newType != "" && newType != oldType {
		update.RetypeTo = newType
	}

	if update.empty() {
		return update, true, nil
	}

	sourceType, _ := oldEntry["source_type"].(string)
	destinationType, _ := newEntry["destination_type"].(string)
	if destinationType == "" {
		destinationType, _ = oldEntry["destination_type"].(string)
	}

	// Ephemeral disks and volumes created from snapshots cannot be changed in
	// place. A volume managed as a separate resource is updated on its own
	// resource, so it never gets here.
	if destinationType == "local" || sourceType == "snapshot" || sourceType == "volume" {
		return update, false, nil
	}

	return update, true, nil
}

// resolveBlockDeviceVolume finds the attached volume that corresponds to a
// block device configuration entry.
//
// It is a pure function so that it can be unit-tested without cloud access.
func resolveBlockDeviceVolume(
	volumes []blockDeviceVolume,
	entry map[string]interface{},
) (*blockDeviceVolume, error) {
	sourceType, _ := entry["source_type"].(string)
	uuid, _ := entry["uuid"].(string)
	size, _ := entry["volume_size"].(int)

	candidates := make([]blockDeviceVolume, 0, 1)
	for _, volume := range volumes {
		switch sourceType {
		case "volume":
			if volume.ID == uuid {
				candidates = append(candidates, volume)
			}
		case "image":
			if volume.ImageID != "" && volume.ImageID == uuid {
				candidates = append(candidates, volume)
			}
		case "blank":
			if volume.ImageID == "" && volume.Size == size {
				candidates = append(candidates, volume)
			}
		default:
			return nil, fmt.Errorf("%w: unsupported source type %q", errBlockDeviceVolumeUnsupported, sourceType)
		}
	}

	switch len(candidates) {
	case 1:
		return &candidates[0], nil
	case 0:
		return nil, fmt.Errorf(
			"%w: no attached volume matches block device (source_type=%q, uuid=%q, size=%d GB)",
			errBlockDeviceVolumeUnsupported, sourceType, uuid, size,
		)
	default:
		return nil, fmt.Errorf(
			"%w: %d attached volumes match block device (source_type=%q, uuid=%q, size=%d GB)",
			errBlockDeviceVolumeUnsupported, len(candidates), sourceType, uuid, size,
		)
	}
}

// applyBlockDeviceVolumeUpdate extends and/or retypes the volume behind a block
// device. The actual volume size is read from the attached volume, so an
// instance that has been resized outside of terraform is handled as well.
func applyBlockDeviceVolumeUpdate(
	ctx context.Context,
	api instanceStorageAPI,
	volumes []blockDeviceVolume,
	oldEntry, newEntry map[string]interface{},
	timeout time.Duration,
) error {
	update, inPlace, err := planBlockDeviceVolumeUpdate(oldEntry, newEntry)
	if err != nil {
		return err
	}
	if update.empty() {
		return nil
	}
	if !inPlace {
		return fmt.Errorf("%w: unsupported block device configuration", errBlockDeviceVolumeUnsupported)
	}

	if len(volumes) == 0 {
		return fmt.Errorf(
			"%w: the instance has no attached volumes, unshelve it or wait for it to become active",
			errBlockDeviceVolumeUnsupported,
		)
	}

	volume, err := resolveBlockDeviceVolume(volumes, oldEntry)
	if err != nil {
		return err
	}

	if update.ExtendTo != 0 && update.ExtendTo != volume.Size {
		if update.ExtendTo < volume.Size {
			return fmt.Errorf("%w: %d -> %d GB", errBlockDeviceVolumeShrink, volume.Size, update.ExtendTo)
		}

		if err := api.ExtendVolume(ctx, volume.ID, update.ExtendTo, timeout); err != nil {
			return err
		}
		volume.Size = update.ExtendTo
	}

	if update.RetypeTo != "" && update.RetypeTo != volume.VolumeType {
		if err := api.RetypeVolume(ctx, volume.ID, update.RetypeTo, timeout); err != nil {
			return err
		}
	}

	return nil
}
