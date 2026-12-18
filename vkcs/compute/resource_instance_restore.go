package compute

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/gophercloud/gophercloud"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/backup/v1/checkpoints"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/backup/v1/providers"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/backup/v1/restores"
	iservers "github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/services/compute/v2/servers"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/util/errutil"
)

const (
	pendingRestoreIDPrefix         = "restore-operation:"
	restoreServerResourceKeyPrefix = "OS::Nova::Server#"
	novaBackupProviderType         = "OS::Nova"
	novaBackupResourceType         = "OS::Nova::Server"
	restorePollInterval            = 5 * time.Second
	restoreServerVisibilityGrace   = 2 * time.Minute
	pendingRestoreState            = "PENDING"
	readyRestoreState              = "READY"
)

func pendingRestoreID(restoreID string) string {
	return pendingRestoreIDPrefix + restoreID
}

func restoreOperationIDFromPendingResourceID(resourceID string) (string, bool) {
	if !strings.HasPrefix(resourceID, pendingRestoreIDPrefix) {
		return "", false
	}
	operationID := strings.TrimPrefix(resourceID, pendingRestoreIDPrefix)
	return operationID, operationID != ""
}

func findNovaBackupProviderID(client *gophercloud.ServiceClient) (string, error) {
	allProviders, err := providers.List(client).Extract()
	if err != nil {
		return "", fmt.Errorf("list backup providers: %w", err)
	}
	for _, provider := range allProviders {
		if provider.Name == novaBackupProviderType {
			return provider.ID, nil
		}
	}
	return "", fmt.Errorf("backup provider %q was not found", novaBackupProviderType)
}

func selectCheckpointRestoreSourceID(resources []checkpoints.CheckpointDetailResource, requestedID string) (string, error) {
	var novaResourceIDs []string
	for _, resource := range resources {
		if resource.Type == novaBackupResourceType {
			novaResourceIDs = append(novaResourceIDs, resource.OriginalID)
		}
	}

	if requestedID != "" {
		for _, resourceID := range novaResourceIDs {
			if resourceID == requestedID {
				return resourceID, nil
			}
		}
		return "", fmt.Errorf("checkpoint does not contain Nova server %q", requestedID)
	}

	switch len(novaResourceIDs) {
	case 0:
		return "", fmt.Errorf("checkpoint does not contain a Nova server")
	case 1:
		return novaResourceIDs[0], nil
	default:
		return "", fmt.Errorf("checkpoint contains multiple Nova servers; set source_resource_id to choose one")
	}
}

func computeRestoreNetworkID(d *schema.ResourceData, meta interface{}) (string, error) {
	if networkMode := d.Get("network_mode").(string); networkMode != "" {
		return "", fmt.Errorf("network_mode is not supported for checkpoint restore; set one network block")
	}

	networks, err := getAllInstanceNetworks(d, meta)
	if err != nil {
		return "", err
	}
	return singleCheckpointRestoreNetworkID(networks)
}

func singleCheckpointRestoreNetworkID(networks []InstanceNetwork) (string, error) {
	if len(networks) != 1 {
		return "", fmt.Errorf("checkpoint restore requires exactly one network, got %d", len(networks))
	}
	if networks[0].UUID == "" {
		return "", fmt.Errorf("checkpoint restore network must resolve to a network UUID")
	}
	return networks[0].UUID, nil
}

func computeRestoreParameters(d *schema.ResourceData, networkID string) (restores.RestoreParameters, error) {
	name := d.Get("name").(string)
	if name == "" {
		return restores.RestoreParameters{}, fmt.Errorf("name must be set when restoring a checkpoint")
	}
	if networkID == "" {
		return restores.RestoreParameters{}, fmt.Errorf("network must be set when restoring a checkpoint")
	}
	keyPair := d.Get("key_pair").(string)
	if keyPair == "" {
		return restores.RestoreParameters{}, fmt.Errorf("key_pair must be set when restoring a checkpoint")
	}

	parameters := restores.RestoreParameters{
		RestoreName:    name,
		Destination:    "new",
		RestoreKeypair: keyPair,
		RestoreNetID:   networkID,
	}
	if availabilityZone := d.Get("availability_zone").(string); availabilityZone != "" {
		parameters.AvailabilityZone = availabilityZone
	}
	return parameters, nil
}

func findMatchingRestore(existing []restores.Restore, desired restores.RestoreCreateOpts) []*restores.Restore {
	matches := make([]*restores.Restore, 0)
	for i := range existing {
		candidate := &existing[i]
		if candidate.ProviderID != desired.ProviderID || candidate.CheckpointID != desired.CheckpointID {
			continue
		}
		if sameRestoreParameters(candidate.Parameters, desired.Parameters) {
			matches = append(matches, candidate)
		}
	}
	return matches
}

func getOrCreateRestore(
	ctx context.Context,
	backupClient, computeClient *gophercloud.ServiceClient,
	existing []restores.Restore,
	desired restores.RestoreCreateOpts,
	sourceResourceID string,
) (*restores.Restore, error) {
	for _, candidate := range findMatchingRestore(existing, desired) {
		reuse, err := canReuseExistingRestore(ctx, computeClient, candidate, sourceResourceID)
		if err != nil {
			return nil, err
		}
		if reuse {
			return candidate, nil
		}
	}
	return restores.Create(backupClient, &restores.RestoreCreate{Restore: &desired}).Extract()
}

func canReuseExistingRestore(ctx context.Context, computeClient *gophercloud.ServiceClient, restore *restores.Restore, sourceResourceID string) (bool, error) {
	if restore == nil || !restoreStatusesComplete(restore.ResourcesStatus) {
		return true, nil
	}
	for _, status := range restore.ResourcesStatus {
		if status == "error" {
			return true, nil
		}
	}

	// Keep adopting a completed restore even if Nova has not exposed its server
	// yet. Creating another restore for the same request can create a duplicate VM.
	serverID, ready, err := restoredComputeInstanceID(restore, sourceResourceID)
	if err != nil {
		return false, err
	}
	if !ready {
		return true, nil
	}
	stateConf := &retry.StateChangeConf{
		Pending: []string{"NOT_FOUND"},
		Target:  []string{"VISIBLE"},
		Refresh: func() (interface{}, string, error) {
			if err := ctx.Err(); err != nil {
				return nil, "", err
			}
			_, err := iservers.Get(computeClient, serverID).Extract()
			if errutil.IsNotFound(err) {
				return false, "NOT_FOUND", nil
			}
			if err != nil {
				return nil, "", err
			}
			return true, "VISIBLE", nil
		},
		Timeout:      restoreServerVisibilityGrace,
		MinTimeout:   restorePollInterval,
		PollInterval: restorePollInterval,
	}

	_, err = stateConf.WaitForStateContext(ctx)
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if err != nil {
		var timeoutErr *retry.TimeoutError
		if !errors.As(err, &timeoutErr) || timeoutErr.LastError != nil {
			return false, err
		}
	}
	if err != nil {
		log.Printf("[WARN] Existing backup restore %q reports VM %q, but it was not visible in Nova after %s; starting another restore may create a duplicate if Nova visibility is delayed", restore.ID, serverID, restoreServerVisibilityGrace)
		return false, nil
	}
	return true, nil
}

func restoreStatusesComplete(statuses map[string]string) bool {
	if len(statuses) == 0 {
		return false
	}
	for _, status := range statuses {
		if status != "available" && status != "error" {
			return false
		}
	}
	return true
}

func restoreHasFailedResources(statuses map[string]string) bool {
	for _, status := range statuses {
		if status == "error" {
			return true
		}
	}
	return false
}

func pendingRestoreDetails(restore *restores.Restore, sourceResourceID string) (string, bool, error) {
	if restore == nil {
		return "", false, fmt.Errorf("backup API returned an empty restore")
	}
	if !restoreStatusesComplete(restore.ResourcesStatus) {
		return "", false, nil
	}
	serverID, err := restoredComputeInstanceServerID(restore, sourceResourceID)
	if err != nil {
		return "", false, err
	}
	return serverID, true, nil
}

type pendingRestoreResolution struct {
	serverID string
	done     bool
	failed   bool
}

func resolvePendingRestore(backupClient *gophercloud.ServiceClient, restoreID, sourceResourceID string) (pendingRestoreResolution, error) {
	restore, err := restores.Get(backupClient, restoreID).Extract()
	if err != nil {
		return pendingRestoreResolution{}, err
	}
	serverID, done, err := pendingRestoreDetails(restore, sourceResourceID)
	if err != nil {
		return pendingRestoreResolution{}, err
	}
	return pendingRestoreResolution{
		serverID: serverID,
		done:     done,
		failed:   restoreHasFailedResources(restore.ResourcesStatus),
	}, nil
}

func sameRestoreParameters(existing, desired map[string]restores.RestoreParameters) bool {
	if len(existing) != len(desired) {
		return false
	}
	for key, desiredParameters := range desired {
		existingParameters, ok := existing[key]
		if !ok || !sameRestoreParameterValues(existingParameters, desiredParameters) {
			return false
		}
	}
	return true
}

func sameRestoreParameterValues(left, right restores.RestoreParameters) bool {
	return left.RestoreName == right.RestoreName &&
		left.Destination == right.Destination &&
		left.RestoreKeypair == right.RestoreKeypair &&
		left.AvailabilityZone == right.AvailabilityZone &&
		left.RestoreNetID == right.RestoreNetID &&
		left.VolumeType == right.VolumeType &&
		int64PointerValue(left.VolumeSize) == int64PointerValue(right.VolumeSize) &&
		boolPointerValue(left.EnableFIP) == boolPointerValue(right.EnableFIP) &&
		left.VolumeTargetVMID == right.VolumeTargetVMID &&
		int64PointerValue(left.VolumeAutoresizeEnabled) == int64PointerValue(right.VolumeAutoresizeEnabled) &&
		int64PointerValue(left.VolumeAutoresizeMaxSize) == int64PointerValue(right.VolumeAutoresizeMaxSize) &&
		boolPointerValue(left.CloudMonitoringEnabled) == boolPointerValue(right.CloudMonitoringEnabled)
}

func int64PointerValue(value *int64) int64 {
	if value == nil {
		return 0
	}
	return *value
}

func boolPointerValue(value *bool) bool {
	return value != nil && *value
}

func restoreReadErrorState(restoreID string, err error) (string, error) {
	if errutil.IsNotFound(err) {
		return pendingRestoreState, nil
	}
	return "", fmt.Errorf("read backup restore %q: %w", restoreID, err)
}

func getRestoredComputeInstanceID(ctx context.Context, backupClient *gophercloud.ServiceClient, restoreID, sourceResourceID string, timeout time.Duration) (string, error) {
	if restoreID == "" {
		return "", fmt.Errorf("restore ID must not be empty")
	}
	if timeout <= 0 {
		return "", fmt.Errorf("restore wait timeout must be positive")
	}

	stateConf := &retry.StateChangeConf{
		Pending: []string{pendingRestoreState},
		Target:  []string{readyRestoreState},
		Refresh: func() (interface{}, string, error) {
			restore, err := restores.Get(backupClient, restoreID).Extract()
			if err != nil {
				state, err := restoreReadErrorState(restoreID, err)
				return nil, state, err
			}
			serverID, ready, err := restoredComputeInstanceID(restore, sourceResourceID)
			if err != nil {
				return nil, "", err
			}
			if !ready {
				return nil, pendingRestoreState, nil
			}
			return serverID, readyRestoreState, nil
		},
		Timeout:      timeout,
		MinTimeout:   restorePollInterval,
		PollInterval: restorePollInterval,
	}

	result, err := stateConf.WaitForStateContext(ctx)
	if err != nil {
		return "", fmt.Errorf("wait for backup restore %q: %w", restoreID, err)
	}
	serverID, ok := result.(string)
	if !ok || serverID == "" {
		return "", fmt.Errorf("backup restore %q completed without a Nova server ID", restoreID)
	}
	return serverID, nil
}

func restoredComputeInstanceID(restore *restores.Restore, sourceResourceID string) (string, bool, error) {
	if restore == nil {
		return "", false, fmt.Errorf("backup API returned an empty restore")
	}
	if len(restore.ResourcesStatus) == 0 {
		return "", false, nil
	}

	statusKeys := make([]string, 0, len(restore.ResourcesStatus))
	for key := range restore.ResourcesStatus {
		statusKeys = append(statusKeys, key)
	}
	sort.Strings(statusKeys)
	serverID, err := restoredComputeInstanceServerID(restore, sourceResourceID)
	if err != nil {
		return "", false, err
	}

	for _, key := range statusKeys {
		if restore.ResourcesStatus[key] == "error" {
			reason := restore.ResourcesReason[key]
			if reason == "" {
				reason = "no reason returned by the backup service"
			}
			return "", false, fmt.Errorf("restore %q failed for resource %q: %s", restore.ID, key, reason)
		}
	}
	for _, key := range statusKeys {
		if restore.ResourcesStatus[key] != "available" {
			return "", false, nil
		}
	}

	if serverID == "" {
		return "", false, fmt.Errorf("restore %q completed without a restored Nova server", restore.ID)
	}
	return serverID, true, nil
}

func restoredComputeInstanceServerID(restore *restores.Restore, sourceResourceID string) (string, error) {
	if restore == nil {
		return "", fmt.Errorf("backup API returned an empty restore")
	}
	serverIDs := make([]string, 0, 1)
	for key := range restore.ResourcesStatus {
		if !strings.HasPrefix(key, restoreServerResourceKeyPrefix) {
			continue
		}
		serverID := strings.TrimPrefix(key, restoreServerResourceKeyPrefix)
		if serverID == "" {
			return "", fmt.Errorf("restore %q returned an empty Nova server ID", restore.ID)
		}
		serverIDs = append(serverIDs, serverID)
	}
	sort.Strings(serverIDs)
	if len(serverIDs) > 1 {
		return "", fmt.Errorf("restore %q contains multiple Nova servers (%s); vkcs_compute_instance.checkpoint_id requires exactly one", restore.ID, strings.Join(serverIDs, ", "))
	}
	if len(serverIDs) == 0 {
		return "", nil
	}
	if serverIDs[0] == sourceResourceID {
		return "", fmt.Errorf("restore %q returned the source Nova server ID %q as the restored server ID", restore.ID, sourceResourceID)
	}
	return serverIDs[0], nil
}
