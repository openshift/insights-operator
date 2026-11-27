package util

import (
	"context"
	"fmt"

	configv1 "github.com/openshift/api/config/v1"
	configclientset "github.com/openshift/client-go/config/clientset/versioned"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// InsightsDataGatherName is the name of the singleton cluster-scoped
// InsightsDataGather resource that holds the global gathering configuration.
const InsightsDataGatherName = "cluster"

// GetInsightsDataGather returns the singleton InsightsDataGather CR.
func GetInsightsDataGather(
	ctx context.Context, configClient configclientset.Interface,
) (*configv1.InsightsDataGather, error) {
	idg, err := configClient.ConfigV1().InsightsDataGathers().Get(ctx, InsightsDataGatherName, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to get InsightsDataGather/%s: %w", InsightsDataGatherName, err)
	}
	return idg, nil
}

// UpdateInsightsDataGather updates the singleton InsightsDataGather CR.
func UpdateInsightsDataGather(
	ctx context.Context, configClient configclientset.Interface, idg *configv1.InsightsDataGather,
) (*configv1.InsightsDataGather, error) {
	updated, err := configClient.ConfigV1().InsightsDataGathers().Update(ctx, idg, metav1.UpdateOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to update InsightsDataGather/%s: %w", InsightsDataGatherName, err)
	}
	return updated, nil
}

// SetGatherersMode fetches the singleton InsightsDataGather CR, sets its
// gatherConfig.gatherers.mode to the given mode, clears any Custom
// configuration (which is only valid alongside GatheringModeCustom), and
// updates the CR. It returns the pre-update CR so callers can restore it,
// e.g. via g.DeferCleanup(RestoreInsightsDataGather, original).
func SetGatherersMode(
	ctx context.Context, configClient configclientset.Interface, mode configv1.GatheringMode,
) (original *configv1.InsightsDataGather, err error) {
	current, err := GetInsightsDataGather(ctx, configClient)
	if err != nil {
		return nil, err
	}
	original = current.DeepCopy()

	current.Spec.GatherConfig.Gatherers = configv1.Gatherers{Mode: mode}
	if _, err := UpdateInsightsDataGather(ctx, configClient, current); err != nil {
		return nil, err
	}

	return original, nil
}

// RestoreInsightsDataGather restores the InsightsDataGather CR's spec to the
// state captured in original, re-fetching the current resourceVersion first
// so the update is not rejected as a conflict.
func RestoreInsightsDataGather(
	ctx context.Context, configClient configclientset.Interface, original *configv1.InsightsDataGather,
) error {
	current, err := GetInsightsDataGather(ctx, configClient)
	if err != nil {
		return err
	}

	current.Spec = original.Spec
	_, err = UpdateInsightsDataGather(ctx, configClient, current)
	return err
}

// DisableGathererWithPVCStorage fetches the singleton InsightsDataGather CR,
// configures it to disable the named gatherer (in "{gatherer}/{function}"
// format, e.g. "clusterconfig/version") while leaving every other gatherer
// enabled, points gatherConfig.storage at the given PVC (which must already
// exist in InsightsNamespace) so the resulting periodic gathering Job's
// archive can be read back afterwards, and updates the CR. It returns the
// pre-update CR so callers can restore it, e.g. via
// g.DeferCleanup(RestoreInsightsDataGather, original).
func DisableGathererWithPVCStorage(
	ctx context.Context, configClient configclientset.Interface, gathererName, pvcName string,
) (original *configv1.InsightsDataGather, err error) {
	current, err := GetInsightsDataGather(ctx, configClient)
	if err != nil {
		return nil, err
	}
	original = current.DeepCopy()

	current.Spec.GatherConfig.Gatherers = configv1.Gatherers{
		Mode: configv1.GatheringModeCustom,
		Custom: configv1.Custom{
			Configs: []configv1.GathererConfig{
				{Name: gathererName, State: configv1.GathererStateDisabled},
			},
		},
	}
	current.Spec.GatherConfig.Storage = configv1.Storage{
		Type: configv1.StorageTypePersistentVolume,
		PersistentVolume: configv1.PersistentVolumeConfig{
			Claim:     configv1.PersistentVolumeClaimReference{Name: pvcName},
			MountPath: DefaultPVCMountPath,
		},
	}

	if _, err := UpdateInsightsDataGather(ctx, configClient, current); err != nil {
		return nil, err
	}

	return original, nil
}
