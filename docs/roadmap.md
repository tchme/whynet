# Roadmap

Order of work agreed on 2026-12-16. The app stays on Go + Wails: a Rust rewrite was considered and rejected (the time goes to the network and the browser, and the bugs are about diagnosis logic, not memory). The reasoning behind the older items is in [design.md](design.md), "Later stages".

| # | Item | State |
|---|---|---|
| 1 | CI: tests, vet, frontend and the exe on every push | done; the first GitHub run was green on 2026-12-16 |
| 2 | ISP stub pages in windows-1251 | done, lab case; not seen live yet |
| 3 | Check popular sites in one click: everything broken, or only some sites? | done: a button in "Сайт" and `whynet-cli -sites`. Seen live only from the console on the author's PC (12 of 12 in 3.5 s). Not seen live: the window itself (checked in a browser with a stubbed backend), a block, a dead router VPN, a slow line |
| 4 | HTTP/3 (QUIC) as its own fact: browsers use it, the checks go over TCP only | done: step `quic`, verdict `tcp_cut_h3_ok`, no new dependency (`golang.org/x/net/quic` in a child process). Tested on loopback servers and live for the "ok" and "closed" facts; not seen: a network that cuts TCP and passes QUIC (needs a friend on Beeline) |
| 5 | 1.3.0 — Compare two checks of one page | Included in 2.0.0. The person changes the connection. WhyNet never stops a program. |
| 6 | 1.4.0 — Page diagnostics | Included in 2.0.0. Empty HTML observations, startup script priority, bounded retry outcomes and timing bars. |
| 7 | 1.5.0 — Optional local history | Included in 2.0.0. [Stored data and limits](history.md), successful baseline, HTTP timings, favorites and deletion. |
| 8 | 1.6.0 — Optional second network | Included in 2.0.0. [Code and offline tests](second-network.md). Off until the owner sets up a separate server. |
| 9 | 1.7.0 — English UI | Included in 2.0.0. Switch between Russian and English without repeating a check. CLI uses `-lang en`. |
| 10 | 2.0.0 — Independent rule updates | [Signed bundles and rollback](rule-updates.md) with embedded fallback. The public 2.0.0 build uses embedded rules and has no configured publisher. |
| 11 | 2.1.0 — Image loading and DNS comparison | Automatic browser checks measure first content and image arrivals. For an eligible slow or failed image, compare system DNS with three services over HTTPS. [Detection and test cases](diagnoses.md). |
| 12 | 2.2.0 — Delays inside desktop apps | [App check](appcheck.md#stage-3-app-delays-220) groups launcher helpers, compares marks with network and local measurements, recognizes loaded add-ons and checks Steam cache and WebHelper evidence. |
| 13 | 2.3.0 — Intermittent delays | [Two app recordings, selected Steam artwork and background capture](appcheck.md#stage-4-intermittent-delays-230). [Opt-in latency under load](stability.md#latency-under-load-230) with a total traffic budget. |
| 14 | 2.4.0 — Timing and intermittent failures | [Paired Steam marks and per-app download rates](appcheck.md#stage-5-steam-timeline-and-download-rates-240). [Connection monitoring, recent Windows events, repeated HTTPS checks and contextual next steps](tools.md). |
| 15 | 2.5.0 — Checking intermittent problems | [Steam scrolling](appcheck.md#steam-library-scrolling-250), [traffic, service monitoring and a shared timeline](tools.md#optional-observations-250), [working settings](health.md#working-settings-reference-250), [report comparison and support requests](reports.md). |
| 16 | 2.6.0 — Connectivity during the Windows check | [Eight parallel measurements](windows-measurements.md), one combined result, optional per-app traffic and comparable saved reports. |
| 17 | 2.6.1 — Diagnostic reliability | [Fifteen audit corrections](bugs-2.6.1.md) covering DNS repairs, masked reports, network sampling and CLI mode selection. |

Subsequent work on the existing checks is documented separately.

- 2.7.0 added [HTTP/3 transfer comparisons and empty browser recording detection](quic-transfer.md).
- 2.8.0 added [app domains and Spotify cover checks](app-domains.md).
- The [2.8.1 audit](bugs-2.8.1.md) covers measurement errors, report privacy and repeat checks.

Stages 1.3.0 through 1.7.0 were development milestones. Version 2.0.0 is the first public release after 1.2.2.

### 2.8.2 — Local technical build

This unsigned build awaits Windows acceptance, including file selection and cancellation.

- Large [HAR imports](decisions.md) allocate less memory. The address field follows the checked page after a successful import, and the summary and report use consistent timings.
- Site checks distinguish direct HTTP 403 responses from browser refusals of pages or scripts. Missing page timings stay unknown. WhyNet verifies browser window ownership before reading titles or requesting closure.
- [App reports](app-domains.md) distinguish unavailable name capture from an empty result.
- New tests cover HAR privacy, partial site checks and saved monitoring reports across versions. A [fixture generator](../tools/harfixtures/README.md) creates synthetic HAR files.

### Site comparison

After a site check, choose **Повторить и сравнить**. The app checks the previous input again in a fresh hidden browser. It never changes network settings, imports cookies or replays a HAR. The comparison shows the previous and current verdicts, the start times, DNS/TCP/TLS step durations, HTTP status, first content, page load event, image counts and completion time, failed and total requests, and confirmed stalls. Incomplete image loads are marked as such. A dash means no measurement. A missing load event means the check ended before the event. A difference in timings alone does not establish a cause.

The same table appears in the Markdown report. Only a fixed set of measurements and the previous verdict go into the `previous` JSON field. A third run compares with the second one. A new check or HAR analysis starts a fresh result. A failed attempt to start a repeat preserves the previous result.

## Audit of 2026-12-16

Every finding is fixed; released in 1.2.0. Fixed bugs are described in [bugs-audit.md](bugs-audit.md).

| # | Finding | Plan | State |
|---|---|---|---|
| 1 | Closing the window mid-check leaves the hidden Edge running | cancel the work on close and wait for its cleanup; Windows takes the browser down when whynet dies | done: killing the CLI ends its Edge, and CI closes the real window mid-check (nothing left); the visible browser and a run as administrator are for the owner to check |
| 2 | A working hosts line can be called stale (port 443 closed) | call a line stale only on positive evidence | done: another site's certificate at the pin plus a working public address; the rest is "not sure" advice (repair for refused ports waits for per-line choice) |
| 3 | A yellow warning stays forever when a fixed setting changed later | stop warning about entries with nothing left to undo; hosts undo by whynet's own marker lines | done; pending, conflict and 0.7.0 entries still warn |
| 4 | The program list jumps to the top every 4 s | keep the scroll and the focus, skip a render when nothing changed | done |
| 5 | The elevated helper's key check and jobs have no tests | tests without UAC | done (and the key check's line is bounded) |
| 6 | CI builds call themselves the release | the commit in the version | done |
| 7 | A frame recording that dies may look like 0 fps | check the path, keep the error | done, in tests; not seen with a real helper |
| 8 | A short user name breaks words and addresses in the report | replace whole words only | done |
| 9 | Dead branches in the fix code | remove | done |
| 10 | The "Лагнуло" button can never appear | always show it | done |
| 11 | Copies of "first non-empty" and of the ms format | `cmp.Or`, one `live.FmtMs` | done |
| 12 | An unreadable HAR file shows a raw Windows error | own text | done |
| 13 | Doc comments above the wrong functions, unused `build/darwin` | move; remove | done: comments in `internal/report`, `internal/live` and `internal/health` (the stale `editHostsFile` line), `build/darwin` removed |

Remaining operator work includes a code-signing certificate, a second network for the optional static snapshot, a rules publisher and public key for configured builds, and tests on more ISPs and Windows 10. The default builds work offline with respect to both optional services.
