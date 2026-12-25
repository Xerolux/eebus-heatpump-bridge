# Contributing

Start with a simulator and a temporary identity. Run `go test -race ./...`, `go vet ./...` and the [isolated LPC exchange](docs/lpc.md). Use Linux or WSL with the checkout on a Linux filesystem for private file permissions. Keep credentials and device-specific configuration outside Git.

Open a pull request against main with tests and an explanation of the effect on observation, planning and limits. Preserve local-only operation. Report suspected security issues [privately](SECURITY.md).
