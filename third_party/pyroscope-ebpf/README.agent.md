Vendored copy of github.com/grafana/pyroscope/ebpf v0.4.0 (Apache-2.0, see
LICENSE) with a single change: python/pyperf.go uses the cilium/ebpf >= 0.14
`Map.BatchLookup`/`BatchLookupAndDelete(cursor, keys, values, opts)` signatures. This lets the agent move
to cilium/ebpf 0.17 and runc 1.2.x, which fix known vulnerabilities. Remove this
directory and the `replace` in go.mod once pyroscope/ebpf releases a version
compatible with the agent's other dependencies.

It also drops the btf.FlushKernelSpec calls, which were removed in cilium/ebpf 0.22.
