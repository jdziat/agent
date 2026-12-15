package transform_test

import (
	"fmt"
	"os"
	"testing"

	"github.com/grafana/agent/internal/util"
)

// TestMain applies the same Otel feature gate setup as Flow mode does at
// startup. Without it, convert_sum_to_gauge and convert_gauge_to_sum would be
// available in the metric context instead of the datapoint context.
func TestMain(m *testing.M) {
	if err := util.SetupFlowModeOtelFeatureGates(); err != nil {
		fmt.Fprintln(os.Stderr, "failed to set up Otel feature gates:", err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}
