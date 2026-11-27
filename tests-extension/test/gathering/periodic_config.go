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

// versionGathererName is the gatherer's "{gatherer}/{function}" Config ID
// used to check if disabling the specific gatherer works.
const versionGathererName = "clusterconfig/version"

// clusterDomainHostPlaceholder and clusterBaseDomainPlaceholder are the fixed
// literal strings the NetworkAnonymizer substitutes in place of the live API
// server.
const (
	clusterDomainHostPlaceholder = "<CLUSTER_DOMAIN_HOST>"
	clusterBaseDomainPlaceholder = "<CLUSTER_BASE_DOMAIN>"
)

// archiveCase describes one full InsightsDataGather gatherConfig to apply
// before restarting the operator pod.
type archiveCase struct {
	// name is the ginkgo entry description.
	name string
	// gatherConfig is applied (with Storage filled in) to the
	// InsightsDataGather CR's spec.gatherConfig.
	gatherConfig configv1.GatherConfig
	// checkArchive inspects the archive produced under gatherConfig and
	// should call o.Expect / fail the spec on mismatch. May be nil if the
	// shared non-empty-archive check below is assertion enough.
	checkArchive func(archive *testutil.Archive)
}

var archiveCases = []archiveCase{
	{
		name: "produces a non-empty archive when gatherers.mode is All",
		gatherConfig: configv1.GatherConfig{
			Gatherers: configv1.Gatherers{Mode: configv1.GatheringModeAll},
		},
		// checkArchive is intentionally omitted: the shared non-empty-archive
		// assertion below is enough.
	},
	{
		name: "omits a disabled gatherer's data from the periodic gathering archive",
		gatherConfig: configv1.GatherConfig{
			Gatherers: configv1.Gatherers{
				Mode: configv1.GatheringModeCustom,
				Custom: configv1.Custom{
					Configs: []configv1.GathererConfig{
						{Name: versionGathererName, State: configv1.GathererStateDisabled},
					},
				},
			},
		},
		checkArchive: func(archive *testutil.Archive) {
			// "config/version.json" is where the "config/version" record
			// would land if versionGathererName ran. See
			// pkg/gatherers/clusterconfig/gather_cluster_version.go and
			// docs/insights-archive-sample/config/version.json.
			const versionFilePath = "config/version.json"
			_, found := archive.FindFile(versionFilePath)
			o.Expect(found).To(o.BeFalse(),
				"expected %s to be absent from the archive since %s was disabled, files: %v",
				versionFilePath, versionGathererName, archive.Files())
		},
	},
	{
		name: "obfuscates the API server hostname and cluster base domain in the periodic gathering archive when ObfuscateNetworking is set",
		gatherConfig: configv1.GatherConfig{
			Gatherers:  configv1.Gatherers{Mode: configv1.GatheringModeAll},
			DataPolicy: []configv1.DataPolicyOption{configv1.DataPolicyOptionObfuscateNetworking},
		},
		checkArchive: func(archive *testutil.Archive) {
			const infrastructureFilePath = "config/infrastructure.json"
			infrastructureJSON, found := archive.FindFile(infrastructureFilePath)
			o.Expect(found).To(o.BeTrue(), "expected %s to be present in the archive, files: %v",
				infrastructureFilePath, archive.Files())
			o.Expect(string(infrastructureJSON)).To(o.ContainSubstring(clusterDomainHostPlaceholder),
				"expected %s's apiServerURL to be obfuscated to %s, got: %s",
				infrastructureFilePath, clusterDomainHostPlaceholder, string(infrastructureJSON))

			// config/ingress.json's spec.domain is recorded with no
			// anonymization at all by GatherClusterIngress (see
			// pkg/gatherers/clusterconfig/gather_cluster_ingress.go), so the
			// live base domain only disappears here if the generic
			// NetworkAnonymizer replaced it with the fixed
			// clusterBaseDomainPlaceholder.
			const ingressFilePath = "config/ingress.json"
			ingressJSON, found := archive.FindFile(ingressFilePath)
			o.Expect(found).To(o.BeTrue(), "expected %s to be present in the archive, files: %v",
				ingressFilePath, archive.Files())
			o.Expect(string(ingressJSON)).To(o.ContainSubstring(clusterBaseDomainPlaceholder),
				"expected %s's domain to be obfuscated to %s, got: %s",
				ingressFilePath, clusterBaseDomainPlaceholder, string(ingressJSON))
		},
	},
}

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

	for _, c := range archiveCases {
		g.It(c.name, func() {
			ctx := context.Background()
			clients := testutil.Get()
			if !clients.HasDefaultStorageClass {
				g.Skip("cluster has no default StorageClass, the PVC used by this test would never bind")
			}

			runSuffix := utilrand.String(5)

			pvcName := "test-periodic-pvc-" + runSuffix
			_, err := testutil.CreatePVC(ctx, clients.Kube, pvcName, "1Gi")
			o.Expect(err).NotTo(o.HaveOccurred())
			g.DeferCleanup(func(ctx context.Context) {
				o.Expect(testutil.DeletePVC(ctx, clients.Kube, pvcName)).To(o.Succeed())
			})

			original, err := testutil.ApplyGatherConfigWithPVCStorage(ctx, clients.Config, c.gatherConfig, pvcName)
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

			readerPodName := "test-archive-reader-" + runSuffix
			g.DeferCleanup(func(ctx context.Context) {
				o.Expect(testutil.DeleteArchiveReaderPod(ctx, clients.Kube, readerPodName)).To(o.Succeed())
			})

			dg, archive, err := testutil.ReadArchiveFromPVC(ctx, clients.Kube, clients.Insights, clients.RestConfig, dg.Name, pvcName, readerPodName)
			o.Expect(err).NotTo(o.HaveOccurred())
			o.Expect(dg.Status.StartTime).NotTo(o.BeNil(), "StartTime should be set")
			o.Expect(archive.Files()).NotTo(o.BeEmpty(), "expected the archive to contain files")

			if c.checkArchive != nil {
				c.checkArchive(archive)
			}
		})
	}
})
