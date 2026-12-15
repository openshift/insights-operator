package clusterconfig

import (
	registryv1 "github.com/openshift/api/imageregistry/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
)

const (
	// introduced by GatherAggregatedInstances gatherer
	monitoringNamespace string = "openshift-monitoring"

	// API groups shared by several GroupVersionResource definitions
	machineAPIGroup            = "machine.openshift.io"
	machineConfigAPIGroup      = "machineconfiguration.openshift.io"
	operatorsAPIGroup          = "operators.coreos.com"
	kserveAPIGroup             = "serving.kserve.io"
	openstackCoreAPIGroup      = "core.openstack.org"
	openstackDataplaneAPIGroup = "dataplane.openstack.org"
	nmstateAPIGroup            = "nmstate.io"
	maasAPIGroup               = "maas.opendatahub.io"
	datahubAPIGroup            = "installers.datahub.sap.com"

	// Resource names shared by several GroupVersionResource definitions.
	// These name Kubernetes resources and are deliberately distinct from the
	// gatherer names in clusterconfig_gatherer.go, which merely look alike.
	kubeletConfigsResource      = "kubeletconfigs"
	subscriptionsResource       = "subscriptions"
	multiClusterHubsResource    = "multiclusterhubs"
	nodeNetConfPoliciesResource = "nodenetworkconfigurationpolicies"
	nodeNetStatesResource       = "nodenetworkstates"
)

// lastAppliedConfigurationField is the metadata annotation stripped by the
// OpenStack gatherers before recording an object.
var lastAppliedConfigurationField = []string{
	"metadata", "annotations", "kubectl.kubernetes.io/last-applied-configuration",
}

// Unstructured field names reused by the machine and machineset anonymizers.
const (
	providerSpecField     = "providerSpec"
	availabilityZoneField = "availabilityZone"
	namespacesField       = "namespaces"
)

var (
	registryScheme = runtime.NewScheme()
	// logMaxLines sets maximum number of lines of the log file
	logMaxTailLines = int64(100)
	// logMaxLongTailLines sets maximum number of lines of the long log file
	logMaxLongTailLines = int64(2000)
	// logLinesOffset sets the maximum offset if a stacktrace message was found in the logs
	logLinesOffset              = 20
	logStackTraceMaxLines       = 40
	logStackTraceBeginningLimit = 35
	logStackTraceEndLimit       = 5
	// logNodeUnit sets the journal unit to be used to collect the node logs (options: kubelet or crio)
	logNodeUnit = "kubelet"
	// logNodeMaxTailLines sets the maximum number of lines to be fetched
	logNodeMaxTailLines = 1000
	// logNodeMaxLines sets the maximum number of lines of the node log to be stored per node
	logNodeMaxLines = 50

	defaultNamespaces = []string{"default", "kube-system", "kube-public", "openshift"}
	// Namespaces to monitor for revisioned ConfigMap and Secret objects counts.
	revisionedObjectNamespaces  = []string{"openshift-kube-apiserver"}
	datahubGroupVersionResource = schema.GroupVersionResource{
		Group: datahubAPIGroup, Version: "v1alpha1", Resource: "datahubs",
	}
	machinesGVR = schema.GroupVersionResource{
		Group: machineAPIGroup, Version: "v1beta1", Resource: "machines",
	}
	machineConfigGroupVersionResource = schema.GroupVersionResource{
		Group: machineConfigAPIGroup, Version: "v1", Resource: "machineconfigs",
	}
	kubeletGroupVersionResource = schema.GroupVersionResource{
		Group: machineConfigAPIGroup, Version: "v1", Resource: kubeletConfigsResource,
	}
	machineHeatlhCheckGVR = schema.GroupVersionResource{
		Group: machineAPIGroup, Version: "v1beta1", Resource: "machinehealthchecks",
	}
	machineAutoScalerGvr = schema.GroupVersionResource{
		Group: "autoscaling.openshift.io", Version: "v1beta1", Resource: "machineautoscalers",
	}
	openshiftLoggingResource = schema.GroupVersionResource{
		Group: "logging.openshift.io", Version: "v1", Resource: "clusterloggings",
	}
	lokiStackResource = schema.GroupVersionResource{
		Group: "loki.grafana.com", Version: "v1", Resource: "lokistacks",
	}
	clusterLogForwarderResource = schema.GroupVersionResource{
		Group: "observability.openshift.io", Version: "v1", Resource: "clusterlogforwarders",
	}
	storageClusterResource = schema.GroupVersionResource{
		Group: "ocs.openshift.io", Version: "v1", Resource: "storageclusters",
	}
	cephClustereResource = schema.GroupVersionResource{
		Group: "ceph.rook.io", Version: "v1", Resource: "cephclusters",
	}
	jaegerResource = schema.GroupVersionResource{
		Group: "jaegertracing.io", Version: "v1", Resource: "jaegers",
	}
	openTelemetryCollectorResource = schema.GroupVersionResource{
		Group: "opentelemetry.io", Version: "v1beta1", Resource: "opentelemetrycollectors",
	}
	nodeFeatureResource = schema.GroupVersionResource{
		Group: "nfd.k8s-sigs.io", Version: "v1alpha1", Resource: "nodefeatures",
	}
	costManagementMetricsConfigResource = schema.GroupVersionResource{
		Group: "costmanagement-metrics-cfg.openshift.io", Version: "v1beta1", Resource: "costmanagementmetricsconfigs",
	}
	operatorGVR = schema.GroupVersionResource{
		Group: operatorsAPIGroup, Version: "v1", Resource: "operators",
	}
	clusterServiceVersionGVR = schema.GroupVersionResource{
		Group:    operatorsAPIGroup,
		Version:  "v1alpha1",
		Resource: "clusterserviceversions",
	}
	oscpGroupVersionResource = schema.GroupVersionResource{
		Group: openstackCoreAPIGroup, Version: "v1beta1", Resource: "openstackcontrolplanes",
	}
	osdpdGroupVersionResource = schema.GroupVersionResource{
		Group: openstackDataplaneAPIGroup, Version: "v1beta1", Resource: "openstackdataplanedeployments",
	}
	osdpnsGroupVersionResource = schema.GroupVersionResource{
		Group: openstackDataplaneAPIGroup, Version: "v1beta1", Resource: "openstackdataplanenodesets",
	}
	osvGroupVersionResource = schema.GroupVersionResource{
		Group: openstackCoreAPIGroup, Version: "v1beta1", Resource: "openstackversions",
	}
	subscriptionVersionResource = schema.GroupVersionResource{
		Group:    operatorsAPIGroup,
		Version:  "v1alpha1",
		Resource: subscriptionsResource,
	}
	controlPlaneMachineSetVersionResource = schema.GroupVersionResource{
		Group:    machineAPIGroup,
		Version:  "v1",
		Resource: "controlplanemachinesets",
	}

	nodeNetConfPoliciesV1GVR = schema.GroupVersionResource{Group: nmstateAPIGroup, Version: "v1", Resource: nodeNetConfPoliciesResource}
	nodeNetStatesV1Beta1GVR  = schema.GroupVersionResource{Group: nmstateAPIGroup, Version: "v1beta1", Resource: nodeNetStatesResource}
	multiClusterEngineGVR    = schema.GroupVersionResource{
		Group: "multicluster.openshift.io", Version: "v1", Resource: "multiclusterengines",
	}
	multiClusterHubGVR = schema.GroupVersionResource{
		Group: "operator.open-cluster-management.io", Version: "v1", Resource: multiClusterHubsResource,
	}
	maasModelRefGVR          = schema.GroupVersionResource{Group: maasAPIGroup, Version: "v1alpha1", Resource: "maasmodelrefs"}
	inferenceServiceGVR      = schema.GroupVersionResource{Group: kserveAPIGroup, Version: "v1beta1", Resource: "inferenceservices"}
	externalModelGVR         = schema.GroupVersionResource{Group: maasAPIGroup, Version: "v1alpha1", Resource: "externalmodels"}
	servingRuntimeGVR        = schema.GroupVersionResource{Group: kserveAPIGroup, Version: "v1alpha1", Resource: "servingruntimes"}
	clusterServingRuntimeGVR = schema.GroupVersionResource{
		Group: kserveAPIGroup, Version: "v1alpha1", Resource: "clusterservingruntimes",
	}
	llmInferenceServiceGVR = schema.GroupVersionResource{Group: kserveAPIGroup, Version: "v1alpha1", Resource: "llminferenceservices"}
)

func init() { //nolint: gochecknoinits
	utilruntime.Must(registryv1.SchemeBuilder.AddToScheme(registryScheme))
}
