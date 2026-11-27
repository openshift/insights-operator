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
// It returns the name of the new pod.
func RestartOperatorPod(
	ctx context.Context, kubeClient kubernetes.Interface, timeout time.Duration,
) (string, error) {
	pods, err := kubeClient.CoreV1().Pods(InsightsNamespace).List(ctx, metav1.ListOptions{
		LabelSelector: OperatorPodLabelSelector,
	})
	if err != nil {
		return "", fmt.Errorf("failed to list insights-operator pods: %w", err)
	}
	if len(pods.Items) != 1 {
		return "", fmt.Errorf(
			"expected exactly one insights-operator pod, found %d", len(pods.Items),
		)
	}
	oldName := pods.Items[0].Name

	if err := kubeClient.CoreV1().Pods(InsightsNamespace).Delete(ctx, oldName, metav1.DeleteOptions{}); err != nil {
		return "", fmt.Errorf("failed to delete insights-operator pod %s: %w", oldName, err)
	}

	var newPodName string
	pollErr := wait.PollUntilContextTimeout(ctx, 2*time.Second, timeout, true, func(ctx context.Context) (bool, error) {
		pods, err := kubeClient.CoreV1().Pods(InsightsNamespace).List(ctx, metav1.ListOptions{
			LabelSelector: OperatorPodLabelSelector,
		})
		if err != nil {
			return false, err
		}

		for _, pod := range pods.Items {
			if pod.Name == oldName {
				continue
			}
			if pod.Status.Phase == corev1.PodRunning && podReady(&pod) {
				newPodName = pod.Name
				return true, nil
			}
		}
		return false, nil
	})
	if pollErr != nil {
		return "", fmt.Errorf("timed out waiting for a replacement insights-operator pod to become Ready: %w", pollErr)
	}

	return newPodName, nil
}

func podReady(pod *corev1.Pod) bool {
	for _, cond := range pod.Status.Conditions {
		if cond.Type == corev1.PodReady {
			return cond.Status == corev1.ConditionTrue
		}
	}
	return false
}
