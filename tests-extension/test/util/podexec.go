package util

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/remotecommand"
	"k8s.io/utils/ptr"
)

// archiveReaderImage is used for the short-lived helper pod that reads the
// archive off the PVC. It only needs a shell, "ls" and "cat".
const archiveReaderImage = "image-registry.openshift-image-registry.svc:5000/openshift/tools:latest"

const archiveReaderContainerName = "archive-reader"

// CreateArchiveReaderServiceAccount creates the ServiceAccount that
// CreateArchiveReaderPod's pod runs as. Callers should create it and
// register its cleanup immediately, before calling CreateArchiveReaderPod.
//
// The SA carries no RBAC bindings: the pod itself never calls the
// Kubernetes API so the SA only exists to give the pod an identity,
// since the openshift monitor tests flag pods running as the namespace's
// "default" service account.
func CreateArchiveReaderServiceAccount(ctx context.Context, kubeClient kubernetes.Interface, name string) error {
	sa := &corev1.ServiceAccount{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: InsightsNamespace,
		},
	}
	if _, err := kubeClient.CoreV1().ServiceAccounts(InsightsNamespace).Create(ctx, sa, metav1.CreateOptions{}); err != nil {
		return fmt.Errorf("failed to create archive reader service account %s/%s: %w", InsightsNamespace, name, err)
	}
	return nil
}

// DeleteArchiveReaderServiceAccount deletes the ServiceAccount created by
// CreateArchiveReaderServiceAccount, ignoring not-found errors.
func DeleteArchiveReaderServiceAccount(ctx context.Context, kubeClient kubernetes.Interface, name string) error {
	err := kubeClient.CoreV1().ServiceAccounts(InsightsNamespace).Delete(ctx, name, metav1.DeleteOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("failed to delete archive reader service account %s/%s: %w", InsightsNamespace, name, err)
	}
	return nil
}

// CreateArchiveReaderPod creates a short-lived pod in InsightsNamespace that
// mounts the named PVC read-only at mountPath, so the test can exec into it
// to read the recorded archive. name is used as both the pod's name and the
// name of the ServiceAccount it runs as, which must already exist (see
// CreateArchiveReaderServiceAccount).
//
// gatheringJob must be the Job returned by WaitForGatheringJobTerminal for
// the DataGather that owns pvcName. The PVC is ReadWriteOnce, and the
// gathering pod holds it mounted until that Job finishes (Complete or
// Failed); requiring a terminal Job here makes it impossible to call this
// before the gathering pod has released the volume. Whether the archive
// itself exists is not this function's concern -- callers should have
// already asserted that via the DataGather's DataRecorded condition.
//
// The pod's SecurityContext is set to the restricted-v2 baseline (non-root,
// no privilege escalation, all capabilities dropped, default seccomp) so it
// validates against the restricted-v2 SCC rather than anyuid, and carries
// the matching openshift.io/required-scc annotation.
func CreateArchiveReaderPod(
	ctx context.Context, kubeClient kubernetes.Interface, cfg *rest.Config, gatheringJob *batchv1.Job,
	name, pvcName, mountPath string, readyTimeout time.Duration,
) (*corev1.Pod, error) {
	if !jobTerminal(gatheringJob) {
		return nil, fmt.Errorf(
			"archive reader pod %s/%s requires a terminal gathering job, got: %#v", InsightsNamespace, name, gatheringJob,
		)
	}

	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: InsightsNamespace,
			Annotations: map[string]string{
				"openshift.io/required-scc": "restricted-v2",
			},
		},
		Spec: corev1.PodSpec{
			RestartPolicy:      corev1.RestartPolicyNever,
			ServiceAccountName: name,
			SecurityContext: &corev1.PodSecurityContext{
				RunAsNonRoot: ptr.To(true),
				SeccompProfile: &corev1.SeccompProfile{
					Type: corev1.SeccompProfileTypeRuntimeDefault,
				},
			},
			Containers: []corev1.Container{
				{
					Name:                     archiveReaderContainerName,
					Image:                    archiveReaderImage,
					Command:                  []string{"sh", "-c", "sleep 3600"},
					TerminationMessagePolicy: corev1.TerminationMessageFallbackToLogsOnError,
					SecurityContext: &corev1.SecurityContext{
						AllowPrivilegeEscalation: ptr.To(false),
						Capabilities: &corev1.Capabilities{
							Drop: []corev1.Capability{"ALL"},
						},
					},
					VolumeMounts: []corev1.VolumeMount{
						{Name: "archive", MountPath: mountPath, ReadOnly: true},
					},
				},
			},
			Volumes: []corev1.Volume{
				{
					Name: "archive",
					VolumeSource: corev1.VolumeSource{
						PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{
							ClaimName: pvcName,
							ReadOnly:  true,
						},
					},
				},
			},
		},
	}

	if _, err := kubeClient.CoreV1().Pods(InsightsNamespace).Create(ctx, pod, metav1.CreateOptions{}); err != nil {
		return nil, fmt.Errorf("failed to create archive reader pod %s/%s: %w", InsightsNamespace, name, err)
	}

	var latest *corev1.Pod
	err := wait.PollUntilContextTimeout(ctx, 2*time.Second, readyTimeout, true, func(ctx context.Context) (bool, error) {
		p, err := kubeClient.CoreV1().Pods(InsightsNamespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		latest = p
		return p.Status.Phase == corev1.PodRunning, nil
	})
	if err != nil {
		return latest, fmt.Errorf("archive reader pod %s/%s did not become Running: %w", InsightsNamespace, name, err)
	}

	// Phase turning Running only means the container process started; it
	// does not guarantee the kubelet's exec/attach serving path is up yet.
	// Poll with a real (cheap) exec until the pod actually accepts one,
	// instead of letting the first real exec from a caller race it.
	err = wait.PollUntilContextTimeout(ctx, 1*time.Second, readyTimeout, true, func(ctx context.Context) (bool, error) {
		_, err := execInPod(ctx, kubeClient, cfg, name, []string{"true"})
		return err == nil, nil
	})
	if err != nil {
		return latest, fmt.Errorf("archive reader pod %s/%s did not become exec-ready: %w", InsightsNamespace, name, err)
	}

	return latest, nil
}

// SetupArchiveReaderPod creates the ServiceAccount and pod needed to read an
// archive off pvcName, using name for both. It returns the created pod's
// name and a cleanup function that deletes both by name.
func SetupArchiveReaderPod(
	ctx context.Context, kubeClient kubernetes.Interface, cfg *rest.Config, gatheringJob *batchv1.Job,
	name, pvcName, mountPath string, readyTimeout time.Duration,
) (podName string, cleanup func(context.Context) error, err error) {
	cleanup = func(ctx context.Context) error {
		return errors.Join(
			DeleteArchiveReaderPod(ctx, kubeClient, name),
			DeleteArchiveReaderServiceAccount(ctx, kubeClient, name),
		)
	}

	if err := CreateArchiveReaderServiceAccount(ctx, kubeClient, name); err != nil {
		return "", cleanup, err
	}

	// Wait for the SA to be created before creating the ArchiveReaderPod
	err = wait.PollUntilContextTimeout(ctx, 1*time.Second, readyTimeout, true, func(ctx context.Context) (bool, error) {
		_, err := kubeClient.CoreV1().ServiceAccounts(InsightsNamespace).Get(ctx, name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return false, nil
		}
		return err == nil, err
	})
	if err != nil {
		return "", cleanup, fmt.Errorf("service account %s/%s did not become visible: %w", InsightsNamespace, name, err)
	}

	if _, err := CreateArchiveReaderPod(ctx, kubeClient, cfg, gatheringJob, name, pvcName, mountPath, readyTimeout); err != nil {
		return "", cleanup, err
	}

	return name, cleanup, nil
}

// execExchangeTimeout bounds a single exec round-trip (e.g. "ls") that isn't
// expected to move much data. ReadFileFromPod uses a larger, caller-supplied
// timeout instead, since archive sizes vary.
const execExchangeTimeout = 30 * time.Second

// jobTerminal reports whether job has a True JobComplete or JobFailed
// condition, i.e. it is the same check WaitForGatheringJobTerminal polls for.
func jobTerminal(job *batchv1.Job) bool {
	if job == nil {
		return false
	}
	for _, cond := range job.Status.Conditions {
		if cond.Status != corev1.ConditionTrue {
			continue
		}
		switch cond.Type {
		case batchv1.JobComplete, batchv1.JobFailed:
			return true
		}
	}
	return false
}

// DeleteArchiveReaderPod deletes the named helper pod created by
// CreateArchiveReaderPod, ignoring not-found errors.
func DeleteArchiveReaderPod(ctx context.Context, kubeClient kubernetes.Interface, name string) error {
	err := kubeClient.CoreV1().Pods(InsightsNamespace).Delete(ctx, name, metav1.DeleteOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("failed to delete archive reader pod %s/%s: %w", InsightsNamespace, name, err)
	}

	return nil
}

// FindNewestArchive lists mountPath inside the named pod and returns the name
// of the most recent "insights-*.tar.gz" file found there.
func FindNewestArchive(
	ctx context.Context, kubeClient kubernetes.Interface, cfg *rest.Config, podName, mountPath string,
) (string, error) {
	execCtx, cancel := context.WithTimeout(ctx, execExchangeTimeout)
	defer cancel()

	// -t sorts by modification time, newest first; -1 forces one name per
	// line. The loop below then returns the first insights-*.tar.gz match,
	// i.e. the most recently modified archive.
	out, err := execInPod(execCtx, kubeClient, cfg, podName, []string{"ls", "-1", "-t", mountPath})
	if err != nil {
		return "", fmt.Errorf("failed to list %s in pod %s/%s: %w", mountPath, InsightsNamespace, podName, err)
	}

	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		name := strings.TrimSpace(line)
		if strings.HasPrefix(name, "insights-") && strings.HasSuffix(name, ".tar.gz") {
			return name, nil
		}
	}

	return "", fmt.Errorf("no insights-*.tar.gz archive found in %s", mountPath)
}

// ReadFileFromPod exec's "cat" on the given path inside the named pod and
// returns its raw contents. timeout should account for the file's expected
// size: a real insights archive can be several MB, which can take longer
// than a short fixed timeout to stream over the exec connection.
func ReadFileFromPod(
	ctx context.Context, kubeClient kubernetes.Interface, cfg *rest.Config, podName, path string, timeout time.Duration,
) ([]byte, error) {
	execCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	out, err := execInPod(execCtx, kubeClient, cfg, podName, []string{"cat", path})
	if err != nil {
		return nil, fmt.Errorf("failed to read %s from pod %s/%s: %w", path, InsightsNamespace, podName, err)
	}
	return out, nil
}

// execInPod runs command in the archive reader container, bounded by ctx
// (the caller is expected to attach a timeout appropriate to the command).
func execInPod(
	ctx context.Context, kubeClient kubernetes.Interface, cfg *rest.Config, podName string, command []string,
) ([]byte, error) {
	req := kubeClient.CoreV1().RESTClient().Post().
		Resource("pods").
		Namespace(InsightsNamespace).
		Name(podName).
		SubResource("exec").
		VersionedParams(&corev1.PodExecOptions{
			Container: archiveReaderContainerName,
			Command:   command,
			Stdout:    true,
			Stderr:    true,
		}, scheme.ParameterCodec)

	executor, err := remotecommand.NewSPDYExecutor(cfg, "POST", req.URL())
	if err != nil {
		return nil, fmt.Errorf("failed to initialize SPDY executor: %w", err)
	}

	var stdout, stderr bytes.Buffer
	if err := executor.StreamWithContext(ctx, remotecommand.StreamOptions{
		Stdout: &stdout,
		Stderr: &stderr,
	}); err != nil {
		return nil, fmt.Errorf("exec %v failed: %w (stderr: %s)", command, err, stderr.String())
	}

	return stdout.Bytes(), nil
}
