Vendored copy of github.com/grafana/cadvisor (grafana-v0.47-noglobals,
commit 5f7917925dea, Apache-2.0, see LICENSE) with tests, docs and deploy files
removed and imports moved from github.com/opencontainers/runc/libcontainer/cgroups
to github.com/opencontainers/cgroups (and configs.Cgroup/Resources to
cgroups.Cgroup/Resources). This lets the agent use runc 1.3.x, which fixes known
vulnerabilities. Remove this directory and the `replace` in go.mod once the
upstream fork supports runc 1.3.
