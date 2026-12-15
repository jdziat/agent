Vendored copy of github.com/grafana/pyroscope/ebpf v0.4.6 (Apache-2.0, see
LICENSE), changed so that it builds with cilium/ebpf 0.22 and runc 1.3.x, which
fix known vulnerabilities:

- `Map.BatchLookup` and `Map.BatchLookupAndDelete` use the cursor signatures
  (`session.go`, `session_maps.go`, `python/pyperf.go`).
- `CollectionSpec.RewriteConstants` is replaced by setting the `global_config`
  variable spec (`setGlobalConfig` in `session.go`, used by `session_python.go`).
- `ProgramOptions.LogSize` is now `LogSizeStart`.
- The `btf.FlushKernelSpec` calls are dropped; cilium/ebpf 0.22 removed them.

Remove this directory and the `replace` in go.mod once pyroscope/ebpf releases a
version compatible with the agent's other dependencies.
