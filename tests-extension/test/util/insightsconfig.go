package util

import (
	"context"
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/util/retry"
)

// InsightsConfigMapName is the "insights-config" ConfigMap in
// InsightsNamespace, the highest-precedence source of operator configuration.
const InsightsConfigMapName = "insights-config"

// ShortReportingInterval is the DataReporting.Interval the tests configure
// before restarting the operator.
const ShortReportingInterval = 10 * time.Minute

// SetShortReportingInterval creates or updates the "insights-config"
// ConfigMap so the operator uses ShortReportingInterval, collapsing its
// startup delays.
//
// It returns a restore function that puts the ConfigMap back exactly as it
// was. Callers must defer that function, and must register it
// before asserting on the returned error: the write may have landed on the
// server even when it reports a failure.
func SetShortReportingInterval(
	ctx context.Context, kubeClient kubernetes.Interface,
) (restore func(ctx context.Context) error, err error) {
	cms := kubeClient.CoreV1().ConfigMaps(InsightsNamespace)

	existing, getErr := cms.Get(ctx, InsightsConfigMapName, metav1.GetOptions{})
	switch {
	case apierrors.IsNotFound(getErr):
		// Nothing there before: restore means delete whatever we create.
		restore = func(ctx context.Context) error {
			delErr := cms.Delete(ctx, InsightsConfigMapName, metav1.DeleteOptions{})
			if delErr != nil && !apierrors.IsNotFound(delErr) {
				return fmt.Errorf("failed to delete ConfigMap %s/%s: %w",
					InsightsNamespace, InsightsConfigMapName, delErr)
			}
			return nil
		}
	case getErr != nil:
		return nil, fmt.Errorf("failed to get ConfigMap %s/%s: %w",
			InsightsNamespace, InsightsConfigMapName, getErr)
	default:
		// Capture the prior contents so the original config is put back
		// verbatim, including any keys this helper does not touch.
		originalData := existing.DeepCopy().Data
		restore = func(ctx context.Context) error {
			return retry.RetryOnConflict(retry.DefaultRetry, func() error {
				current, err := cms.Get(ctx, InsightsConfigMapName, metav1.GetOptions{})
				if err != nil {
					if apierrors.IsNotFound(err) {
						return nil
					}
					return err
				}
				current.Data = originalData
				_, err = cms.Update(ctx, current, metav1.UpdateOptions{})
				return err
			})
		}
	}

	// config is the serialized InsightsConfiguration (see
	// pkg/config/types.go); the operator merges non-empty values over its
	// defaults, so naming only the interval leaves everything else alone.
	config := fmt.Sprintf("dataReporting:\n  interval: %s\n", ShortReportingInterval)

	if apierrors.IsNotFound(getErr) {
		_, err = cms.Create(ctx, &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{
				Name:      InsightsConfigMapName,
				Namespace: InsightsNamespace,
			},
			Data: map[string]string{"config.yaml": config},
		}, metav1.CreateOptions{})
		if err != nil && !apierrors.IsAlreadyExists(err) {
			return restore, fmt.Errorf("failed to create ConfigMap %s/%s: %w",
				InsightsNamespace, InsightsConfigMapName, err)
		}
		return restore, nil
	}

	updateErr := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		current, err := cms.Get(ctx, InsightsConfigMapName, metav1.GetOptions{})
		if err != nil {
			return err
		}
		if current.Data == nil {
			current.Data = map[string]string{}
		}
		current.Data["config.yaml"] = config
		_, err = cms.Update(ctx, current, metav1.UpdateOptions{})
		return err
	})

	return restore, updateErr
}
