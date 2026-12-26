# WhyNet

Windows network diagnostics with Go, Wails and a bilingual desktop UI. Keep measurements in probes, decisions in YAML rules and user-facing strings in both locales. Preserve report masking and bound network operations.

Run `npm --prefix frontend ci`, `npm --prefix frontend run build`, `node --test frontend/src/*.test.mjs`, `go vet ./...` and `go test ./...`. Build the Windows app with `wails build`.

- [Development](docs/development.md) covers setup, checks, packaging and releases.
- [Architecture](docs/architecture.md) maps the probes and application data flow.
- [Implementation decisions](docs/decisions.md) records memory and timing measurements for HAR file imports.
- [Diagnoses](docs/diagnoses.md) describes the rule set and reproductions.
- [HTTP/3 transfers](docs/quic-transfer.md) covers comparisons, privacy and empty browser recordings.
- [App domains](docs/app-domains.md) covers TLS names, DNS evidence and Spotify image checks.
- [Known bugs](docs/bugs.md) records symptoms, fixes and verification.
- [Diagnostic bugs](docs/bugs-diagnostics.md) covers measurement pitfalls.
- [2.6.1 corrections](docs/bugs-2.6.1.md) documents the previous audit.
- [2.8.1 corrections](docs/bugs-2.8.1.md) covers browser evidence, latency, proxy settings and report privacy.
- [Roadmap](docs/roadmap.md) lists completed stages and outstanding operator work.
- [Project guide](CLAUDE.md) lists the remaining topic guides.
