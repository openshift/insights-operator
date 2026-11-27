package util

import (
	"context"
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/kubernetes"
)

// OperatorPodLabelSelector selects the insights-operator pod.
const OperatorPodLabelSelector = "app=insights-operator"

// RestartOperatorPod deletes the single running insights-operator pod so the
// Deployment recreates it, then waits until the replacement pod is Running
// and Ready. Restarting is also how the test triggers an immediate periodic
// gather: the operator runs its first gather right after startup (with no
// initial delay in the common case), rather than waiting out the regular
// (multi-hour) gathering interval.
//
// It returns the name of the new pod and its server-side CreationTimestamp.
// Callers should use that timestamp, rather than their own time.Now(), as the
// "since" cutoff when looking for objects the restarted operator created: it
// comes from the same clock as those objects' CreationTimestamps, so a skewed
// test-runner clock cannot make the cutoff miss them.
func RestartOperatorPod(
	ctx context.Context, kubeClient kubernetes.Interface, timeout time.Duration,
) (string, time.Time, error) {
	pods, err := kubeClient.CoreV1().Pods(InsightsNamespace).List(ctx, metav1.ListOptions{
		LabelSelector: OperatorPodLabelSelector,
	})
	if err != nil {
		return "", time.Time{}, fmt.Errorf("failed to list insights-operator pods: %w", err)
	}

	// Ignore pods that are already going away or have reached a terminal
	// phase: a leftover Failed/Evicted pod, or one still terminating from an
	// earlier restart, must not make this pre-check fail.
	var live []corev1.Pod
	for _, pod := range pods.Items {
		if isGoneOrTerminal(&pod) {
			continue
		}
		live = append(live, pod)
	}
	if len(live) != 1 {
		return "", time.Time{}, fmt.Errorf(
			"expected exactly one live insights-operator pod, found %d (%d including terminating/terminal pods)",
			len(live), len(pods.Items),
		)
	}
	oldName := live[0].Name

	if err := kubeClient.CoreV1().Pods(InsightsNamespace).Delete(ctx, oldName, metav1.DeleteOptions{}); err != nil {
		return "", time.Time{}, fmt.Errorf("failed to delete insights-operator pod %s: %w", oldName, err)
	}

	var newPodName string
	var newPodCreatedAt time.Time
	pollErr := wait.PollUntilContextTimeout(ctx, 2*time.Second, timeout, true, func(ctx context.Context) (bool, error) {
		pods, err := kubeClient.CoreV1().Pods(InsightsNamespace).List(ctx, metav1.ListOptions{
			LabelSelector: OperatorPodLabelSelector,
		})
		if err != nil {
			return false, err
		}

		for i := range pods.Items {
			pod := &pods.Items[i]
			if pod.Name == oldName || isGoneOrTerminal(pod) {
				continue
			}
			if pod.Status.Phase == corev1.PodRunning && podReady(pod) {
				newPodName = pod.Name
				newPodCreatedAt = pod.CreationTimestamp.Time
				return true, nil
			}
		}
		return false, nil
	})
	if pollErr != nil {
		return "", time.Time{}, fmt.Errorf(
			"timed out waiting for a replacement insights-operator pod to become Ready: %w", pollErr)
	}

	return newPodName, newPodCreatedAt, nil
}

// isGoneOrTerminal reports whether a pod is being deleted or has reached a
// terminal phase, and so should not be counted as the running operator pod.
func isGoneOrTerminal(pod *corev1.Pod) bool {
	if pod.DeletionTimestamp != nil {
		return true
	}
	return pod.Status.Phase == corev1.PodFailed || pod.Status.Phase == corev1.PodSucceeded
}

func podReady(pod *corev1.Pod) bool {
	for _, cond := range pod.Status.Conditions {
		if cond.Type == corev1.PodReady {
			return cond.Status == corev1.ConditionTrue
		}
	}
	return false
}
