package prometheus_test

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/grafana/agent/internal/component"
	"github.com/grafana/agent/internal/component/discovery"
	"github.com/grafana/agent/internal/component/otelcol/receiver/prometheus"
	flowscrape "github.com/grafana/agent/internal/component/prometheus/scrape"
	"github.com/grafana/agent/internal/flow/componenttest"
	"github.com/grafana/agent/internal/service/cluster"
	http_service "github.com/grafana/agent/internal/service/http"
	"github.com/grafana/agent/internal/service/labelstore"
	"github.com/grafana/agent/internal/util"
	"github.com/grafana/river"
	prometheus_client "github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/prometheus/storage"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pmetric"
)

const (
	heapMetric = "jvm_memory_bytes_used"
	poolMetric = "jvm_memory_pool_bytes_used"
)

// seen records, per metric name, whether a real value and a staleness marker
// have come out of the receiver.
type seen struct {
	mu    sync.Mutex
	value map[string]bool
	stale map[string]bool
}

func (s *seen) record(m pmetric.Metrics) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rms := m.ResourceMetrics()
	for i := 0; i < rms.Len(); i++ {
		sms := rms.At(i).ScopeMetrics()
		for j := 0; j < sms.Len(); j++ {
			ms := sms.At(j).Metrics()
			for k := 0; k < ms.Len(); k++ {
				metric := ms.At(k)
				if metric.Type() != pmetric.MetricTypeGauge {
					continue
				}
				dps := metric.Gauge().DataPoints()
				for d := 0; d < dps.Len(); d++ {
					if dps.At(d).Flags().NoRecordedValue() {
						s.stale[metric.Name()] = true
					} else {
						s.value[metric.Name()] = true
					}
				}
			}
		}
	}
}

func (s *seen) done() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, name := range []string{heapMetric, poolMetric} {
		if !s.value[name] || !s.stale[name] {
			return false
		}
	}
	return true
}

func (s *seen) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fmt.Sprintf("values=%v stale=%v", s.value, s.stale)
}

// TestScrapeToOTelStalenessEndToEnd runs the pipeline an Agent user writes:
// prometheus.scrape scrapes a real HTTP target and forwards to
// otelcol.receiver.prometheus, which emits OpenTelemetry metrics. The target
// swaps which series it exposes on every scrape, so each series goes away on
// the scrape after it appears. The test checks that a staleness marker comes
// out of the receiver as an OpenTelemetry data point with the NoRecordedValue
// flag, for both series.
func TestScrapeToOTelStalenessEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("scrapes a live HTTP target")
	}
	ctx := componenttest.TestContext(t)

	var scrapes atomic.Uint64
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := scrapes.Add(1)
		if n%2 == 0 {
			fmt.Fprintf(w, "# TYPE %s gauge\n%s{area=\"heap\"} %d\n", heapMetric, heapMetric, n)
			return
		}
		fmt.Fprintf(w, "# TYPE %s gauge\n%s{pool=\"code\"} %d\n", poolMetric, poolMetric, n)
	}))
	defer target.Close()
	targetURL, err := url.Parse(target.URL)
	require.NoError(t, err)

	// The receiver, with its output collected by this test.
	recvCtrl, err := componenttest.NewControllerFromID(util.TestLogger(t), "otelcol.receiver.prometheus")
	require.NoError(t, err)
	var recvArgs prometheus.Arguments
	require.NoError(t, river.Unmarshal([]byte("output {}"), &recvArgs))
	got := &seen{value: map[string]bool{}, stale: map[string]bool{}}
	metricCh := make(chan pmetric.Metrics, 64)
	recvArgs.Output = makeMetricsOutput(metricCh)
	go func() {
		if err := recvCtrl.Run(ctx, recvArgs); err != nil && ctx.Err() == nil {
			t.Errorf("otelcol.receiver.prometheus stopped: %v", err)
		}
	}()
	require.NoError(t, recvCtrl.WaitRunning(5*time.Second))
	require.NoError(t, recvCtrl.WaitExports(5*time.Second))
	recvExports := recvCtrl.Exports().(prometheus.Exports)

	// The scraper, forwarding into the receiver.
	opts := component.Options{
		Logger:     util.TestFlowLogger(t),
		Registerer: prometheus_client.NewRegistry(),
		GetServiceData: func(name string) (interface{}, error) {
			switch name {
			case http_service.ServiceName:
				return http_service.Data{
					HTTPListenAddr:   "localhost:12345",
					MemoryListenAddr: "agent.internal:1245",
					BaseHTTPPath:     "/",
					DialFunc:         (&net.Dialer{}).DialContext,
				}, nil
			case cluster.ServiceName:
				return cluster.Mock(), nil
			case labelstore.ServiceName:
				return labelstore.New(nil, prometheus_client.NewRegistry()), nil
			default:
				return nil, fmt.Errorf("service %q does not exist", name)
			}
		},
		OnStateChange: func(component.Exports) {},
	}
	var scrapeArgs flowscrape.Arguments
	scrapeArgs.SetToDefault()
	scrapeArgs.JobName = "test"
	scrapeArgs.ScrapeInterval = 100 * time.Millisecond
	scrapeArgs.ScrapeTimeout = 80 * time.Millisecond
	scrapeArgs.Targets = []discovery.Target{{"__address__": targetURL.Host}}
	scrapeArgs.ForwardTo = []storage.Appendable{recvExports.Receiver}
	scraper, err := flowscrape.New(opts, scrapeArgs)
	require.NoError(t, err)
	go func() {
		if err := scraper.Run(ctx); err != nil && ctx.Err() == nil {
			t.Errorf("prometheus.scrape stopped: %v", err)
		}
	}()

	deadline := time.After(15 * time.Second)
	for !got.done() {
		select {
		case m := <-metricCh:
			got.record(m)
		case <-deadline:
			require.FailNowf(t, "no staleness marker for both series", "after %d scrapes: %s", scrapes.Load(), got)
		}
	}
	require.GreaterOrEqual(t, scrapes.Load(), uint64(3), "series must have appeared and gone away")
}
