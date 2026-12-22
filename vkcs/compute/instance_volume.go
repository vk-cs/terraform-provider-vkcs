package compute

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gophercloud/gophercloud"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/blockstorage"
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
