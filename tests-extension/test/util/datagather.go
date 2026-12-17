package util

import (
	"context"
	"fmt"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"

	insightsv1 "github.com/openshift/api/insights/v1"
	insightsclientset "github.com/openshift/client-go/insights/clientset/versioned"
)

// DefaultPVCMountPath is the mount path set on the DataGather's
// PersistentVolume storage so the gathering pod's archive location is known
// ahead of time, rather than relying on the operator's internal default.
const DefaultPVCMountPath = "/var/lib/insights-operator"

// CreatePVCDataGather creates a cluster-scoped DataGather that stores its
// archive on the PVC named pvcName (which must already exist in
// InsightsNamespace).
func CreatePVCDataGather(
	ctx context.Context, insightsClient insightsclientset.Interface, pvcName string,
) (*insightsv1.DataGather, error) {
	dg := &insightsv1.DataGather{
		ObjectMeta: metav1.ObjectMeta{
			GenerateName: "test-datagather-",
		},
		Spec: insightsv1.DataGatherSpec{
			Gatherers: insightsv1.Gatherers{
				Mode: insightsv1.GatheringModeAll,
			},
			Storage: insightsv1.Storage{
				Type: insightsv1.StorageTypePersistentVolume,
				PersistentVolume: insightsv1.PersistentVolumeConfig{
					Claim: insightsv1.PersistentVolumeClaimReference{
						Name: pvcName,
					},
					MountPath: DefaultPVCMountPath,
				},
			},
		},
	}

	created, err := insightsClient.InsightsV1().DataGathers().Create(ctx, dg, metav1.CreateOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to create DataGather referencing PVC %s: %w", pvcName, err)
	}

	return created, nil
}

// DeleteDataGather deletes the named cluster-scoped DataGather, ignoring a
// not-found error.
func DeleteDataGather(ctx context.Context, insightsClient insightsclientset.Interface, name string) error {
	err := insightsClient.InsightsV1().DataGathers().Delete(ctx, name, metav1.DeleteOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("failed to delete DataGather %s: %w", name, err)
	}
	return nil
}

// PeriodicGatheringPrefix is the GenerateName prefix the operator uses for
// DataGather CRs it creates for periodic (as opposed to on-demand) gathering.
const PeriodicGatheringPrefix = "periodic-gathering-"

// ListPeriodicDataGathersCreatedAfter returns the names of all DataGather CRs
// with the periodic-gathering- prefix created strictly after since.
func ListPeriodicDataGathersCreatedAfter(
	ctx context.Context, insightsClient insightsclientset.Interface, since time.Time,
) ([]string, error) {
	list, err := insightsClient.InsightsV1().DataGathers().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to list DataGathers: %w", err)
	}

	var names []string
	for _, dg := range list.Items {
		if strings.HasPrefix(dg.Name, PeriodicGatheringPrefix) && dg.CreationTimestamp.Time.After(since) {
			names = append(names, dg.Name)
		}
	}
	return names, nil
}

// ConsistentlyNoPeriodicDataGather polls until timeout, failing fast with an
// error as soon as a periodic-gathering- DataGather CR created after since is
// observed. A nil return means none appeared for the whole duration.
func ConsistentlyNoPeriodicDataGather(
	ctx context.Context, insightsClient insightsclientset.Interface, since time.Time, duration time.Duration,
) error {
	pollErr := wait.PollUntilContextTimeout(ctx, 5*time.Second, duration, true, func(ctx context.Context) (bool, error) {
		callCtx, cancel := apiCallCtx(ctx)
		defer cancel()

		names, err := ListPeriodicDataGathersCreatedAfter(callCtx, insightsClient, since)
		if err != nil {
			return false, err
		}
		if len(names) > 0 {
			return false, fmt.Errorf("expected no periodic DataGather to be created, but found: %v", names)
		}
		return false, nil
	})
	if pollErr != nil && !wait.Interrupted(pollErr) {
		return pollErr
	}
	return nil
}

// WaitForNewPeriodicDataGather polls until a single periodic-gathering-
// DataGather CR created after since is observed, and returns it. It fails if
// more than one shows up in that window, since the test driving it should
// only have triggered one periodic gather.
func WaitForNewPeriodicDataGather(
	ctx context.Context, insightsClient insightsclientset.Interface, since time.Time, timeout time.Duration,
) (*insightsv1.DataGather, error) {
	var found *insightsv1.DataGather

	pollErr := wait.PollUntilContextTimeout(ctx, 5*time.Second, timeout, true, func(ctx context.Context) (bool, error) {
		callCtx, cancel := apiCallCtx(ctx)
		defer cancel()

		names, err := ListPeriodicDataGathersCreatedAfter(callCtx, insightsClient, since)
		if err != nil {
			return false, err
		}
		if len(names) == 0 {
			return false, nil
		}
		if len(names) > 1 {
			return false, fmt.Errorf("expected exactly one new periodic DataGather, but found: %v", names)
		}

		dg, err := insightsClient.InsightsV1().DataGathers().Get(callCtx, names[0], metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		found = dg
		return true, nil
	})
	if pollErr != nil {
		if wait.Interrupted(pollErr) {
			return nil, fmt.Errorf("timed out waiting for a new periodic DataGather to be created")
		}
		return nil, pollErr
	}

	return found, nil
}
