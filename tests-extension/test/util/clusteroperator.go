package util

import (
	"context"
	"fmt"
	"time"

	configv1 "github.com/openshift/api/config/v1"
	configclientset "github.com/openshift/client-go/config/clientset/versioned"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
)

// InsightsClusterOperatorName is the name of the ClusterOperator the Insights
// Operator reports its status through.
const InsightsClusterOperatorName = "insights"

// RemoteConfigurationAvailableCondition is the ClusterOperator condition type
// the operator uses to report remote configuration availability.
const RemoteConfigurationAvailableCondition configv1.ClusterStatusConditionType = "RemoteConfigurationAvailable"

// GatheringDisabledReason is the reason the operator sets on
// RemoteConfigurationAvailable=False when data gathering is turned off.
const GatheringDisabledReason = "GatheringDisabled"

// WaitForGatheringDisabledCondition polls the "insights" ClusterOperator until
// its RemoteConfigurationAvailable condition is False with reason
// GatheringDisabled and a LastTransitionTime at or after since.
//
// This is the positive signal that the operator has started up, read the
// gathering configuration and actively decided not to gather.
func WaitForGatheringDisabledCondition(
	ctx context.Context, configClient configclientset.Interface, since time.Time, timeout time.Duration,
) error {
	var lastObserved string

	pollErr := wait.PollUntilContextTimeout(ctx, 5*time.Second, timeout, true, func(ctx context.Context) (bool, error) {
		callCtx, cancel := apiCallCtx(ctx)
		defer cancel()

		co, err := configClient.ConfigV1().ClusterOperators().Get(callCtx, InsightsClusterOperatorName, metav1.GetOptions{})
		if err != nil {
			// Tolerate API errors: the operator pod has just been restarted,
			// so the apiserver may briefly fail these reads. The error is
			// kept in lastObserved so a timeout reports what went wrong on
			// the final attempt rather than just "condition not met".
			lastObserved = fmt.Sprintf("error getting ClusterOperator: %v", err)
			return false, nil
		}

		for i := range co.Status.Conditions {
			cond := &co.Status.Conditions[i]
			if cond.Type != RemoteConfigurationAvailableCondition {
				continue
			}
			lastObserved = fmt.Sprintf("status=%s reason=%s lastTransitionTime=%s",
				cond.Status, cond.Reason, cond.LastTransitionTime)

			if cond.Status != configv1.ConditionFalse || cond.Reason != GatheringDisabledReason {
				return false, nil
			}
			// Ignore a stale condition left over from before the restart.
			if cond.LastTransitionTime.Time.Before(since.Truncate(time.Second)) {
				return false, nil
			}
			return true, nil
		}

		lastObserved = fmt.Sprintf("no %s condition found", RemoteConfigurationAvailableCondition)
		return false, nil
	})
	if pollErr != nil {
		if wait.Interrupted(pollErr) {
			return fmt.Errorf(
				"timed out waiting for ClusterOperator/%s condition %s=False reason=%s with lastTransitionTime >= %s; last observed: %s",
				InsightsClusterOperatorName, RemoteConfigurationAvailableCondition,
				GatheringDisabledReason, since.Format(time.RFC3339), lastObserved)
		}
		return pollErr
	}

	return nil
}
