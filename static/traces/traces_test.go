package traces

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/go-kit/log"
	"github.com/grafana/agent/internal/util"
	"github.com/grafana/agent/static/server"
	"github.com/grafana/agent/static/traces/traceutils"
	dskitlog "github.com/grafana/dskit/log"
	"github.com/opentracing/opentracing-go"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/require"
	jaegercfg "github.com/uber/jaeger-client-go/config"
	"go.opentelemetry.io/collector/pdata/ptrace"
	"gopkg.in/yaml.v2"
)

func TestTraces(t *testing.T) {
	tracesCh := make(chan ptrace.Traces)
	tracesAddr := traceutils.NewTestServer(t, func(t ptrace.Traces) {
		tracesCh <- t
	})

	tracesCfgText := util.Untab(fmt.Sprintf(`
configs:
- name: default
  receivers:
    jaeger:
      protocols:
        thrift_compact:
  remote_write:
  	- endpoint: %s
      insecure: true
  batch:
    timeout: 100ms
    send_batch_size: 1
	`, tracesAddr))

	var cfg Config
	dec := yaml.NewDecoder(strings.NewReader(tracesCfgText))
	dec.SetStrict(true)
	err := dec.Decode(&cfg)
	require.NoError(t, err)

	var loggingLevel dskitlog.Level
	require.NoError(t, loggingLevel.Set("debug"))

	traces, err := New(nil, nil, prometheus.NewRegistry(), cfg, &server.HookLogger{})
	require.NoError(t, err)
	t.Cleanup(traces.Stop)

	tr := testJaegerTracer(t)
	span := tr.StartSpan("test-span")
	span.Finish()

	select {
	case <-time.After(30 * time.Second):
		require.Fail(t, "failed to receive a span after 30 seconds")
	case tr := <-tracesCh:
		require.Equal(t, 1, tr.SpanCount())
		// Nothing to do, send succeeded.
	}
}

func TestTraceWithSpanmetricsConfig(t *testing.T) {
	tracesCfgText := util.Untab(`
configs:
- name: test
  receivers:
    zipkin:
      endpoint: 0.0.0.0:9999
  remote_write:
    - endpoint: 0.0.0.0:5555
      insecure: false
      tls_config:
          insecure_skip_verify: true
  spanmetrics:
    handler_endpoint: 0.0.0.0:9090
    const_labels:
      key1: "value1"
      key2: "value2"
	`)

	var cfg Config
	dec := yaml.NewDecoder(strings.NewReader(tracesCfgText))
	dec.SetStrict(true)
	err := dec.Decode(&cfg)
	require.NoError(t, err)

	var loggingLevel dskitlog.Level
	require.NoError(t, loggingLevel.Set("debug"))

	traces, err := New(nil, nil, prometheus.NewRegistry(), cfg, &server.HookLogger{})
	require.NoError(t, err)
	t.Cleanup(traces.Stop)
}

func TestTrace_ApplyConfig(t *testing.T) {
	tracesCh := make(chan ptrace.Traces)
	tracesAddr := traceutils.NewTestServer(t, func(t ptrace.Traces) {
		tracesCh <- t
	})

	tracesCfgText := util.Untab(`
configs:
- name: default
  receivers:
    jaeger:
      protocols:
        thrift_compact:
  remote_write:
  	- endpoint: 127.0.0.1:80 # deliberately the wrong endpoint
  	  insecure: true
  batch:
    timeout: 100ms
    send_batch_size: 1
  service_graphs:
    enabled: true
`)

	var cfg Config
	dec := yaml.NewDecoder(strings.NewReader(tracesCfgText))
	dec.SetStrict(true)
	err := dec.Decode(&cfg)
	require.NoError(t, err)

	logBuffer := bytes.Buffer{}
	logger := log.NewLogfmtLogger(&logBuffer)

	traces, err := New(nil, nil, prometheus.NewRegistry(), cfg, logger)
	require.NoError(t, err)
	t.Cleanup(traces.Stop)

	// Fix the config and apply it before sending spans.
	tracesCfgText = util.Untab(fmt.Sprintf(`
configs:
- name: default
  receivers:
    jaeger:
      protocols:
        thrift_compact:
  remote_write:
  	- endpoint: %s
  	  insecure: true
  batch:
    timeout: 100ms
    send_batch_size: 1
	`, tracesAddr))

	var fixedConfig Config
	dec = yaml.NewDecoder(strings.NewReader(tracesCfgText))
	dec.SetStrict(true)
	err = dec.Decode(&fixedConfig)
	require.NoError(t, err)

	err = traces.ApplyConfig(nil, nil, fixedConfig)
	require.NoError(t, err)

	tr := testJaegerTracer(t)
	span := tr.StartSpan("test-span")
	span.Finish()

	select {
	case <-time.After(30 * time.Second):
		require.Fail(t, "failed to receive a span after 30 seconds")
	case tr := <-tracesCh:
		require.Equal(t, 1, tr.SpanCount())
		// Nothing to do, send succeeded.
	}
}

func testJaegerTracer(t *testing.T) opentracing.Tracer {
	t.Helper()

	jaegerConfig := jaegercfg.Configuration{
		ServiceName: "TestTraces",
		Sampler: &jaegercfg.SamplerConfig{
			Type:  "const",
			Param: 1,
		},
		Reporter: &jaegercfg.ReporterConfig{
			LocalAgentHostPort: "127.0.0.1:6831",
			LogSpans:           true,
		},
	}
	tr, closer, err := jaegerConfig.NewTracer()
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, closer.Close())
	})

	return tr
}

func checkConfigReloadLog(t *testing.T, logs string, expectedOccurances int) {
	logLine := `level=debug component=traces traces_config=default msg="tracing config won't be recreated because it hasn't changed"`
	actualOccurances := strings.Count(logs, logLine)
	require.Equal(t, expectedOccurances, actualOccurances)
}

func Test_ReapplyConfig(t *testing.T) {
	tracesCfgText := util.Untab(`
configs:
- name: default
  receivers:
    jaeger:
      protocols:
        thrift_compact:
  remote_write:
  	- endpoint: tempo:4317
  	  insecure: true
  batch:
    timeout: 100ms
    send_batch_size: 1
	`)

	var cfg Config
	dec := yaml.NewDecoder(strings.NewReader(tracesCfgText))
	dec.SetStrict(true)
	err := dec.Decode(&cfg)
	require.NoError(t, err)

	logBuffer := util.SyncBuffer{}
	logger := log.NewLogfmtLogger(&logBuffer)

	traces, err := New(nil, nil, prometheus.NewRegistry(), cfg, logger)
	require.NoError(t, err)
	t.Cleanup(traces.Stop)

	checkConfigReloadLog(t, logBuffer.String(), 0)

	// Try applying the same config again
	var sameFixedConfig Config
	dec = yaml.NewDecoder(strings.NewReader(tracesCfgText))
	dec.SetStrict(true)
	err = dec.Decode(&sameFixedConfig)
	require.NoError(t, err)

	err = traces.ApplyConfig(nil, nil, sameFixedConfig)
	require.NoError(t, err)

	checkConfigReloadLog(t, logBuffer.String(), 1)

	// Change the configuration slightly
	tracesCfgText = util.Untab(`
configs:
- name: default
  receivers:
    jaeger:
      protocols:
        thrift_compact:
  remote_write:
  	- endpoint: tempo:4318
  	  insecure: true
  batch:
    timeout: 100ms
    send_batch_size: 1
	`)

	// Try applying a different config
	var differentConfig Config
	dec = yaml.NewDecoder(strings.NewReader(tracesCfgText))
	dec.SetStrict(true)
	err = dec.Decode(&differentConfig)
	require.NoError(t, err)

	err = traces.ApplyConfig(nil, nil, differentConfig)
	require.NoError(t, err)

	checkConfigReloadLog(t, logBuffer.String(), 1)
}

// TestSpanmetricsLegacyMetricNames runs a real instance and scrapes the span
// metrics Prometheus endpoint. Dashboards and alerts built for the span metrics
// processor depend on calls_total, latency_* and the "operation" label, so this
// guards the renaming done for the span metrics connector.
func TestSpanmetricsLegacyMetricNames(t *testing.T) {
	// The test server only needs to accept the exported spans. Its callback must
	// not block, otherwise shutting the server down would wait forever.
	tracesAddr := traceutils.NewTestServer(t, func(ptrace.Traces) {})

	metricsAddr := freeLocalAddr(t)
	tracesCfgText := util.Untab(fmt.Sprintf(`
configs:
- name: default
  receivers:
    jaeger:
      protocols:
        thrift_compact:
  remote_write:
  	- endpoint: %s
      insecure: true
  batch:
    timeout: 100ms
    send_batch_size: 1
  spanmetrics:
    handler_endpoint: %s
    latency_histogram_buckets: [1ms, 100ms]
    dimensions:
      - name: http.method
        default: GET
	`, tracesAddr, metricsAddr))

	var cfg Config
	dec := yaml.NewDecoder(strings.NewReader(tracesCfgText))
	dec.SetStrict(true)
	require.NoError(t, dec.Decode(&cfg))

	traces, err := New(nil, nil, prometheus.NewRegistry(), cfg, &server.HookLogger{})
	require.NoError(t, err)
	t.Cleanup(traces.Stop)

	tr := testJaegerTracer(t)
	require.Eventually(t, func() bool {
		span := tr.StartSpan("test-span")
		span.Finish()

		resp, err := http.Get("http://" + metricsAddr + "/metrics")
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		return err == nil && strings.Contains(string(body), "traces_spanmetrics_calls_total")
	}, 30*time.Second, 200*time.Millisecond, "span metrics never became available")

	resp, err := http.Get("http://" + metricsAddr + "/metrics")
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	metrics := string(body)

	for _, want := range []string{
		"traces_spanmetrics_calls_total{",
		"traces_spanmetrics_latency_bucket{",
		"traces_spanmetrics_latency_sum{",
		"traces_spanmetrics_latency_count{",
		`operation="test-span"`,
		`service_name="TestTraces"`,
		`span_kind="SPAN_KIND_UNSPECIFIED"`,
		`status_code="STATUS_CODE_UNSET"`,
		`http_method="GET"`,
	} {
		require.Contains(t, metrics, want)
	}
	for _, unwanted := range []string{
		"traces_spanmetrics_calls{",
		"traces_spanmetrics_duration",
		"span_name=",
	} {
		require.NotContains(t, metrics, unwanted)
	}
}

func freeLocalAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	return l.Addr().String()
}
