# Updating Agent to a new Go version

There is more to updating Go than simply updating the `go.mod` file.
You will need to submit two pull requests:

1. [Create a new build image.][build-image-instructions]
2. Update Agent to use the new Go version, and the new build image.
   See [this][example-pr] pull request for an example.
   At this point you can just search and replace all instances of the old version with the new one.
   For example, "1.22.1" would be replaced with "1.22.5".

This fork builds with its own build image, `jdziat/agent-build-image`, which is
not published to a registry. `cmd/grafana-agent/Dockerfile` takes its name from the
`BUILD_IMAGE` build argument. After you build a new image with the
[build image instructions][build-image-instructions], change the default of
`BUILD_IMAGE` to the new tag. Update the Go version in `go.mod`, in both
`build-image` Dockerfiles, and in the `go-version` fields of `.github/workflows`.
Then run `govulncheck ./...` with the new toolchain, because the Go standard
library findings it reports depend on the exact patch release.

The Go image which is used may sometimes have a name, like "bookworm".
The origins of the name are explained in more detail in [Go's DockerHub repository][go-dockerhub]:

> Some of these tags may have names like bookworm or bullseye in them.
> These are the suite code names for releases of Debian⁠ and indicate which release the image is based on.
> If your image needs to install any additional packages beyond what comes with the image,
> you'll likely want to specify one of these explicitly to minimize breakage when there are new releases of Debian.

[build-image-instructions]:../../build-image/README.md
[go-dockerhub]:https://hub.docker.com/_/golang
[example-pr]:https://github.com/grafana/agent/pull/6646/files
