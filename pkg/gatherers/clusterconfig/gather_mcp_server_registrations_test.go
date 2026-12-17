package clusterconfig

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	dynamicfake "k8s.io/client-go/dynamic/fake"

	"github.com/openshift/insights-operator/pkg/record"
)

func newFakeMCPServerRegistrationClient() *dynamicfake.FakeDynamicClient {
	return dynamicfake.NewSimpleDynamicClientWithCustomListKinds(
		runtime.NewScheme(),
		map[schema.GroupVersionResource]string{
			mcpServerRegistrationGVR: "MCPServerRegistrationList",
		},
	)
}

func createMCPServerRegistration(
	t *testing.T, client dynamic.Interface, namespace, name string, used, discovered []string,
) {
	t.Helper()
	status := map[string]interface{}{}
	if used != nil {
		status["usedProtocolVersions"] = toInterfaceSlice(used)
	}
	if discovered != nil {
		status["discoveredProtocolVersions"] = toInterfaceSlice(discovered)
	}
	obj := &unstructured.Unstructured{
		Object: map[string]interface{}{
			"apiVersion": "mcp.kuadrant.io/v1",
			"kind":       "MCPServerRegistration",
			"metadata": map[string]interface{}{
				"name":      name,
				"namespace": namespace,
			},
			"status": status,
		},
	}
	_, err := client.Resource(mcpServerRegistrationGVR).Namespace(namespace).Create(
		context.Background(), obj, metav1.CreateOptions{},
	)
	if err != nil {
		t.Fatalf("failed to create MCPServerRegistration: %v", err)
	}
}

func toInterfaceSlice(s []string) []interface{} {
	out := make([]interface{}, len(s))
	for i, v := range s {
		out[i] = v
	}
	return out
}

func Test_gatherMCPServerRegistrations(t *testing.T) {
	t.Run("CRD not installed returns no records", func(t *testing.T) {
		client := newFakeMCPServerRegistrationClient()
		records, errs := gatherMCPServerRegistrations(context.Background(), client)
		assert.Empty(t, errs)
		assert.Empty(t, records)
	})

	t.Run("collects protocol versions from all namespaces", func(t *testing.T) {
		client := newFakeMCPServerRegistrationClient()
		createMCPServerRegistration(t, client, "ns-a", "reg-a",
			[]string{"2025-11-25"}, []string{"2025-11-25", "2026-07-28"})
		createMCPServerRegistration(t, client, "ns-b", "reg-b",
			nil, []string{"2026-07-28"})

		records, errs := gatherMCPServerRegistrations(context.Background(), client)
		assert.Empty(t, errs)
		assert.Len(t, records, 1)
		assert.Equal(t, "config/mcp.kuadrant.io/mcpserverregistrations", records[0].Name)

		regs, ok := records[0].Item.(record.JSONMarshaller).Object.([]mcpServerRegistration)
		assert.True(t, ok)
		assert.Len(t, regs, 2)

		var regA, regB mcpServerRegistration
		for _, r := range regs {
			switch r.Name {
			case "reg-a":
				regA = r
			case "reg-b":
				regB = r
			}
		}
		assert.Equal(t, "ns-a", regA.Namespace)
		assert.Equal(t, []string{"2025-11-25"}, regA.UsedProtocolVersions)
		assert.Equal(t, []string{"2025-11-25", "2026-07-28"}, regA.DiscoveredProtocolVersions)

		assert.Equal(t, "ns-b", regB.Namespace)
		assert.Empty(t, regB.UsedProtocolVersions)
		assert.Equal(t, []string{"2026-07-28"}, regB.DiscoveredProtocolVersions)
	})

	t.Run("no registrations returns no records", func(t *testing.T) {
		client := newFakeMCPServerRegistrationClient()
		createMCPServerRegistration(t, client, "ns-a", "reg-a", []string{"2025-11-25"}, nil)
		_ = client.Resource(mcpServerRegistrationGVR).Namespace("ns-a").Delete(context.Background(), "reg-a", metav1.DeleteOptions{})

		records, errs := gatherMCPServerRegistrations(context.Background(), client)
		assert.Empty(t, errs)
		assert.Empty(t, records)
	})
}
