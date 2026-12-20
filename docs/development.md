# Development

## Setup (Windows)

```powershell
winget install --id GoLang.Go -e
winget install --id OpenJS.NodeJS.LTS -e
go install github.com/wailsapp/wails/v2/cmd/wails@latest
wails doctor          # must report no missing dependencies
```

WebView2 ships with Windows 11. For local race tests, add the `bin` folder of an x64 MinGW-w64 GCC distribution to the current shell's PATH and set `$env:CGO_ENABLED = "1"`. See [Windows race test setup](bugs-diagnostics.md#windows-race-tests-could-not-start-with-the-local-compiler).

## Commands

```powershell
go test ./...                                # unit tests and the failure lab
go test -race ./...                          # CI race check (requires a C compiler)
go vet ./...
node --test frontend/src/*.test.mjs           # charts, app activity, comparison and load controls
npm --prefix frontend run build              # production frontend
go run ./cmd/whynet-cli youtube.com          # progress + verdict
go run ./cmd/whynet-cli -lang en example.org # English output for any mode, including saved reports
go run ./cmd/whynet-cli -json youtube.com    # raw facts and evidence, with no report masking
go run ./cmd/whynet-cli -save youtube.com    # also writes the AI report .md here
go run ./cmd/whynet-cli -save -no-hide ...   # report without masking
go run ./cmd/whynet-cli -no-browser ...      # skip the hidden Edge/Chrome step (faster)
go run ./cmd/whynet-cli -live -for 1m [server]  # stability check: ping the chain for 1 minute (Ctrl+C ends early)
go run ./cmd/whynet-cli -load 16                # starts a real download and upload, 16 MiB of test bodies plus overhead
go run ./cmd/whynet-cli -app                    # app check: list running programs
go run ./cmd/whynet-cli -app -for 20s discord   # record Discord's TCP connections 20 s, check its servers
go run ./cmd/whynet-cli -app -watch steam       # TCP and app counters, Ctrl+Alt+L keeps up to 60 s before and 10 s after
go run ./cmd/whynet-cli -app -steam-game 730 steam  # inspect the icon and background for this AppID locally
go run ./cmd/whynet-cli -app -timeline -steam-game 730 -for 30s steam  # Ctrl+Alt+L at open and at display
go run ./cmd/whynet-cli -app -download -for 60s steam  # app receive rates, CPU and PC disk use (UAC)
go run ./cmd/whynet-cli -monitor 15             # 15, 60 or 180 minutes. Ctrl+C finishes early
go run ./cmd/whynet-cli -monitor 60 -correlate example.org  # add Windows events and HTTPS
go run ./cmd/whynet-cli -monitor 15 -traffic    # per-program transfer rates (UAC)
go run ./cmd/whynet-cli -events 24              # last 1 or 24 hours of selected Windows events
go run ./cmd/whynet-cli -series 10 example.org  # 10 through 30 HTTPS HEAD attempts
go run ./cmd/whynet-cli -health                 # Windows settings and eight network measurements
go run ./cmd/whynet-cli -health -traffic -save  # optional per-app ETW for one run (UAC), no repairs
go run ./cmd/whynet-cli -sites [-json] [-save]  # popular sites: 12 built-in sites, one row each, then the overall verdict (Ctrl+C judges what was finished)
wails dev                                    # app with live reload
wails build                                  # build/bin/whynet.exe
```

The window: `wails build` regenerates `frontend/wailsjs/` (bindings to `app.go`, committed) and embeds `frontend/dist`. Without `wails` installed, `go run github.com/wailsapp/wails/v2/cmd/wails@v2.17.1 generate module` (the version in `go.mod`) regenerates just the bindings and opens no window; restore the files it rewrites only by line endings (`frontend/wailsjs/runtime`). Fonts come from the pinned `@fontsource/golos-text` and `@fontsource/jetbrains-mono` packages (OFL) and ship inside the exe, so the app needs no internet for them. npm 11 warns that esbuild's install script was not approved; the build works without it.

Markdown reports are masked by default. `-no-hide` controls the Markdown written by `-save`. CLI `-json` always prints the collected result, including the original site input and HTTP redirect URLs, even when `-save` also writes a masked Markdown report.

The [app check](appcheck.md#stage-4-intermittent-delays-230) accepts `-steam-online` only with `-steam-game ID`. It sends the AppID and up to two filenames to Steam. Neither value is stored in the measurements. The two-run comparison and tray icon are window features. CLI `-watch` stays in the console, excludes `-for` and `-udp` and stops on Ctrl+C or after the first mark. The [load check](stability.md#latency-under-load-230) accepts 16, 64 or 256 MiB. Unit tests use local HTTP servers.

See [Tools](tools.md) and [Steam timeline and download rates](appcheck.md#stage-5-steam-timeline-and-download-rates-240) for the limits, evidence and opt-in behavior.

[Saved reports](reports.md), support requests, the [working settings reference](health.md#working-settings-reference-250) and the [Steam post-recording picker](appcheck.md#steam-library-scrolling-250) are window features. The CLI monitor accepts an optional public host, `-traffic` and `-correlate` separately or together. Only `-traffic` needs elevation here.

## CI

`.github/workflows/ci.yml` runs on every push and pull request on a Windows runner: the frontend test, `go vet`, `go test -race`, `wails build` (the CLI version comes from `go.mod`), opens the built window, closes it in the middle of a site check and fails if its Edge or profile folder stays (`.github/window-smoke.ps1`; it counts every whynet browser on the machine, so it is meant for the runner), then fails if the generated `frontend/wailsjs` differs from the committed files. The exe is kept as the `whynet-unreleased` artifact for 14 days and calls itself `<version>-<commit>`, so a report shows which build wrote it (the updater ignores the suffix). A local `wails build` has no such mark: Wails builds with `-buildvcs=false`; pass the same `-ldflags` as `ci.yml` when the exe goes to someone. It is not a release: releases still follow the steps below.

## Releasing

For releases using optional services, check the [second-network operator guide](second-network.md) and [rules publisher guide](rule-updates.md). Default builds have no rules publisher. The second network requires explicit setup on the client.

Use the same Go, Wails and Node versions, flags and pinned dependencies for build comparisons. For Windows amd64 run `npm --prefix frontend ci` and `wails build -platform windows/amd64 -trimpath` in a fresh checkout. A checkout predating the [source line ending policy](bugs-diagnostics.md#identical-git-revisions-produced-different-windows-binaries) may still contain CRLF. To check the inputs, run `git ls-files --eol '*.go' 'rules/*.yaml' 'locales/*.yaml' frontend/index.html build/windows/wails.exe.manifest` and look for `w/lf`.

1. Bump the version in `wails.json` (`info.productVersion`) and `internal/report/report.go` (`Version`).
2. Run Go tests and vet, check the frontend, then commit and build `whynet.exe` from that revision in a clean directory. Build `cmd/whynet-cli` for smoke tests. Keep the build SHA-256 and the results for the exact Windows version, network and VPN profiles in a separate record. Recheck applicable scenarios if the executable's bytes change.
3. Tag `vX.Y.Z`, push and publish on the owner's request. Attach the tested executable under the exact name **`whynet.exe`**. Confirm that its published SHA-256 matches the tested file. The in-app updater requires a valid GitHub digest. Release notes and the README use Russian first and English below the divider.

To test an upgrade from 0.7.0, build `v0.7.0` from a scratch copy and point its updater at a local test release with `-ldflags "-X whynet/internal/update.LatestURL=http://127.0.0.1:8765/latest"`. Serve a `latest` JSON (`tag_name`, `assets[{name, size, digest, browser_download_url}]`) and the exact candidate executable with `python -m http.server 8765`. Run the old executable from a temporary folder and press "Да, обновить". Use `go test ./internal/update` for invalid digests, launch failure and interrupted replacement. The old executable is kept as `whynet.exe.old` after a successful replacement.

Ad list: `go run ./tools/adlist` downloads the current StevenBlack/hosts list and rewrites `rules/ads.txt.gz`; update the date in `rules/ads-LICENSE.txt` and commit both.

`wails` lives in `%USERPROFILE%\go\bin`; add it to PATH or call it by full path. When piping CLI output in Windows PowerShell 5.1, set `[Console]::OutputEncoding = [Text.Encoding]::UTF8` first, or Russian text arrives garbled (a real console window is fine).

## Conventions

- Write code comments, commit messages and docs in English. Keep user-facing text in `locales/ru.yaml` and `locales/en.yaml`. Russian remains the default. Keep the keys, placeholders, matching conditions, note order and Markdown table widths aligned. `TestEnglishParity` checks both dictionaries.
- Probes return facts; decisions go into `rules/diagnoses.yaml`.
- Every new diagnosis gets a rule and texts in both languages (`TestRulesAndTextsAgree` and `TestEnglishParity`), a row in [diagnoses.md](diagnoses.md), a table case in `rules/rules_test.go` and, where possible, a lab case in `rules/lab_test.go` that produces the facts from a real local server.
- A new fact key goes into the facts table in [architecture.md](architecture.md).
- Work on a branch; `main` gets merged work. Push and releases only when the author asks.

Driving the built window from a script: find buttons by their accessible names through UI Automation (`System.Windows.Automation`: Invoke, SelectionItem for the mode tabs, ExpandCollapse for the Details bar) instead of mouse clicks; screenshots with `PrintWindow(hwnd, hdc, 2)` (WebView2 needs PW_RENDERFULLCONTENT; screen copies catch whatever window is on top). Mouse coordinates broke across two monitors with different scaling.
