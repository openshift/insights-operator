package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/openshift-eng/openshift-tests-extension/pkg/cmd"
	"github.com/openshift-eng/openshift-tests-extension/pkg/extension"
	"github.com/openshift-eng/openshift-tests-extension/pkg/extension/extensiontests"
	g "github.com/openshift-eng/openshift-tests-extension/pkg/ginkgo"

	_ "github.com/openshift/insights-operator/tests-extension/test"
	_ "github.com/openshift/insights-operator/tests-extension/test/gathering"
	testutil "github.com/openshift/insights-operator/tests-extension/test/util"
)

const ownedSpecsQualifier = `name.contains("[sig-insights]") || name.contains("[smoke]")`

// periodicConfigDescribePrefix is the Describe text of the specs in
// test/gathering/periodic_config.go. They all mutate the cluster-wide
// InsightsDataGather singleton and restart the single insights-operator pod,
// so they must never run concurrently with each other: run-suite executes
// each spec as its own OS process (RunParallel/SpawnProcessToRunTestWithEnv),
// so Ginkgo's own Serial decorator has no effect across them. Tagging them
// with the same Isolation.Conflict value makes OTE's scheduler serialize
// them against one another while leaving unrelated specs (e.g. the on-demand
// DataGather test) free to run in parallel.
const periodicConfigDescribePrefix = "[sig-insights][Feature:Gathering] periodic gathering configuration"

// periodicConfigConflictGroup is an arbitrary, unique tag shared by every
// spec matching periodicConfigDescribePrefix.
const periodicConfigConflictGroup = "insights-datagather-cr"

func main() {
	registry := extension.NewRegistry()
	ext := extension.NewExtension("openshift", "payload", "insights-operator")

	ext.AddSuite(extension.Suite{
		Name:        "insights-operator/all",
		Description: "All insights-operator integration tests",
		Qualifiers:  []string{ownedSpecsQualifier},
	})

	ext.AddSuite(extension.Suite{
		Name:        "insights-operator/gathering",
		Description: "Insights Operator data gathering integration tests",
		Qualifiers:  []string{`name.contains("[Feature:Gathering]")`},
	})

	specs, err := g.BuildExtensionTestSpecsFromOpenShiftGinkgoSuite()
	if err != nil {
		panic(fmt.Sprintf("couldn't build extension test specs from ginkgo: %+v", err.Error()))
	}

	specs.Walk(func(spec *extensiontests.ExtensionTestSpec) {
		if strings.HasPrefix(spec.Name, periodicConfigDescribePrefix) {
			spec.Resources.Isolation.Conflict = append(spec.Resources.Isolation.Conflict, periodicConfigConflictGroup)
		}
	})

	specs.AddBeforeAll(func() {
		if err := testutil.Setup(context.Background()); err != nil {
			panic(fmt.Sprintf("couldn't set up test clients: %+v", err.Error()))
		}
	})

	ext.AddSpecs(specs)
	registry.Register(ext)

	// Create root command
	rootCmd := &cobra.Command{
		Use:   "insights-operator-tests",
		Short: "Insights Operator integration tests",
		Long:  "Integration tests for the Insights Operator following OpenShift Tests Extension framework",
	}

	// Add OTE subcommands (info, list, run-test, run-suite, etc.)
	subcommands := cmd.DefaultExtensionCommands(registry)
	rootCmd.AddCommand(subcommands...)

	// Execute root command
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}
