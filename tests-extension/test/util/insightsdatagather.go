package util

import (
	"context"
	"fmt"

	configv1 "github.com/openshift/api/config/v1"
	configclientset "github.com/openshift/client-go/config/clientset/versioned"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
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
// updates the CR, retrying on update conflicts. It returns the CR's spec from
// before the first attempt so callers can restore it, e.g. via
// g.DeferCleanup(RestoreInsightsDataGather, original).
func SetGatherersMode(
	ctx context.Context, configClient configclientset.Interface, mode configv1.GatheringMode,
) (original *configv1.InsightsDataGather, err error) {
	first := true
	retryErr := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		current, err := GetInsightsDataGather(ctx, configClient)
		if err != nil {
			return err
		}
		if first {
			original = current.DeepCopy()
			first = false
		}

		current.Spec.GatherConfig.Gatherers = configv1.Gatherers{Mode: mode}
		_, err = UpdateInsightsDataGather(ctx, configClient, current)
		return err
	})
	if retryErr != nil {
		return nil, retryErr
	}

	return original, nil
}

// RestoreInsightsDataGather restores the InsightsDataGather CR's spec to the
// state captured in original, retrying on update conflicts by re-fetching the
// current resourceVersion each attempt.
func RestoreInsightsDataGather(
	ctx context.Context, configClient configclientset.Interface, original *configv1.InsightsDataGather,
) error {
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		current, err := GetInsightsDataGather(ctx, configClient)
		if err != nil {
			return err
		}

		current.Spec = original.Spec
		_, err = UpdateInsightsDataGather(ctx, configClient, current)
		return err
	})
}

// ApplyGatherConfigWithPVCStorage fetches the singleton InsightsDataGather CR,
// replaces its spec.gatherConfig wholesale with gatherConfig, points its
// Storage field at pvcName (which must already exist in InsightsNamespace,
// and is ignored if already set on gatherConfig) so the resulting periodic
// gathering Job's archive can be read back afterwards, and updates the CR,
// retrying on update conflicts. It returns the CR's spec from before the
// first attempt so callers can restore it, e.g. via
// g.DeferCleanup(RestoreInsightsDataGather, original).
func ApplyGatherConfigWithPVCStorage(
	ctx context.Context, configClient configclientset.Interface, gatherConfig configv1.GatherConfig, pvcName string,
) (original *configv1.InsightsDataGather, err error) {
	gatherConfig.Storage = configv1.Storage{
		Type: configv1.StorageTypePersistentVolume,
		PersistentVolume: configv1.PersistentVolumeConfig{
			Claim:     configv1.PersistentVolumeClaimReference{Name: pvcName},
			MountPath: DefaultPVCMountPath,
		},
	}

	first := true
	retryErr := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		current, err := GetInsightsDataGather(ctx, configClient)
		if err != nil {
			return err
		}
		if first {
			original = current.DeepCopy()
			first = false
		}

		current.Spec.GatherConfig = gatherConfig
		_, err = UpdateInsightsDataGather(ctx, configClient, current)
		return err
	})
	if retryErr != nil {
		return nil, retryErr
	}

	return original, nil
}
