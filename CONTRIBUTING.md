# Contributing

Thanks for considering a contribution! Bug reports, documentation fixes, and
focused pull requests are all welcome.

## Before you start

- For security issues, do **not** open a public issue. Follow
  [SECURITY.md](SECURITY.md).
- For bugs, check existing issues and include the details requested in the bug
  report template (without secrets, real hostnames, or production links).
- For larger changes, open an issue first so we can agree on the approach.

## Development setup

Requirements: Go 1.22+, `bash`, `shellcheck`, Python 3, `make`.

```bash
make build       # dist/tg-webproxy-ingress
make ci          # gofmt, vet, go test -race, shellcheck, Python/JSON checks
```

All Go code must be standard-library only unless there is a strong reason to add
a dependency; the ingress is deliberately small and auditable.

## Guidelines

- Keep changes focused and consistent with the existing style.
- Add or update tests for behaviour changes (especially ingress header handling,
  classification, timeouts, and shutdown).
- Never commit real secrets, `token.key`, `*.env`, `profiles.json`,
  `tg-webproxy-link.txt`, personal hostnames, or private IPs from your network.
  Use `proxy.example.com` and documentation ranges (`192.0.2.0/24`) in examples
  and tests.
- Do not vendor `tproxy-server` or other third-party code without a compatible
  license. The installer builds/downloads upstream components at pinned
  versions; keep those pins explicit and verified.
- Update `README.md`/`README.ru.md` and the relevant `docs/` page when behaviour
  or installation steps change.
- Keep shell scripts compatible with `bash` (4+) and `shellcheck`-clean.

## Pull requests

1. Fork the repository and create a branch from `main`.
2. Make your change, run `make ci`, and test relevant scripts where possible.
3. Describe what changed and how you verified it. Link the related issue.
4. Keep the PR focused; separate unrelated refactors into their own PR.

By contributing, you agree that your contributions are licensed under the MIT
License in [LICENSE](LICENSE).
