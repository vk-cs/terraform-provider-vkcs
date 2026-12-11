package compute

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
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

type fakeInstanceStorage struct {
	extendedTo map[string]int
	retypedTo  map[string]string
	calls      []string
	extendErr  error
	retypeErr  error
}

func (f *fakeInstanceStorage) AttachedVolumes(string) ([]blockDeviceVolume, error) {
	return nil, nil
}

func (f *fakeInstanceStorage) ExtendVolume(_ context.Context, volumeID string, newSize int, _ time.Duration) error {
	f.calls = append(f.calls, "extend")
	if f.extendErr != nil {
		return f.extendErr
	}
	if f.extendedTo == nil {
		f.extendedTo = make(map[string]int)
	}
	f.extendedTo[volumeID] = newSize

	return nil
}

func (f *fakeInstanceStorage) RetypeVolume(_ context.Context, volumeID, newVolumeType string, _ time.Duration) error {
	f.calls = append(f.calls, "retype")
	if f.retypeErr != nil {
		return f.retypeErr
	}
	if f.retypedTo == nil {
		f.retypedTo = make(map[string]string)
	}
	f.retypedTo[volumeID] = newVolumeType

	return nil
}

func TestApplyBlockDeviceVolumeUpdate(t *testing.T) {
	bootVolume := blockDeviceVolume{ID: "boot-volume", Size: 10, VolumeType: "ceph-ssd", ImageID: "image-1"}
	oldEntry := testBlockDeviceEntry("image", "image-1", "volume", 10, "ceph-ssd")

	tests := []struct {
		name          string
		volumes       []blockDeviceVolume
		newEntry      map[string]interface{}
		extendErr     error
		retypeErr     error
		wantCalls     []string
		wantExtendTo  int
		wantRetypeTo  string
		wantErrIs     error
		wantAnyErrMsg string
	}{
		{
			name:         "extend only",
			volumes:      []blockDeviceVolume{bootVolume},
			newEntry:     testBlockDeviceEntry("image", "image-1", "volume", 20, "ceph-ssd"),
			wantCalls:    []string{"extend"},
			wantExtendTo: 20,
		},
		{
			name:         "retype only",
			volumes:      []blockDeviceVolume{bootVolume},
			newEntry:     testBlockDeviceEntry("image", "image-1", "volume", 10, "high-iops"),
			wantCalls:    []string{"retype"},
			wantRetypeTo: "high-iops",
		},
		{
			name:         "extend then retype",
			volumes:      []blockDeviceVolume{bootVolume},
			newEntry:     testBlockDeviceEntry("image", "image-1", "volume", 20, "high-iops"),
			wantCalls:    []string{"extend", "retype"},
			wantExtendTo: 20,
			wantRetypeTo: "high-iops",
		},
		{
			name:      "size and type already applied",
			volumes:   []blockDeviceVolume{bootVolume},
			newEntry:  testBlockDeviceEntry("image", "image-1", "volume", 10, "ceph-ssd"),
			wantCalls: nil,
		},
		{
			name:      "no attached volumes",
			newEntry:  testBlockDeviceEntry("image", "image-1", "volume", 20, "ceph-ssd"),
			wantErrIs: errBlockDeviceVolumeUnsupported,
		},
		{
			name:      "volume is larger than requested",
			volumes:   []blockDeviceVolume{{ID: "boot-volume", Size: 30, VolumeType: "ceph-ssd", ImageID: "image-1"}},
			newEntry:  testBlockDeviceEntry("image", "image-1", "volume", 20, "ceph-ssd"),
			wantErrIs: errBlockDeviceVolumeShrink,
		},
		{
			name:          "extend fails",
			volumes:       []blockDeviceVolume{bootVolume},
			newEntry:      testBlockDeviceEntry("image", "image-1", "volume", 20, "high-iops"),
			extendErr:     errors.New("extend failed"),
			wantCalls:     []string{"extend"},
			wantAnyErrMsg: "extend failed",
		},
		{
			name:          "retype fails after extend",
			volumes:       []blockDeviceVolume{bootVolume},
			newEntry:      testBlockDeviceEntry("image", "image-1", "volume", 20, "high-iops"),
			retypeErr:     errors.New("retype failed"),
			wantCalls:     []string{"extend", "retype"},
			wantExtendTo:  20,
			wantAnyErrMsg: "retype failed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			api := &fakeInstanceStorage{
				extendErr: tt.extendErr,
				retypeErr: tt.retypeErr,
			}

			err := applyBlockDeviceVolumeUpdate(context.Background(), api, tt.volumes, oldEntry, tt.newEntry, time.Minute)

			switch {
			case tt.wantErrIs != nil:
				if !errors.Is(err, tt.wantErrIs) {
					t.Fatalf("expected error %v, got %v", tt.wantErrIs, err)
				}
			case tt.wantAnyErrMsg != "":
				if err == nil || err.Error() == "" {
					t.Fatalf("expected error containing %q, got nil", tt.wantAnyErrMsg)
				}
				if !strings.Contains(err.Error(), tt.wantAnyErrMsg) {
					t.Fatalf("expected error containing %q, got %q", tt.wantAnyErrMsg, err.Error())
				}
			case err != nil:
				t.Fatalf("unexpected error: %s", err)
			}

			if !reflect.DeepEqual(api.calls, tt.wantCalls) {
				t.Errorf("expected calls %v, got %v", tt.wantCalls, api.calls)
			}
			if tt.wantExtendTo != 0 && api.extendedTo["boot-volume"] != tt.wantExtendTo {
				t.Errorf("expected volume to be extended to %d, got %d", tt.wantExtendTo, api.extendedTo["boot-volume"])
			}
			if tt.wantRetypeTo != "" && api.retypedTo["boot-volume"] != tt.wantRetypeTo {
				t.Errorf("expected volume to be retyped to %q, got %q", tt.wantRetypeTo, api.retypedTo["boot-volume"])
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
