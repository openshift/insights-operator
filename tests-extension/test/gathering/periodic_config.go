package gathering

import (
	"context"
	"time"

	g "github.com/onsi/ginkgo/v2"
	o "github.com/onsi/gomega"
	configv1 "github.com/openshift/api/config/v1"
	utilrand "k8s.io/apimachinery/pkg/util/rand"

	testutil "github.com/openshift/insights-operator/tests-extension/test/util"
)

// disabledVersionFilePath is where the "config/version" record would land in
// the archive if the "clusterconfig/version" gatherer ran. See
// pkg/gatherers/clusterconfig/gather_cluster_version.go and
// docs/insights-archive-sample/config/version.json.
const disabledVersionFilePath = "config/version.json"

// versionGathererName is the gatherer's "{gatherer}/{function}" Config ID, as
// documented in docs/gathered-data.md under ClusterVersion. It always runs
// and produces disabledVersionFilePath on any real OpenShift cluster, which
// makes it a safe, deterministic choice for a disable-and-verify-absent test.
const versionGathererName = "clusterconfig/version"

var _ = g.Describe("[sig-insights][Feature:Gathering] periodic gathering configuration", func() {
	g.It("does not create a periodic DataGather when gatherers mode is None", func() {
		ctx := context.Background()
		clients := testutil.Get()

		original, err := testutil.SetGatherersMode(ctx, clients.Config, configv1.GatheringModeNone)
		o.Expect(err).NotTo(o.HaveOccurred())
		g.DeferCleanup(func(ctx context.Context) {
			o.Expect(testutil.RestoreInsightsDataGather(ctx, clients.Config, original)).To(o.Succeed())
		})

		since := time.Now()
		_, err = testutil.RestartOperatorPod(ctx, clients.Kube, 3*time.Minute)
		o.Expect(err).NotTo(o.HaveOccurred())

		err = testutil.ConsistentlyNoPeriodicDataGather(ctx, clients.Insights, since, 1*time.Minute)
		o.Expect(err).NotTo(o.HaveOccurred(),
			"no periodic DataGather should be created while gatherers mode is None")
	})

	g.It("omits a disabled gatherer's data from the periodic gathering archive", func() {
		ctx := context.Background()
		clients := testutil.Get()
		if !clients.HasDefaultStorageClass {
			g.Skip("cluster has no default StorageClass, the PVC used by this test would never bind")
		}
		cfg := clients.RestConfig

		runSuffix := utilrand.String(5)

		pvcName := "test-periodic-pvc-" + runSuffix
		_, err := testutil.CreatePVC(ctx, clients.Kube, pvcName, "1Gi")
		o.Expect(err).NotTo(o.HaveOccurred())
		g.DeferCleanup(func(ctx context.Context) {
			o.Expect(testutil.DeletePVC(ctx, clients.Kube, pvcName)).To(o.Succeed())
		})

		original, err := testutil.DisableGathererWithPVCStorage(ctx, clients.Config, versionGathererName, pvcName)
		o.Expect(err).NotTo(o.HaveOccurred())
		g.DeferCleanup(func(ctx context.Context) {
			o.Expect(testutil.RestoreInsightsDataGather(ctx, clients.Config, original)).To(o.Succeed())
		})

		since := time.Now()
		_, err = testutil.RestartOperatorPod(ctx, clients.Kube, 3*time.Minute)
		o.Expect(err).NotTo(o.HaveOccurred())

		dg, err := testutil.WaitForNewPeriodicDataGather(ctx, clients.Insights, since, 3*time.Minute)
		o.Expect(err).NotTo(o.HaveOccurred())
		g.DeferCleanup(func(ctx context.Context) {
			o.Expect(testutil.DeleteDataGather(ctx, clients.Insights, dg.Name)).To(o.Succeed())
		})
		// Delete the Job explicitly so the pod releases the PVC
		// before the PVC cleanup above runs.
		g.DeferCleanup(func(ctx context.Context) {
			o.Expect(testutil.DeleteGatheringJob(ctx, clients.Kube, dg.Name)).To(o.Succeed())
		})

		gatheringJob, err := testutil.WaitForGatheringJobTerminal(ctx, clients.Kube, dg.Name, 10*time.Minute)
		o.Expect(err).NotTo(o.HaveOccurred())

		dg, err = testutil.WaitForDataGatherRecorded(ctx, clients.Insights, dg.Name, 10*time.Minute)
		o.Expect(err).NotTo(o.HaveOccurred())
		o.Expect(dg.Status.StartTime).NotTo(o.BeNil(), "StartTime should be set")

		_, err = testutil.WaitForPVCBound(ctx, clients.Kube, pvcName, 5*time.Minute)
		o.Expect(err).NotTo(o.HaveOccurred())

		readerPodName := "test-archive-reader-" + runSuffix
		_, err = testutil.CreateArchiveReaderPod(
			ctx, clients.Kube, cfg, gatheringJob, readerPodName, pvcName, testutil.DefaultPVCMountPath, 5*time.Minute,
		)
		o.Expect(err).NotTo(o.HaveOccurred())
		g.DeferCleanup(func(ctx context.Context) {
			o.Expect(testutil.DeleteArchiveReaderPod(ctx, clients.Kube, readerPodName)).To(o.Succeed())
		})

		archiveName, err := testutil.FindNewestArchive(ctx, clients.Kube, cfg, readerPodName, testutil.DefaultPVCMountPath)
		o.Expect(err).NotTo(o.HaveOccurred())

		archivePath := testutil.DefaultPVCMountPath + "/" + archiveName
		archiveBytes, err := testutil.ReadFileFromPod(ctx, clients.Kube, cfg, readerPodName, archivePath, 2*time.Minute)
		o.Expect(err).NotTo(o.HaveOccurred())

		archive, err := testutil.OpenArchive(archiveBytes)
		o.Expect(err).NotTo(o.HaveOccurred())

		o.Expect(archive.Files()).NotTo(o.BeEmpty(), "expected the archive to contain files")

		_, found := archive.FindFile(disabledVersionFilePath)
		o.Expect(found).To(o.BeFalse(),
			"expected %s to be absent from the archive since %s was disabled, files: %v",
			disabledVersionFilePath, versionGathererName, archive.Files())
	})
})
