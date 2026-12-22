package compute

import (
	"errors"
	"testing"
)

func testBlockDeviceEntry(
	sourceType, uuid, destinationType string,
	size int,
	volumeType string,
) map[string]interface{} {
	return map[string]interface{}{
		"source_type":           sourceType,
		"uuid":                  uuid,
		"destination_type":      destinationType,
		"volume_size":           size,
		"volume_type":           volumeType,
		"boot_index":            0,
		"delete_on_termination": true,
	}
}

func TestPlanBlockDeviceVolumeUpdate(t *testing.T) {
	tests := []struct {
		name        string
		oldEntry    map[string]interface{}
		newEntry    map[string]interface{}
		want        blockDeviceVolumeUpdate
		wantInPlace bool
		wantErr     error
	}{
		{
			name:        "extend volume",
			oldEntry:    testBlockDeviceEntry("image", "image-1", "volume", 10, "ceph-ssd"),
			newEntry:    testBlockDeviceEntry("image", "image-1", "volume", 20, "ceph-ssd"),
			want:        blockDeviceVolumeUpdate{ExtendTo: 20},
			wantInPlace: true,
		},
		{
			name:        "retype volume",
			oldEntry:    testBlockDeviceEntry("image", "image-1", "volume", 10, "ceph-ssd"),
			newEntry:    testBlockDeviceEntry("image", "image-1", "volume", 10, "high-iops"),
			want:        blockDeviceVolumeUpdate{RetypeTo: "high-iops"},
			wantInPlace: true,
		},
		{
			name:        "extend and retype volume",
			oldEntry:    testBlockDeviceEntry("image", "image-1", "volume", 10, "ceph-ssd"),
			newEntry:    testBlockDeviceEntry("image", "image-1", "volume", 20, "high-iops"),
			want:        blockDeviceVolumeUpdate{ExtendTo: 20, RetypeTo: "high-iops"},
			wantInPlace: true,
		},
		{
			name:        "no changes",
			oldEntry:    testBlockDeviceEntry("image", "image-1", "volume", 10, "ceph-ssd"),
			newEntry:    testBlockDeviceEntry("image", "image-1", "volume", 10, "ceph-ssd"),
			wantInPlace: true,
		},
		{
			name:        "volume_size removed from configuration",
			oldEntry:    testBlockDeviceEntry("image", "image-1", "volume", 10, "ceph-ssd"),
			newEntry:    testBlockDeviceEntry("image", "image-1", "volume", 0, "ceph-ssd"),
			wantInPlace: true,
		},
		{
			name:     "shrink volume",
			oldEntry: testBlockDeviceEntry("image", "image-1", "volume", 20, "ceph-ssd"),
			newEntry: testBlockDeviceEntry("image", "image-1", "volume", 10, "ceph-ssd"),
			wantErr:  errBlockDeviceVolumeShrink,
		},
		{
			name:        "ephemeral disk",
			oldEntry:    testBlockDeviceEntry("image", "image-1", "local", 10, "ceph-ssd"),
			newEntry:    testBlockDeviceEntry("image", "image-1", "local", 20, "ceph-ssd"),
			want:        blockDeviceVolumeUpdate{ExtendTo: 20},
			wantInPlace: false,
		},
		{
			name:        "volume from snapshot",
			oldEntry:    testBlockDeviceEntry("snapshot", "snapshot-1", "volume", 10, "ceph-ssd"),
			newEntry:    testBlockDeviceEntry("snapshot", "snapshot-1", "volume", 20, "ceph-ssd"),
			want:        blockDeviceVolumeUpdate{ExtendTo: 20},
			wantInPlace: false,
		},
		{
			name:        "volume created separately",
			oldEntry:    testBlockDeviceEntry("volume", "volume-1", "volume", 10, "ceph-ssd"),
			newEntry:    testBlockDeviceEntry("volume", "volume-1", "volume", 20, "ceph-ssd"),
			want:        blockDeviceVolumeUpdate{ExtendTo: 20},
			wantInPlace: false,
		},
		{
			name:        "blank disk without known previous size",
			oldEntry:    testBlockDeviceEntry("blank", "", "volume", 0, "ceph-ssd"),
			newEntry:    testBlockDeviceEntry("blank", "", "volume", 20, "ceph-ssd"),
			want:        blockDeviceVolumeUpdate{ExtendTo: 20},
			wantInPlace: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, inPlace, err := planBlockDeviceVolumeUpdate(tt.oldEntry, tt.newEntry)

			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("expected error %v, got %v", tt.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			if got != tt.want {
				t.Errorf("expected update %+v, got %+v", tt.want, got)
			}
			if inPlace != tt.wantInPlace {
				t.Errorf("expected inPlace %t, got %t", tt.wantInPlace, inPlace)
			}
		})
	}
}

func TestResolveBlockDeviceVolume(t *testing.T) {
	volumes := []blockDeviceVolume{
		{ID: "boot-volume", Size: 10, VolumeType: "ceph-ssd", ImageID: "image-1"},
		{ID: "data-volume", Size: 20, VolumeType: "ceph-ssd"},
	}

	tests := []struct {
		name      string
		volumes   []blockDeviceVolume
		entry     map[string]interface{}
		wantID    string
		wantErrIs error
	}{
		{
			name:    "boot volume by image",
			volumes: volumes,
			entry:   testBlockDeviceEntry("image", "image-1", "volume", 10, "ceph-ssd"),
			wantID:  "boot-volume",
		},
		{
			name:      "unknown image",
			volumes:   volumes,
			entry:     testBlockDeviceEntry("image", "image-2", "volume", 10, "ceph-ssd"),
			wantErrIs: errBlockDeviceVolumeUnsupported,
		},
		{
			name: "ambiguous image",
			volumes: []blockDeviceVolume{
				{ID: "boot-volume-1", Size: 10, ImageID: "image-1"},
				{ID: "boot-volume-2", Size: 10, ImageID: "image-1"},
			},
			entry:     testBlockDeviceEntry("image", "image-1", "volume", 10, "ceph-ssd"),
			wantErrIs: errBlockDeviceVolumeUnsupported,
		},
		{
			name:    "blank disk by size",
			volumes: volumes,
			entry:   testBlockDeviceEntry("blank", "", "volume", 20, "ceph-ssd"),
			wantID:  "data-volume",
		},
		{
			name:      "blank disk with ambiguous size",
			volumes:   volumes,
			entry:     testBlockDeviceEntry("blank", "", "volume", 10, "ceph-ssd"),
			wantErrIs: errBlockDeviceVolumeUnsupported,
		},
		{
			name:      "blank disk with unknown size",
			volumes:   volumes,
			entry:     testBlockDeviceEntry("blank", "", "volume", 30, "ceph-ssd"),
			wantErrIs: errBlockDeviceVolumeUnsupported,
		},
		{
			name:    "volume by id",
			volumes: volumes,
			entry:   testBlockDeviceEntry("volume", "data-volume", "volume", 20, "ceph-ssd"),
			wantID:  "data-volume",
		},
		{
			name:      "no attached volumes",
			entry:     testBlockDeviceEntry("image", "image-1", "volume", 10, "ceph-ssd"),
			wantErrIs: errBlockDeviceVolumeUnsupported,
		},
		{
			name:      "unsupported source type",
			volumes:   volumes,
			entry:     testBlockDeviceEntry("local", "image-1", "volume", 10, "ceph-ssd"),
			wantErrIs: errBlockDeviceVolumeUnsupported,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			volume, err := resolveBlockDeviceVolume(tt.volumes, tt.entry)

			if tt.wantErrIs != nil {
				if !errors.Is(err, tt.wantErrIs) {
					t.Fatalf("expected error %v, got %v", tt.wantErrIs, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			if volume.ID != tt.wantID {
				t.Errorf("expected volume %q, got %q", tt.wantID, volume.ID)
			}
		})
	}
}

func TestBlockDeviceForceNewChanged(t *testing.T) {
	entry := func() map[string]interface{} {
		return testBlockDeviceEntry("image", "image-1", "volume", 10, "ceph-ssd")
	}

	tests := []struct {
		name   string
		modify func(entry map[string]interface{})
		want   bool
	}{
		{
			name:   "no changes",
			modify: func(map[string]interface{}) {},
			want:   false,
		},
		{
			name:   "volume size changed",
			modify: func(e map[string]interface{}) { e["volume_size"] = 20 },
			want:   false,
		},
		{
			name:   "volume type changed",
			modify: func(e map[string]interface{}) { e["volume_type"] = "high-iops" },
			want:   false,
		},
		{
			name:   "image changed",
			modify: func(e map[string]interface{}) { e["uuid"] = "image-2" },
			want:   true,
		},
		{
			name:   "source type changed",
			modify: func(e map[string]interface{}) { e["source_type"] = "snapshot" },
			want:   true,
		},
		{
			name:   "destination type changed",
			modify: func(e map[string]interface{}) { e["destination_type"] = "local" },
			want:   true,
		},
		{
			name:   "boot index changed",
			modify: func(e map[string]interface{}) { e["boot_index"] = -1 },
			want:   true,
		},
		{
			name:   "delete on termination changed",
			modify: func(e map[string]interface{}) { e["delete_on_termination"] = false },
			want:   true,
		},
		{
			name:   "disk bus changed",
			modify: func(e map[string]interface{}) { e["disk_bus"] = "scsi" },
			want:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			oldEntry := entry()
			newEntry := entry()
			tt.modify(newEntry)

			if got := blockDeviceForceNewChanged(oldEntry, newEntry); got != tt.want {
				t.Errorf("expected %t, got %t", tt.want, got)
			}
		})
	}
}
