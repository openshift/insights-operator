package util

import (
	"context"
	"fmt"
	"time"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	insightsv1 "github.com/openshift/api/insights/v1"
	insightsclientset "github.com/openshift/client-go/insights/clientset/versioned"
)

// ReadArchiveFromPVC waits for the named DataGather's gathering Job to finish
// and for the DataGather to record its archive, then reads the newest archive
// off pvcName (which the DataGather's storage must already point at) using a
// short-lived reader pod named readerPodName. It returns the recorded
// DataGather, the parsed archive.
//
// Callers are responsible for creating dataGatherName/pvcName beforehand and
// registering their own cleanup (DeleteDataGather, DeleteGatheringJob,
// DeletePVC).
func ReadArchiveFromPVC(
	ctx context.Context, kubeClient kubernetes.Interface, insightsClient insightsclientset.Interface,
	cfg *rest.Config, dataGatherName, pvcName, readerPodName string,
) (dg *insightsv1.DataGather, archive *Archive, cleanupReaderPod func(context.Context) error, err error) {
	gatheringJob, err := WaitForGatheringJobTerminal(ctx, kubeClient, dataGatherName, 10*time.Minute)
	if err != nil {
		return nil, nil, nil, err
	}

	dg, err = WaitForDataGatherRecorded(ctx, insightsClient, dataGatherName, 10*time.Minute)
	if err != nil {
		return nil, nil, nil, err
	}

	if _, err := WaitForPVCBound(ctx, kubeClient, pvcName, 5*time.Minute); err != nil {
		return nil, nil, nil, err
	}

	_, cleanupReaderPod, err = SetupArchiveReaderPod(
		ctx, kubeClient, cfg, gatheringJob, readerPodName, pvcName, DefaultPVCMountPath, 5*time.Minute,
	)
	if err != nil {
		return nil, nil, cleanupReaderPod, err
	}

	archiveName, err := FindNewestArchive(ctx, kubeClient, cfg, readerPodName, DefaultPVCMountPath)
	if err != nil {
		return nil, nil, cleanupReaderPod, err
	}

	archivePath := fmt.Sprintf("%s/%s", DefaultPVCMountPath, archiveName)
	archiveBytes, err := ReadFileFromPod(ctx, kubeClient, cfg, readerPodName, archivePath, 2*time.Minute)
	if err != nil {
		return nil, nil, cleanupReaderPod, err
	}

	archive, err = OpenArchive(archiveBytes)
	if err != nil {
		return nil, nil, cleanupReaderPod, err
	}

	return dg, archive, cleanupReaderPod, nil
}
