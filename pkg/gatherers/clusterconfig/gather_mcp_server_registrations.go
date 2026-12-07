package clusterconfig

import (
	"context"

	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/dynamic"

	"github.com/openshift/insights-operator/pkg/record"
)

type mcpServerRegistration struct {
	Namespace                  string   `json:"namespace"`
	Name                       string   `json:"name"`
	UsedProtocolVersions       []string `json:"usedProtocolVersions,omitempty"`
	DiscoveredProtocolVersions []string `json:"discoveredProtocolVersions,omitempty"`
}

// GatherMCPServerRegistrations Collects MCPServerRegistration resources from the MCP Gateway
// (Red Hat Connectivity Link) across all namespaces. For each resource, the namespace, resource
// name, and the MCP protocol versions used by clients and discovered on upstream servers are
// collected.
//
// ### API Reference
// - https://github.com/Kuadrant/mcp-gateway/blob/main/api/v1/types.go
//
// ### Sample data
// - docs/insights-archive-sample/config/mcp.kuadrant.io/mcpserverregistrations.json
//
// ### Location in archive
// - `config/mcp.kuadrant.io/mcpserverregistrations.json`
//
// ### Config ID
// `clusterconfig/mcp_server_registrations`
//
// ### Released version
// - 5.2
//
// ### Backported versions
// None
//
// ### Changes
// None
func (g *Gatherer) GatherMCPServerRegistrations(ctx context.Context) ([]record.Record, []error) {
	dynamicClient, err := dynamic.NewForConfig(g.gatherKubeConfig)
	if err != nil {
		return nil, []error{err}
	}

	return gatherMCPServerRegistrations(ctx, dynamicClient)
}

func gatherMCPServerRegistrations(ctx context.Context, dynamicClient dynamic.Interface) ([]record.Record, []error) {
	mcpServerRegistrationList, err := dynamicClient.Resource(mcpServerRegistrationGVR).Namespace("").List(ctx, metav1.ListOptions{})
	if errors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, []error{err}
	}
	if len(mcpServerRegistrationList.Items) == 0 {
		return nil, nil
	}

	registrations := make([]mcpServerRegistration, 0, len(mcpServerRegistrationList.Items))
	for i := range mcpServerRegistrationList.Items {
		item := &mcpServerRegistrationList.Items[i]
		reg := mcpServerRegistration{
			Namespace: item.GetNamespace(),
			Name:      item.GetName(),
		}
		if v, _, err := unstructured.NestedStringSlice(item.Object, "status", "usedProtocolVersions"); err == nil {
			reg.UsedProtocolVersions = v
		}
		if v, _, err := unstructured.NestedStringSlice(item.Object, "status", "discoveredProtocolVersions"); err == nil {
			reg.DiscoveredProtocolVersions = v
		}
		registrations = append(registrations, reg)
	}

	return []record.Record{{
		Name: "config/mcp.kuadrant.io/mcpserverregistrations",
		Item: record.JSONMarshaller{Object: registrations},
	}}, nil
}
