package gathering

import (
	"context"
	"time"

	g "github.com/onsi/ginkgo/v2"
	o "github.com/onsi/gomega"
	configv1 "github.com/openshift/api/config/v1"
	insightsv1 "github.com/openshift/api/insights/v1"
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
	// shared checks below are assertion enough.
	checkArchive func(archive *testutil.Archive)
	// checkDataGather inspects the periodic DataGather the operator created
	// for this case, to make sure that the gathering config was correctly applied.
	checkDataGather func(dg *insightsv1.DataGather)
}

var archiveCases = []archiveCase{
	{
		name: "produces a non-empty archive when gatherers.mode is All",
		gatherConfig: configv1.GatherConfig{
			Gatherers: configv1.Gatherers{Mode: configv1.GatheringModeAll},
		},
		checkDataGather: func(dg *insightsv1.DataGather) {
			o.Expect(dg.Spec.Gatherers.Mode).To(o.Equal(insightsv1.GatheringModeAll),
				"expected the All gatherers mode to be carried over to the DataGather spec")
		},
		checkArchive: func(archive *testutil.Archive) {
			const versionFilePath = "config/version.json"
			_, found := archive.FindFile(versionFilePath)
			o.Expect(found).To(o.BeTrue(),
				"expected %s to be present in the archive when all gatherers run, files: %v",
				versionFilePath, archive.Files())
		},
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
		checkDataGather: func(dg *insightsv1.DataGather) {
			o.Expect(dg.Spec.Gatherers.Mode).To(o.Equal(insightsv1.GatheringModeCustom),
				"expected the Custom gatherers mode to be carried over to the DataGather spec")
			o.Expect(dg.Spec.Gatherers.Custom.Configs).To(o.ContainElement(
				insightsv1.GathererConfig{
					Name:  versionGathererName,
					State: insightsv1.GathererStateDisabled,
				}),
				"expected %s to be disabled in the DataGather spec, got: %v",
				versionGathererName, dg.Spec.Gatherers.Custom.Configs)

			// Distinguish "the gatherer was disabled" from "the gatherer ran
			// and failed": a failed run would also leave config/version.json
			// out of the archive.
			for _, gs := range dg.Status.Gatherers {
				o.Expect(gs.Name).NotTo(o.Equal(versionGathererName),
					"expected no status entry for the disabled gatherer %s, but it reported conditions: %v",
					versionGathererName, gs.Conditions)
			}
			o.Expect(dg.Status.Gatherers).NotTo(o.BeEmpty(),
				"expected other gatherers to have run and reported status")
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
		checkDataGather: func(dg *insightsv1.DataGather) {
			o.Expect(dg.Spec.DataPolicy).To(
				o.ContainElement(insightsv1.DataPolicyOptionObfuscateNetworking),
				"expected ObfuscateNetworking to be carried over to the DataGather spec, got: %v",
				dg.Spec.DataPolicy)
		},
		checkArchive: func(archive *testutil.Archive) {
			const infrastructureFilePath = "config/infrastructure.json"
			infrastructureJSON, found := archive.FindFile(infrastructureFilePath)
			o.Expect(found).To(o.BeTrue(), "expected %s to be present in the archive, files: %v",
				infrastructureFilePath, archive.Files())
			// The NetworkAnonymizer registers both the API server hostname
			// ("api.<baseDomain>" -> <CLUSTER_DOMAIN_HOST>) and the cluster base
			// domain (-> <CLUSTER_BASE_DOMAIN>) as sensitive values, and the base
			// domain is a suffix of the API hostname. Either may be substituted
			// first, so apiServerURL is obfuscated either as <CLUSTER_DOMAIN_HOST>
			// or as "api.<CLUSTER_BASE_DOMAIN>". Both forms replace the live
			// domain, so accept either.
			obfuscatedViaBaseDomain := "api." + clusterBaseDomainPlaceholder
			o.Expect(string(infrastructureJSON)).To(o.SatisfyAny(
				o.ContainSubstring(clusterDomainHostPlaceholder),
				o.ContainSubstring(obfuscatedViaBaseDomain),
			),
				"expected %s's apiServerURL to be obfuscated to %s or %s, got: %s",
				infrastructureFilePath, clusterDomainHostPlaceholder,
				obfuscatedViaBaseDomain, string(infrastructureJSON))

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

		// Shorten the operator's reporting interval before anything else:
		// it drives the loops that update the ClusterOperator status. Without
		// this, the test would have to wait almost 15 minutes before the
		// ClusterOperator conditions are worth checking.
		restoreInterval, err := testutil.SetShortReportingInterval(ctx, clients.Kube)
		g.DeferCleanup(func(ctx context.Context) {
			if restoreInterval != nil {
				o.Expect(restoreInterval(ctx)).To(o.Succeed())
			}
		})
		o.Expect(err).NotTo(o.HaveOccurred())

		original, err := testutil.SetGatherersMode(ctx, clients.Config, configv1.GatheringModeNone)
		// Register the restore before asserting on err: the Update may have
		// been applied server-side even if it reported an error, and leaving
		// gathering disabled would poison the rest of the run.
		g.DeferCleanup(func(ctx context.Context) {
			o.Expect(testutil.RestoreInsightsDataGather(ctx, clients.Config, original)).To(o.Succeed())
		})
		o.Expect(err).NotTo(o.HaveOccurred())

		_, podCreatedAt, err := testutil.RestartOperatorPod(ctx, clients.Kube, 3*time.Minute)
		o.Expect(err).NotTo(o.HaveOccurred())

		// Wait for the operator to actively report that gathering is off
		// before asserting that nothing was created. With the shortened
		// interval the operator's startup path is bounded at roughly a
		// minute (25s isRunning poll, then at most a 75s fallback delay), so
		// 4 minutes is generous without making a failure slow to surface.
		err = testutil.WaitForGatheringDisabledCondition(ctx, clients.Config, podCreatedAt, 4*time.Minute)
		o.Expect(err).NotTo(o.HaveOccurred(),
			"the operator should report RemoteConfigurationAvailable=False/GatheringDisabled while gatherers mode is None")

		err = testutil.ConsistentlyNoPeriodicDataGather(ctx, clients.Insights, podCreatedAt, 1*time.Minute)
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
			// Register the restore before asserting on err: see the None
			// spec above.
			g.DeferCleanup(func(ctx context.Context) {
				o.Expect(testutil.RestoreInsightsDataGather(ctx, clients.Config, original)).To(o.Succeed())
			})
			o.Expect(err).NotTo(o.HaveOccurred())

			_, podCreatedAt, err := testutil.RestartOperatorPod(ctx, clients.Kube, 3*time.Minute)
			o.Expect(err).NotTo(o.HaveOccurred())

			dg, err := testutil.WaitForNewPeriodicDataGather(ctx, clients.Insights, podCreatedAt, 3*time.Minute)
			o.Expect(err).NotTo(o.HaveOccurred())
			dgName := dg.Name

			// Copying the InsightsDataGather gatherConfig into the DataGather
			// spec is the operator behaviour under test here
			o.Expect(dg.Spec.Storage.Type).To(o.Equal(insightsv1.StorageTypePersistentVolume),
				"expected the DataGather to use PersistentVolume storage")
			o.Expect(dg.Spec.Storage.PersistentVolume.Claim.Name).To(o.Equal(pvcName),
				"expected the DataGather to reference the test PVC")
			g.DeferCleanup(func(ctx context.Context) {
				o.Expect(testutil.DeleteDataGather(ctx, clients.Insights, dgName)).To(o.Succeed())
			})
			// Delete the Job explicitly so the pod releases the PVC
			// before the PVC cleanup above runs.
			g.DeferCleanup(func(ctx context.Context) {
				o.Expect(testutil.DeleteGatheringJob(ctx, clients.Kube, dgName)).To(o.Succeed())
			})

			readerPodName := "test-archive-reader-" + runSuffix
			dg, archive, cleanupReaderPod, err := testutil.ReadArchiveFromPVC(
				ctx, clients.Kube, clients.Insights, clients.RestConfig, dgName, pvcName, readerPodName,
			)
			g.DeferCleanup(func(ctx context.Context) {
				if cleanupReaderPod != nil {
					o.Expect(cleanupReaderPod(ctx)).To(o.Succeed())
				}
			})
			o.Expect(err).NotTo(o.HaveOccurred())
			o.Expect(dg.Status.StartTime).NotTo(o.BeNil(), "StartTime should be set")
			o.Expect(archive.Files()).NotTo(o.BeEmpty(), "expected the archive to contain files")

			if c.checkDataGather != nil {
				c.checkDataGather(dg)
			}
			if c.checkArchive != nil {
				c.checkArchive(archive)
			}
		})
	}
})
