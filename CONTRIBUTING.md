# Contributing

Thanks for helping improve BurnRate. Bug reports, hardware notes and pull requests are all welcome.

## Getting set up

```bash
brew install hidapi golangci-lint
make build
make test
make lint
```

Most packages can be tested without a device. Anything that talks to hardware needs an S15 connected and the official STREONOR app closed.

## Guidelines

- Run `gofmt`, `make test` and `make lint` before opening a pull request.
- Keep commits focused, and say in the PR how you tested the change, especially on hardware.
- **Privacy.** New features must not log or store credentials, prompts or tool output. If you add a data source or a network request, update [SECURITY.md](SECURITY.md) in the same PR.
- **New hardware.** If you have a different Mirabox-family device or firmware, run `burnrate calibrate` and open an issue with a photo and your `burnrate info` output. Key maps live in `internal/layout`, and protocol notes go in `docs/protocol.md`.
- **New agents or providers.** Add readers in `internal/activity` next to the existing ones (quota, tokens, tasks), with parse tests built from redacted sample data.

## Reporting bugs

Open an issue with your macOS version, `burnrate --version`, the steps to reproduce, and any error output. Redact tokens, session ids and file paths that you don't want public.

By contributing, you agree that your contributions are licensed under the [MIT License](LICENSE).
