package scheduler

import (
	"github.com/go-kit/log"
	"github.com/grafana/agent/internal/flow/logging/level"

	otelcomponent "go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/component/componentstatus"
)

// Host implements otelcomponent.Host for Grafana Agent Flow.
type Host struct {
	log log.Logger

	extensions map[otelcomponent.ID]otelcomponent.Component
	exporters  map[otelcomponent.DataType]map[otelcomponent.ID]otelcomponent.Component
}

// NewHost creates a new Host.
func NewHost(l log.Logger, opts ...HostOption) *Host {
	h := &Host{log: l}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

// HostOption customizes behavior of the Host.
type HostOption func(*Host)

// WithHostExtensions provides a custom set of extensions to the Host.
func WithHostExtensions(extensions map[otelcomponent.ID]otelcomponent.Component) HostOption {
	return func(h *Host) {
		h.extensions = extensions
	}
}

// WithHostExporters provides a custom set of exporters to the Host.
func WithHostExporters(exporters map[otelcomponent.DataType]map[otelcomponent.ID]otelcomponent.Component) HostOption {
	return func(h *Host) {
		h.exporters = exporters
	}
}

var _ otelcomponent.Host = (*Host)(nil)

var _ componentstatus.Reporter = (*Host)(nil)

// Report implements componentstatus.Reporter. Fatal errors are logged;
// other status events are currently ignored.
func (h *Host) Report(ev *componentstatus.Event) {
	if ev.Status() == componentstatus.StatusFatalError {
		level.Error(h.log).Log("msg", "fatal error running component", "err", ev.Err())
	}
}

// GetExtensions implements otelcomponent.Host.
func (h *Host) GetExtensions() map[otelcomponent.ID]otelcomponent.Component {
	return h.extensions
}

// GetExporters returns the exporters available to the host. It is used by
// components such as the spanmetrics connector.
func (h *Host) GetExporters() map[otelcomponent.DataType]map[otelcomponent.ID]otelcomponent.Component {
	return h.exporters
}
