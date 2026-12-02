package compute

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// testInstanceState builds a state for an existing instance. network,
// flavor_name and availability_zone are set in both the state and the config on
// purpose: when they are missing, network.# is detected as a change and the diff
// always requires a new instance, which hides the block_device behaviour.
func testInstanceState(devices ...map[string]interface{}) *terraform.InstanceState {
	attributes := map[string]string{
		"id":                "server-1",
		"name":              "tfacc-instance",
		"flavor_name":       "Basic-1-2-20",
		"availability_zone": "ME1",
		"network.#":         "1",
		"network.0.uuid":    "network-1",
		"block_device.#":    strconv.Itoa(len(devices)),
	}
	for i, device := range devices {
		for key, value := range device {
			attributes[fmt.Sprintf("block_device.%d.%s", i, key)] = fmt.Sprintf("%v", value)
		}
	}

	return &terraform.InstanceState{
		ID:         "server-1",
		Attributes: attributes,
	}
}

// testInstanceConfig builds a configuration that matches testInstanceState except
// for the block devices under test.
func testInstanceConfig(devices ...map[string]interface{}) map[string]interface{} {
	blockDevices := make([]interface{}, len(devices))
	for i, device := range devices {
		blockDevices[i] = device
	}

	return map[string]interface{}{
		"name":              "tfacc-instance",
		"flavor_name":       "Basic-1-2-20",
		"availability_zone": "ME1",
		"network": []interface{}{
			map[string]interface{}{"uuid": "network-1"},
		},
		"block_device": blockDevices,
	}
}

func diffComputeInstance(
	t *testing.T,
	state *terraform.InstanceState,
	config map[string]interface{},
) (*terraform.InstanceDiff, error) {
	t.Helper()

	resource := ResourceComputeInstance()

	return resource.Diff(context.Background(), state, terraform.NewResourceConfigRaw(config), nil)
}

func TestCustomizeDiffBlockDeviceVolume(t *testing.T) {
	tests := []struct {
		name           string
		state          []map[string]interface{}
		config         []map[string]interface{}
		wantErr        string
		wantNew        []string
		wantNoForceNew []string
		wantAbsent     []string
	}{
		{
			name:           "extend boot volume without recreation",
			state:          []map[string]interface{}{testBlockDeviceEntry("image", "image-1", "volume", 10, "ceph-ssd")},
			config:         []map[string]interface{}{testBlockDeviceEntry("image", "image-1", "volume", 20, "ceph-ssd")},
			wantNoForceNew: []string{"block_device.0.volume_size"},
		},
		{
			name:           "retype boot volume without recreation",
			state:          []map[string]interface{}{testBlockDeviceEntry("image", "image-1", "volume", 10, "ceph-ssd")},
			config:         []map[string]interface{}{testBlockDeviceEntry("image", "image-1", "volume", 10, "high-iops")},
			wantNoForceNew: []string{"block_device.0.volume_type"},
		},
		{
			name:    "shrink boot volume is rejected",
			state:   []map[string]interface{}{testBlockDeviceEntry("image", "image-1", "volume", 20, "ceph-ssd")},
			config:  []map[string]interface{}{testBlockDeviceEntry("image", "image-1", "volume", 10, "ceph-ssd")},
			wantErr: "shrinking a volume is not supported",
		},
		{
			name:    "ephemeral disk requires recreation",
			state:   []map[string]interface{}{testBlockDeviceEntry("image", "image-1", "local", 10, "ceph-ssd")},
			config:  []map[string]interface{}{testBlockDeviceEntry("image", "image-1", "local", 20, "ceph-ssd")},
			wantNew: []string{"block_device.0.volume_size"},
		},
		{
			name:    "volume from snapshot requires recreation",
			state:   []map[string]interface{}{testBlockDeviceEntry("snapshot", "snapshot-1", "volume", 10, "ceph-ssd")},
			config:  []map[string]interface{}{testBlockDeviceEntry("snapshot", "snapshot-1", "volume", 20, "ceph-ssd")},
			wantNew: []string{"block_device.0.volume_size"},
		},
		{
			name:       "volume created separately ignores size",
			state:      []map[string]interface{}{testBlockDeviceEntry("volume", "volume-1", "volume", 10, "ceph-ssd")},
			config:     []map[string]interface{}{testBlockDeviceEntry("volume", "volume-1", "volume", 20, "ceph-ssd")},
			wantAbsent: []string{"block_device.0.volume_size"},
		},
		{
			name:       "volume created separately ignores type",
			state:      []map[string]interface{}{testBlockDeviceEntry("volume", "volume-1", "volume", 10, "ceph-ssd")},
			config:     []map[string]interface{}{testBlockDeviceEntry("volume", "volume-1", "volume", 10, "high-iops")},
			wantAbsent: []string{"block_device.0.volume_type"},
		},
		{
			name: "ambiguous blank disks require recreation",
			state: []map[string]interface{}{
				testBlockDeviceEntry("blank", "", "volume", 10, "ceph-ssd"),
				testBlockDeviceEntry("blank", "", "volume", 10, "ceph-ssd"),
			},
			config: []map[string]interface{}{
				testBlockDeviceEntry("blank", "", "volume", 20, "ceph-ssd"),
				testBlockDeviceEntry("blank", "", "volume", 10, "ceph-ssd"),
			},
			wantNew: []string{"block_device.0.volume_size"},
		},
		{
			name: "unambiguous blank disk is extended in place",
			state: []map[string]interface{}{
				testBlockDeviceEntry("image", "image-1", "volume", 10, "ceph-ssd"),
				testBlockDeviceEntry("blank", "", "volume", 5, "ceph-ssd"),
			},
			config: []map[string]interface{}{
				testBlockDeviceEntry("image", "image-1", "volume", 10, "ceph-ssd"),
				testBlockDeviceEntry("blank", "", "volume", 15, "ceph-ssd"),
			},
			wantNoForceNew: []string{"block_device.1.volume_size"},
		},
		{
			name:       "removed volume_size keeps the current size",
			state:      []map[string]interface{}{testBlockDeviceEntry("image", "image-1", "volume", 10, "ceph-ssd")},
			config:     []map[string]interface{}{withoutVolumeSize(testBlockDeviceEntry("image", "image-1", "volume", 0, "ceph-ssd"))},
			wantAbsent: []string{"block_device.0.volume_size"},
		},
		{
			name:    "changed image with smaller volume requires recreation",
			state:   []map[string]interface{}{testBlockDeviceEntry("image", "image-1", "volume", 10, "ceph-ssd")},
			config:  []map[string]interface{}{testBlockDeviceEntry("image", "image-2", "volume", 5, "ceph-ssd")},
			wantNew: []string{"block_device.0.uuid"},
		},
		{
			name:    "changed image requires recreation",
			state:   []map[string]interface{}{testBlockDeviceEntry("image", "image-1", "volume", 10, "ceph-ssd")},
			config:  []map[string]interface{}{testBlockDeviceEntry("image", "image-2", "volume", 10, "ceph-ssd")},
			wantNew: []string{"block_device.0.uuid"},
		},
		{
			name:    "added block device requires recreation",
			state:   []map[string]interface{}{testBlockDeviceEntry("image", "image-1", "volume", 10, "ceph-ssd")},
			config:  []map[string]interface{}{testBlockDeviceEntry("image", "image-1", "volume", 10, "ceph-ssd"), testBlockDeviceEntry("blank", "", "volume", 5, "ceph-ssd")},
			wantNew: []string{"block_device.1.source_type"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			diff, err := diffComputeInstance(t, testInstanceState(tt.state...), testInstanceConfig(tt.config...))

			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected error containing %q, got %v", tt.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}

			for _, key := range tt.wantNew {
				attribute, ok := diff.Attributes[key]
				if !ok {
					t.Fatalf("expected %s to be in the diff", key)
				}
				if !attribute.RequiresNew {
					t.Errorf("expected %s to require a new instance", key)
				}
			}

			for _, key := range tt.wantNoForceNew {
				attribute, ok := diff.Attributes[key]
				if !ok {
					t.Errorf("expected %s to be in the diff", key)
					continue
				}
				if attribute.RequiresNew {
					t.Errorf("expected %s to not require a new instance", key)
				}
			}

			for _, key := range tt.wantAbsent {
				if _, ok := diff.Attributes[key]; ok {
					t.Errorf("expected %s to be absent from the diff", key)
				}
			}
		})
	}
}

func withoutVolumeSize(entry map[string]interface{}) map[string]interface{} {
	delete(entry, "volume_size")

	return entry
}
