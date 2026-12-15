// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package internal

import (
	"github.com/prometheus/prometheus/model/labels"
	"github.com/prometheus/prometheus/model/value"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/consumer/consumertest"
	"go.opentelemetry.io/collector/receiver/receivertest"
	"math"
	"testing"
	"time"
)

// Exercise the Agent's Prometheus adapter rather than the standalone Collector
// receiver, which uses a different Prometheus metadata API.
func TestStalenessMarkersEndToEnd(t *testing.T) {
	sink := new(consumertest.MetricsSink)
	for i := 0; i < 10; i++ {
		tr := newTransaction(scrapeCtx, &startTimeAdjuster{startTime: startTimestamp}, sink, nil, receivertest.NewNopSettings(), nopObsRecv(t), false)
		v := float64(i)
		if i%2 == 1 {
			v = math.Float64frombits(value.StaleNaN)
		}
		_, err := tr.Append(0, labels.FromStrings("__name__", "gauge", "instance", "localhost:8080", "job", "test"), time.Now().UnixMilli()+int64(i), v)
		require.NoError(t, err)
		require.NoError(t, tr.Commit())
		require.Len(t, sink.AllMetrics(), i+1)
		m := sink.AllMetrics()[i].ResourceMetrics().At(0).ScopeMetrics().At(0).Metrics().At(0)
		require.Equal(t, i%2 == 1, m.Gauge().DataPoints().At(0).Flags().NoRecordedValue())
	}
}
