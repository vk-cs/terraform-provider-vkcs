package compute_test

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gophercloud/gophercloud"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	acctest_helper "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/acctest"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/clients"
	backupcheckpoints "github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/backup/v1/checkpoints"
	backupproviders "github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/backup/v1/providers"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/util/errutil"
)

func TestAccComputeInstance_checkpointRestore_big(t *testing.T) {
	suffix := acctest_helper.RandStringFromCharSet(5, acctest_helper.CharSetAlphaNum)
	sourceName := "tfacc-checkpoint-source-" + suffix
	planName := "tfacc-checkpoint-plan-" + suffix
	restoredName := "tfacc-checkpoint-restore-" + suffix
	keyPairName := "tfacc-restore-key-" + suffix
	fixtureConfig := acctest.AccTestRenderConfig(testAccComputeInstanceCheckpointFixture, map[string]string{
		"SourceName": sourceName,
		"PlanName":   planName,
	})
	restorePrerequisitesConfig := acctest.AccTestRenderConfig(
		testAccComputeInstanceCheckpointRestorePrerequisites,
		map[string]string{
			"TestAccComputeInstanceCheckpointFixture": fixtureConfig,
			"KeyPairName": keyPairName,
			"PublicKey":   testAccComputeInstanceRestorePublicKey,
		},
	)
	config := acctest.AccTestRenderConfig(testAccComputeInstanceCheckpointRestore, map[string]string{
		"TestAccComputeInstanceCheckpointRestorePrerequisites": restorePrerequisitesConfig,
		"RestoredName": restoredName,
	})
	var firstRestoredInstanceID string
	var firstRestoreID string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.AccTestPreCheck(t) },
		ProtoV6ProviderFactories: acctest.AccTestProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckComputeInstanceDestroy,
		Steps: []resource.TestStep{
			{
				Config: fixtureConfig,
				Check:  testAccCreateAndWaitForNovaBackupCheckpoint(t, 20*time.Minute),
			},

			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("vkcs_compute_instance.restored", "name", restoredName),
					resource.TestCheckResourceAttrSet("vkcs_compute_instance.restored", "id"),
					resource.TestCheckResourceAttrSet("vkcs_compute_instance.restored", "restore_id"),
					resource.TestCheckResourceAttrSet("data.vkcs_backup_restore.status", "id"),
					testAccCheckRestoredInstanceIsDistinctFromSource("vkcs_compute_instance.checkpoint_source"),
					testAccCheckBackupRestoreStatusHasEntries,
					testAccRecordRestoredInstanceIDs(&firstRestoredInstanceID, &firstRestoreID),
				),
			},

			{
				Config: restorePrerequisitesConfig,
			},

			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("vkcs_compute_instance.restored", "name", restoredName),
					resource.TestCheckResourceAttrSet("vkcs_compute_instance.restored", "id"),
					resource.TestCheckResourceAttrSet("vkcs_compute_instance.restored", "restore_id"),
					resource.TestCheckResourceAttrSet("data.vkcs_backup_restore.status", "id"),
					testAccCheckRestoredInstanceIsDistinctFromSource("vkcs_compute_instance.checkpoint_source"),
					testAccCheckBackupRestoreStatusHasEntries,
					testAccCheckRestoredInstanceWasRecreated(&firstRestoredInstanceID, &firstRestoreID),
				),
			},
		},
	})
}

const testAccComputeInstanceCheckpointRestorePrerequisites = `
{{.TestAccComputeInstanceCheckpointFixture}}

resource "vkcs_compute_keypair" "restore_fixture" {
  name       = "{{.KeyPairName}}"
  public_key = "{{.PublicKey}}"
}
`

// A known-good public key: the Nova keypair API does not accept ed25519 fingerprints.
const testAccComputeInstanceRestorePublicKey = "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABAQDAjpC1hwiOCCmKEWxJ4qzTTsJbKzndLo1BCz5PcwtUnflmU+gHJtWMZKpuEGVi29h0A/+ydKek1O18k10Ff+4tyFjiHDQAT9+OfgWf7+b1yK+qDip3X1C0UPMbwHlTfSGWLGZquwhvEFx9k3h/M+VtMvwR1lJ9LUyTAImnNjWG7TAIPmui30HvM2UiFEmqkr4ijq45MyX2+fLIePLRIFuu1p4whjHAQYufqyno3BS48icQb4p6iVEZPo4AE2o9oIyQvj2mx4dk5Y8CgSETOZTYDOR3rU2fZTRDRgPJDH9FWvQjF5tA0p3d9CoWWd2s6GKKbfoUIi8R/Db1BSPJwkqB jrp-hp-pc"

const testAccComputeInstanceCheckpointRestore = `
{{.TestAccComputeInstanceCheckpointRestorePrerequisites}}

data "vkcs_backup_checkpoints" "source" {
  plan_id = vkcs_backup_plan.checkpoint_source.id
}

locals {
  nova_checkpoint_ids = flatten([
    for protected_resource in data.vkcs_backup_checkpoints.source.resources : [
      for backup in protected_resource.backups : backup.checkpoint_id
      if backup.status == "available"
    ] if protected_resource.resource_type == "OS::Nova::Server"
  ])
}

resource "vkcs_compute_instance" "restored" {
  name               = "{{.RestoredName}}"
  checkpoint_id      = one(local.nova_checkpoint_ids)
  source_resource_id = vkcs_compute_instance.checkpoint_source.id
  key_pair           = vkcs_compute_keypair.restore_fixture.name

  network {
    uuid = vkcs_networking_network.base.id
  }
}

data "vkcs_backup_restore" "status" {
  restore_id = vkcs_compute_instance.restored.restore_id
}
`

const testAccComputeInstanceCheckpointFixture = `
{{.BaseNetwork}}
{{.BaseImage}}
{{.BaseFlavor}}
{{.BaseSecurityGroup}}

resource "vkcs_compute_instance" "checkpoint_source" {
  depends_on         = [vkcs_networking_router_interface.base]
  name               = "{{.SourceName}}"
  availability_zone = "{{.AvailabilityZone}}"
  security_group_ids = [data.vkcs_networking_secgroup.default_secgroup.id]
  flavor_id          = data.vkcs_compute_flavor.base.id

  # A Nova backup needs a bootable Cinder volume; an image-backed local disk
  # produces a checkpoint without volume resources and cannot be restored.
  block_device {
    source_type           = "image"
    uuid                  = data.vkcs_images_image.base.id
    destination_type      = "volume"
    volume_size           = 10
    volume_type           = "{{.VolumeType}}"
    boot_index            = 0
    delete_on_termination = true
  }

  network {
    uuid = vkcs_networking_network.base.id
  }
}

resource "vkcs_backup_plan" "checkpoint_source" {
  name               = "{{.PlanName}}"
  provider_name      = "cloud_servers"
  schedule = {
    every_hours = 24
  }
  full_retention = {
    max_full_backup = 2
  }
  incremental_backup = false
  instance_ids       = [vkcs_compute_instance.checkpoint_source.id]
}
`

func testAccCreateAndWaitForNovaBackupCheckpoint(t *testing.T, timeout time.Duration) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		plan, ok := state.RootModule().Resources["vkcs_backup_plan.checkpoint_source"]
		if !ok || plan.Primary == nil || plan.Primary.ID == "" {
			return fmt.Errorf("checkpoint source backup plan was not found in state")
		}
		source, ok := state.RootModule().Resources["vkcs_compute_instance.checkpoint_source"]
		if !ok || source.Primary == nil || source.Primary.ID == "" {
			return fmt.Errorf("checkpoint source VM was not found in state")
		}

		config, err := (&clients.ConfigOpts{}).LoadAndValidate()
		if err != nil {
			return fmt.Errorf("load acceptance provider config: %w", err)
		}
		backupClient, err := config.BackupV1Client(config.GetRegion(), config.GetProjectID())
		if err != nil {
			return fmt.Errorf("create acceptance backup client: %w", err)
		}
		providerID, err := testAccNovaBackupProviderID(backupClient)
		if err != nil {
			return err
		}

		created, err := backupcheckpoints.CreateForPlan(backupClient, providerID, &backupcheckpoints.PlanCheckpointCreate{
			PlanCheckpoints: &backupcheckpoints.PlanCheckpointCreateOpts{PlanID: plan.Primary.ID},
		}).Extract()
		if err != nil {
			return fmt.Errorf("start on-demand checkpoint for plan %q: %w", plan.Primary.ID, err)
		}
		if len(created.Checkpoints) == 0 {
			return fmt.Errorf("on-demand checkpoint API returned no checkpoints for plan %q", plan.Primary.ID)
		}
		checkpointIDs := testAccCreatedCheckpointIDs(created.Checkpoints)
		if len(checkpointIDs) == 0 {
			return fmt.Errorf("on-demand checkpoint API returned checkpoints without IDs for plan %q", plan.Primary.ID)
		}

		t.Cleanup(func() {
			testAccCleanupCheckpoints(t, backupClient, providerID, checkpointIDs)
		})
		checkpoint, err := testAccWaitForNovaBackupCheckpoint(backupClient, providerID, plan.Primary.ID, checkpointIDs, timeout)
		if err != nil {
			return err
		}
		if !testAccHasAvailableCinderVolume(checkpoint) {
			return fmt.Errorf("checkpoint %q has no available Cinder volume to restore", checkpoint.ID)
		}
		return nil
	}
}

func testAccNovaBackupProviderID(backupClient *gophercloud.ServiceClient) (string, error) {
	allProviders, err := backupproviders.List(backupClient).Extract()
	if err != nil {
		return "", fmt.Errorf("list acceptance backup providers: %w", err)
	}
	for _, backupProvider := range allProviders {
		if backupProvider.Name == "OS::Nova" {
			return backupProvider.ID, nil
		}
	}
	return "", fmt.Errorf("Nova backup provider was not found")
}

func testAccCreatedCheckpointIDs(created []backupcheckpoints.CreatedCheckpoint) map[string]struct{} {
	checkpointIDs := make(map[string]struct{}, len(created))
	for _, checkpoint := range created {
		if checkpoint.ID == "" {
			continue
		}
		checkpointIDs[checkpoint.ID] = struct{}{}
	}
	return checkpointIDs
}

func testAccCleanupCheckpoints(t *testing.T, backupClient *gophercloud.ServiceClient, providerID string, checkpointIDs map[string]struct{}) {
	t.Helper()
	for checkpointID := range checkpointIDs {
		checkpoint, err := backupcheckpoints.Get(backupClient, providerID, checkpointID).Extract()
		if errutil.IsNotFound(err) {
			continue
		}
		if err != nil {
			t.Errorf("read acceptance checkpoint %q before cleanup: %v", checkpointID, err)
			continue
		}
		if checkpoint.Status == "deleted" || checkpoint.Status == "deleting" {
			continue
		}
		if err := backupcheckpoints.Delete(backupClient, providerID, checkpointID).ExtractErr(); err != nil && !errutil.IsNotFound(err) {
			t.Errorf("delete acceptance checkpoint %q: %v", checkpointID, err)
		}
	}
}

func testAccWaitForNovaBackupCheckpoint(
	backupClient *gophercloud.ServiceClient,
	providerID, planID string,
	checkpointIDs map[string]struct{},
	timeout time.Duration,
) (*backupcheckpoints.CheckpointDetails, error) {
	lastStatus := "not found in checkpoint list"
	stateConf := &retry.StateChangeConf{
		Pending: []string{"PENDING"},
		Target:  []string{"AVAILABLE"},
		Refresh: func() (interface{}, string, error) {
			response, err := backupcheckpoints.ListGroupedByPlanID(backupClient, backupcheckpoints.ListOpts{PlanID: planID}).Extract()
			if err != nil {
				return nil, "", fmt.Errorf("read checkpoint status for plan %q: %w", planID, err)
			}
			backup, found := testAccFindRequestedNovaCheckpoint(response.Resources, checkpointIDs)
			if !found {
				return nil, "PENDING", nil
			}

			lastStatus = fmt.Sprintf("checkpoint %q: %s", backup.CheckpointID, backup.Status)
			switch backup.Status {
			case "available":
				checkpoint, err := backupcheckpoints.Get(backupClient, providerID, backup.CheckpointID).Extract()
				if err != nil {
					return nil, "", fmt.Errorf("read available checkpoint %q: %w", backup.CheckpointID, err)
				}
				return checkpoint, "AVAILABLE", nil
			case "error":
				return nil, "", fmt.Errorf("on-demand checkpoint %q failed for plan %q: %s", backup.CheckpointID, planID, testAccCheckpointFailureDetails(backupClient, providerID, backup.CheckpointID))
			default:
				return nil, "PENDING", nil
			}
		},
		Timeout:      timeout,
		MinTimeout:   15 * time.Second,
		PollInterval: 15 * time.Second,
	}

	result, err := stateConf.WaitForStateContext(context.Background())
	if err != nil {
		var timeoutErr *retry.TimeoutError
		if errors.As(err, &timeoutErr) {
			details := testAccCheckpointTimeoutDetails(backupClient, providerID, checkpointIDs)
			return nil, fmt.Errorf("timed out waiting for on-demand Nova checkpoint for plan %q (last observed: %s; details: %s): %w", planID, lastStatus, details, err)
		}
		return nil, fmt.Errorf("wait for on-demand Nova checkpoint for plan %q (last observed: %s): %w", planID, lastStatus, err)
	}
	checkpoint, ok := result.(*backupcheckpoints.CheckpointDetails)
	if !ok || checkpoint == nil {
		return nil, fmt.Errorf("wait for on-demand Nova checkpoint for plan %q returned no checkpoint details", planID)
	}
	return checkpoint, nil
}

func testAccFindRequestedNovaCheckpoint(resources []backupcheckpoints.CheckpointResource, checkpointIDs map[string]struct{}) (backupcheckpoints.CheckpointBackup, bool) {
	var lastMatch backupcheckpoints.CheckpointBackup
	found := false
	for _, protectedResource := range resources {
		if protectedResource.ResourceType != "OS::Nova::Server" {
			continue
		}
		for _, backup := range protectedResource.Backups {
			if _, requested := checkpointIDs[backup.CheckpointID]; !requested {
				continue
			}
			lastMatch = backup
			found = true
			if backup.Status == "available" || backup.Status == "error" {
				return backup, true
			}
		}
	}
	return lastMatch, found
}

func testAccCheckpointTimeoutDetails(backupClient *gophercloud.ServiceClient, providerID string, checkpointIDs map[string]struct{}) string {
	details := make([]string, 0, len(checkpointIDs))
	for checkpointID := range checkpointIDs {
		details = append(details, fmt.Sprintf("%s: %s", checkpointID, testAccCheckpointFailureDetails(backupClient, providerID, checkpointID)))
	}
	return strings.Join(details, "; ")
}

func testAccHasAvailableCinderVolume(checkpoint *backupcheckpoints.CheckpointDetails) bool {
	for _, resource := range checkpoint.Resources {
		if resource.Type == "OS::Cinder::Volume" && resource.Status == "available" {
			return true
		}
	}
	return false
}

func testAccCheckpointFailureDetails(backupClient *gophercloud.ServiceClient, providerID, checkpointID string) string {
	checkpoint, err := backupcheckpoints.Get(backupClient, providerID, checkpointID).Extract()
	if err != nil {
		return fmt.Sprintf("could not read checkpoint: %v", err)
	}
	if checkpoint.ErrorDetail != nil {
		return fmt.Sprintf("status=%s; error service=%s code=%d message=%s", checkpoint.Status, checkpoint.ErrorDetail.Service, checkpoint.ErrorDetail.Code, checkpoint.ErrorDetail.Message)
	}
	statuses := make([]string, 0, len(checkpoint.Resources))
	for _, res := range checkpoint.Resources {
		statuses = append(statuses, fmt.Sprintf("%s=%s", res.Type, res.Status))
	}
	return fmt.Sprintf("status=%s; resources=%v", checkpoint.Status, statuses)
}

func testAccCheckRestoredInstanceIsDistinctFromSource(sourceResource string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		instance, ok := state.RootModule().Resources["vkcs_compute_instance.restored"]
		if !ok || instance.Primary == nil {
			return fmt.Errorf("restored compute instance was not found in state")
		}
		source, ok := state.RootModule().Resources[sourceResource]
		if !ok || source.Primary == nil {
			return fmt.Errorf("checkpoint source VM was not found in state")
		}
		if instance.Primary.ID == source.Primary.ID {
			return fmt.Errorf("restored VM ID %q matches the source VM ID", instance.Primary.ID)
		}
		return nil
	}
}

func testAccRecordRestoredInstanceIDs(instanceID, restoreID *string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		instance, ok := state.RootModule().Resources["vkcs_compute_instance.restored"]
		if !ok || instance.Primary == nil {
			return fmt.Errorf("restored compute instance was not found in state")
		}
		if instance.Primary.ID == "" {
			return fmt.Errorf("restored compute instance ID is empty")
		}
		currentRestoreID := instance.Primary.Attributes["restore_id"]
		if currentRestoreID == "" {
			return fmt.Errorf("restore ID is empty")
		}
		*instanceID = instance.Primary.ID
		*restoreID = currentRestoreID
		return nil
	}
}

func testAccCheckRestoredInstanceWasRecreated(previousInstanceID, previousRestoreID *string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		if *previousInstanceID == "" || *previousRestoreID == "" {
			return fmt.Errorf("previous restored VM and restore IDs must be set")
		}
		instance, ok := state.RootModule().Resources["vkcs_compute_instance.restored"]
		if !ok || instance.Primary == nil {
			return fmt.Errorf("restored compute instance was not found in state")
		}
		if instance.Primary.ID == *previousInstanceID {
			return fmt.Errorf("restored VM ID %q was reused after its deletion", *previousInstanceID)
		}
		if instance.Primary.Attributes["restore_id"] == *previousRestoreID {
			return fmt.Errorf("restore ID %q was reused after its VM was deleted", *previousRestoreID)
		}
		return nil
	}
}

func testAccCheckBackupRestoreStatusHasEntries(state *terraform.State) error {
	dataSource, ok := state.RootModule().Resources["data.vkcs_backup_restore.status"]
	if !ok || dataSource.Primary == nil {
		return fmt.Errorf("backup restore status data source was not found in state")
	}

	count, err := strconv.Atoi(dataSource.Primary.Attributes["resources_status.%"])
	if err != nil {
		return fmt.Errorf("parse backup restore resource status count: %w", err)
	}
	if count == 0 {
		return fmt.Errorf("backup restore returned no resource statuses")
	}

	return nil
}
