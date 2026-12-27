# Diagnostics after 1.1

## A fast HTTP 503 for a script could leave the page marked healthy

- **Symptom** The page returned HTTP 200, the DOM was ready in 75 ms and a script returned HTTP 503 in 500 ms. Only one of two files counted as loaded, yet the summary was `all_ok`.
- **Cause** The response finished below the delay threshold without a transport error. Only HTTP 403 had a separate path from script responses to browser facts.
- **Fix** Keep a completed HTTP 503 for a script GET as file evidence. A later successful script GET for the exact URL clears the finding. The rule reports a file problem and leaves its effect on the page open.
- **Verification** `TestBrowserScript503` covers frame selection, cancellation, resets, 304, separate query strings, retries and masking. `TestScript503Summary` checks both languages and the absence of an extra request in the loopback lab. `TestMatch` covers rule priority.

## A visible window reported an empty recording for a literal IP

- **Symptom** Edge loaded a document and its assets at a literal IPv4 address. The visible check counted zero requests. The same loopback server and page produced three requests and a complete document under a test domain.
- **Cause** The NetLog parser kept the original target when it had no registrable domain. It then rejected every isolation key for that target because the public suffix lookup also fails for IP addresses.
- **Fix** When that lookup fails, accept only an exact IP literal match between the top site and the target. Continue filtering by the top site so a page can load assets from other hosts. Keep rejecting unrelated IPs, browser background requests and bare public suffixes.
- **Verification** `TestNetlogIP` reproduced the missing IPv4 and IPv6 records before the fix. In network-disabled Windows Sandbox, an unprivileged Edge 159 session on loopback counted one document, reported an incomplete response on cancellation, then counted the document, CSS and JavaScript on restart. A separate control window survived each session. The live test used IPv4 only.

## A visible browser check could use the launcher's PID after exit

- **Symptom** A simultaneous timer tick, cancellation or Done signal could trigger a title lookup or close request for a launcher that had already exited.
- **Cause** The event loop stopped trusting the PID only after selecting the exit notification. A competing ready case could win even after `Wait` returned. Windows can reuse process and window identifiers.
- **Fix** Keep the original process handle during enumeration and use. Check that the process is still running before enumeration and before each action, then confirm the current window owner. Skip unverified windows and leave any relaunched browser alone.
- **Verification** A synthetic NetLog session with a completed `Wait` reproduced stale requests for all three competing events. `TestLauncherWindows` covers exit before or during enumeration, owner changes, failed lookups, first-title selection and closing only the launcher's windows. No desktop windows were used in these checks.

## A late consent dialog test could stop before the browser step

- **Symptom** With concurrent race tests, `TestContentLab` occasionally reported `sni_blocked` in the late consent dialog case. The recorded browser step stayed off.
- **Cause** The test reused a 300 ms deadline for a local TLS handshake. A delayed main handshake and a successful control handshake produced the same facts as a blocked name.
- **Fix** Give the cases with recorded browser timings one second for the fixture. The deliberate transport stall, production deadlines and expected diagnoses are unchanged.
- **Verification** A test overlay that delayed the main page TLS handshake by 350 ms reproduced `sni_blocked`. The same delayed handshake now reaches the browser and the consent dialog case returns `all_ok`.

## Short Windows ICMP waits could look like simultaneous loss

- **Symptom** The first Windows measurement run showed three missed rounds on both external paths. Some mid-sized packets also timed out even though larger packets passed.
- **Cause** An isolated series reproduced `IP_REQ_TIMED_OUT` after 27–51 ms with a requested 650 ms wait. A normal reply from one target took about 61 ms. The early returns happened even without parallel packet-size tests.
- **Fix** Give each short Windows echo and DF probe a 1.5 s budget. Classify timeout returns before 650 ms separately as `early` and exclude them from loss calculations. Keep round starts independent and put DF samples halfway between them.
- **Verification** Repeated checks took about eight seconds for all 18 areas and received 36/36 ordinary replies. Both paths confirmed 1500 bytes. The echo tests cover early returns, missed replies, spikes, partial samples and explicit size errors.

## The hosts selection test could miss valid fixture responses

- **Symptom** With concurrent race tests, `TestRefusingServerIsNotInTheCommonFix` offered only 19 of the 30 expected lines.
- **Cause** The fixture allowed one second per connection during a burst of 60 local TLS handshakes. On a busy machine some handshakes expired. The checker correctly left unverified lines alone.
- **Fix** Give only this selection test five seconds per connection. Keep the production deadlines, timeout tests and exact assertions about all 30 lines and the refusing server.
- **Verification** Delaying 11 fixture handshakes by 1.1 seconds reproduced the 19-line result. The same overlay now passes, as do eight consecutive runs under `-race`.

## The broken FPS stream test depended on scheduler speed

- **Symptom** Under load, `TestSessionBrokenFrames` occasionally reported `no_game` for a stream that broke halfway through the recording.
- **Cause** The fixture timestamped a frame using elapsed wall time. A delayed sampling loop could skip enough two-millisecond ticks to place that timestamp beyond the forty recorded samples.
- **Fix** Timestamp the synthetic frame at the twentieth sample using the session start and tick interval. The test still runs the actual stop and analysis paths.
- **Verification** A test overlay that delayed the first foreground sample by 100 ms reproduced the failure. The delayed case now passes for both a broken and a clean stream.

## Steam library watcher could not start on an ordinary local folder

- **Symptom** The first overlapped watcher returned access denied in a writable Windows temporary library before any changes were delivered.
- **Cause** Reopening the confined `os.Root` subdirectory handle with `ReOpenFile` failed with the requested asynchronous directory access.
- **Fix** Open a dedicated overlapped directory handle with sharing enabled, reject reparse points, and compare its volume and file ID with the confined handle before subscribing. Drain pending I/O on cancellation.
- **Verification** `TestLibraryRealWindowsNotifications` writes icons and backgrounds for two temporary games, rejects unrelated files and tests selection after recording. `TestLibraryTimelineReplacesOnlyTheSelectedGame` verifies that earlier game rows disappear while Windows events remain intact.

## A blocked DNS call could hide an interruption

- **Symptom** The first monitoring implementation reported an unavailable sample when a scheduled DNS lookup was still waiting after 900 ms. Fast failures produced a DNS incident while a silent resolver could leave none.
- **Cause** The watchdog discarded the state of a running query and treated it the same as a skipped measurement.
- **Fix** Mark the missed deadline only for a scheduled query with a full time budget. Keep the outstanding call in its single slot. Skip overlapping calls and leave recovery open until an observed reply. A late extra lookup on simultaneous ping loss cannot claim a full DNS timeout.
- **Verification** `TestMonitorStuckResolver` blocks the resolver, observes one timeout and one unavailable sample, then supplies a reply. `TestMonitorChecksDNSOnFirstPairedLoss` checks the extra lookup.

## Steam picker missed games in lettered catalog shards

- **Symptom** The first v42 picker path returned only part of the local catalog. Some games with cached images had no title or asset metadata.
- **Cause** The shard suffix was treated as two decimal digits. Steam also writes hexadecimal names such as `appinfo_af.vdf`.
- **Fix** Match exactly two hexadecimal digits and retain the limits on file count, size and parsing work. Use numeric cache directories as a fallback.
- **Verification** `TestSteamCatalog` exercises a lettered shard, both supported versions and truncated input. A local scan found 2,552 catalog records across all shards, up from 978 with the decimal-only filter. A separate local recording decoded both the selected icon and background without writing the files.

## Steam and its library window appeared as separate programs

- **Symptom** The picker listed `steam.exe` and `steamwebhelper.exe` separately. Selecting Steam missed connections from the library. A working storefront in a separate browser said nothing about delayed artwork in the client.
- **Cause** The old grouping rule assumed the launcher owned the visible window. Here Steam had no window and WebHelper owned both the visible library and the process tree that fetched content.
- **Fix** Group a known launcher helper through its actual parent chain even when it owns the window. Use the same grouping for the picker and recording, retain explicit helper selection and keep separately windowed games independent.
- **Verification** `TestLauncherWindowInHelper` reproduced one connection instead of eight before the fix. On the local Steam client, the new picker showed a single Steam row with eight connections. A 57-second recording kept all eight and the activity table included the WebHelper processes.

## Very short app delay marks were missed

- **Symptom** The app recording button worked. Two quick Ctrl+Alt+L taps delivered through desktop controls did not change the final mark count.
- **Cause** A complete short press could fall between 30 ms keyboard polls. Registration alone also has a known limitation in games with raw input.
- **Fix** Register the shortcut on a dedicated thread for app recordings, keep polling as a fallback and coalesce the two notifications. Release registration on stop. Leave the game stability listener unchanged.
- **Verification** `TestAppMarksStopAndDebounce` and `TestHotkeyRegisters`. Two taps from Steam and one from WhyNet appeared once each at 12.4, 28.1 and 40.7 seconds in Details and the report preview. These were control marks, with the window responding and a thread sometimes above 90%. The verdict left the cause open.

## A quiet page could still be waiting for images

- **Symptom** One Steam run showed 215 requests and zero failures, yet only 46 of 76 image requests had completed successfully when observation stopped.
- **Cause** Three seconds without events after the load event could stop the browser before the five-second timeout for silent requests. Request totals included cancellations and requests in progress. DOMContentLoaded also measured a different event from the first visible content.
- **Fix** Keep observing pending images within the existing time budget. Report first contentful paint, successful image requests, the last arrival and any requests still pending. Allow measured delays before the answer to trigger the image check. A long queue or a large download alone does not qualify.
- **Verification** `TestImageObservation`, `TestBrowserImageProgress`, `TestBrowserImageNotes` and `TestImageDNSBrowser`. A live run captured 30 silent requests, first content at 1.24 s and the last successful image at 6.94 s.

## The router could redirect a named DNS comparison

- **Symptom** The Quad9 protocol test returned `do53-udp` even when the query was sent to 8.8.8.8. A separate HTTPS query to Google returned NXDOMAIN.
- **Cause** The old comparison inferred the resolver from the destination IP of an ordinary DNS request. A forwarding router or network can change which service answers.
- **Fix** Keep system resolution as the baseline. Query each named alternative at its own certificate-verified DoH endpoint. Keep a failure phase for each image attempt and explain when the same two addresses consistently give opposite results.
- **Verification** `TestImageDoH`, `TestImageResolverSelection`, `TestImageFailureStages` and `TestImageDNSFacts`. In a live Steam check the system path succeeded twice in four attempts, Google and Cloudflare four times each, and Quad9 three times. The intermittent address later succeeded, so these results do not establish a permanent provider ranking.

## A DNS timeout looked like an empty DNS answer

- **Symptom** The comparison showed “No address” for a resolver that failed to answer both HTTPS requests.
- **Cause** Rows without an image attempt shared one label regardless of the recorded DNS outcomes.
- **Fix** Distinguish timeouts, lookup errors, skipped addresses and empty answers. Keep the score when an image attempt actually ran.
- **Verification** `TestImageDNSUnavailable` and `TestImageDNSConsole` cover the failed resolver, empty answers and mixed rounds. In the live case the same service answered over UDP while its HTTPS endpoint timed out.

## A working store and a failing image host had different DNS outcomes

- **Symptom** Steam opened while 30 requests to the image host timed out. The generic content verdict gave no way to tell whether a different server address helped.
- **Cause** The page-level DNS and TLS checks only verified the store. A separate content check could reach a server root without testing the failed image at the other addresses.
- **Fix** Compare a single eligible browser image on the current and three public DNS services. Steam used a single ten-digit `t` parameter on all 30 affected images. Drop that timestamp before the request and exclude other queries. Require repeated network failures and a consistently successful separate address pool. Show the measurements even when they provide too little evidence for a suggestion.
- **Verification** `TestImageDNSBrowser`, `TestImageDNSLab`, `TestImageDNSFacts` and `TestImageDNSView` cover selection, actual HTTPS responses, verdicts and both languages. The original replay gave 2/4 successes on the system and requests sent to 8.8.8.8, 4/4 on 1.1.1.1 and 3/4 on 9.9.9.9. A separate live Steam check passed all 215 requests and produced no comparison.

## A working Steam store showed a DNS warning and an unexplained HTTP/3 dash

- **Symptom:** The store returned HTTP 200 and all 215 browser requests succeeded. DNS was yellow even though both addresses passed certificate verification. HTTP/3 showed a dash and 0 ms while its background handshake recorded 168 ms and a peer close.
- **Cause:** Disjoint DNS answers immediately triggered a warning. The HTTP/3 timer measured how long the last step waited for the background result. A reply to a QUIC version query could also turn a timeout into a warning even when the site never offered HTTP/3.
- **Fix:** Keep both answers and their TLS evidence. After different answers, warn only if at least one of the two TLS checks did not succeed. Explain successful verification and optional HTTP/3 in the window, console and report. Omit the timer for skipped steps. Preserve the raw QUIC result and warnings for an advertised but silent service.
- **Verified:** `TestDifferentDNSAnswers`, `TestQUICOptional`, `TestQUICLab` and `TestSiteConnectionNotes` cover working and failing connections and both languages. A repeat on `store.steampowered.com` showed DNS success and optional HTTP/3 while still reporting timeouts on a separate image host.

## Identical Git revisions produced different Windows binaries

- **Symptom:** a local `wails build -platform windows/amd64 -trimpath` and a build from a clean Git export had different SHA-256 digests with the same tool versions and flags.
- **Cause:** the working copy mixed LF and CRLF endings. Go build IDs depend on source bytes and the executable embeds YAML verbatim. Matching the Go and YAML bytes reproduced the working copy's digest. Forcing LF throughout a second export also changed the bundled HTML and Windows manifest. Matching just these two files reproduced that digest.
- **Fix:** `.gitattributes` selects LF for Go sources, YAML in `rules/` and `locales/`, `frontend/index.html` and `build/windows/wails.exe.manifest`. Existing checkouts can retain older endings until refreshed. Use a fresh checkout for release builds.
- **Verified:** after normalization the working copy and fresh exports with Windows and LF defaults produced byte-identical Windows amd64 binaries using Go 1.27.5, Wails 2.17.1 and `-trimpath`. The six generated bindings also matched after normalizing line endings.

## A missed script stall and a warning about the working hosts fix (1.2.0)

- **Symptom:** A 641-byte page opened but its main script stopped at 20,810 of 591,767 bytes. WhyNet reported a slow page. Once a hosts override restored access, WhyNet advised deleting the working entry.
- **Cause:** The content step skipped the page host. Any successful request to a server also suppressed failures on that server. The first matching hosts rule used only the presence of a line.
- **Fix:** Retry one unfinished HTTPS asset on the original IP when the HTML identifies it unambiguously. Require positive body progress before calling a stall. Preserve the hosts evidence and require a failed system connection plus successful TLS at a different DoH address for the likely hosts verdict.
- **Verified:** `TestSameHostStall` covers stalls with and without a hosts entry. `TestWorkingHostsEntry` checks that a working override yields `all_ok` without an extra download. See also `TestPendingResourceSelection` and `TestMatch`. The real site with the existing hosts entry returned HTTP 200, no failed browser requests and `all_ok` on 2026-12-16. The failing connection was reproduced on a local HTTPS server.

## Failed sample requests exposed query parameters

- **Symptom:** A disconnected sample request included a signed query in the JSON evidence despite the cleaned sample field.
- **Cause:** The HTTP client embedded the original address in the outer URL error.
- **Fix:** Record the underlying transport error and keep the sample address free of credentials, fragments and queries.
- **Verified:** The disconnected retry in `TestSameHostStall` checks the serialized result for the private query.

## A consent script made Nexus Mods look slow

- **Symptom:** The page parsed in 1.1 seconds but a 4.6-second consent request triggered `content_late_server`.
- **Cause:** The ad list missed the consent service, so its timing counted as page content.
- **Fix:** Include the consent and advertising domains in the supplemental list.
- **Verified:** `TestAdList` and the consent timing case in `TestContentLab`. A live repeat got an HTTP 403 challenge, so the ordinary page was only verified in the lab.

## Undo gave no warning when a setting could not be read

After a completed fix, an access error or a missing adapter disabled undo without explaining why.
`inspectUndo` suppressed every error for completed changes. It now skips only confirmed outside
changes (`errOverwritten`) and reports the reverse action and read error for the affected setting.
`TestInspectUndoReportsUnreadableSettingAndAllowsRetry` verifies that the journal bytes and version
survive both errors and that undo becomes available when access returns.
`TestInspectUndoReadErrorBlocksOnlyTheSameSetting` checks that independent changes remain available.

## Windows changes and consent

An older window could undo a newer change because it rebuilt the batch after confirmation.
The window now retains a digest of the displayed journal. The executor checks it under the journal lock.
Failure to acquire the lock stops every command, including DHCP and cache cleanup.
An enabled proxy can change addresses between checks. Compare the address and the enabled flag.
A cancelled proxy check provides no evidence for disabling it. Check physical connectivity separately
from gateway selection so a missing route does not look like a disconnected cable.

Verified with temporary journals, competing locks and synthetic adapter and proxy states in
`internal/health/guards_windows_test.go`. Hosts round trips now use the production edit path.

## Reports and window actions

PAC queries survived export outside site mode. Clean URLs in every masked report, including JSON.
Global SSID substitution missed short names and damaged unrelated text. Mask the Wi-Fi field
on an export copy. The four modes are covered by `TestPACAndSSIDPrivacy`.

The HAR summary rounded 1250 ms to 1.3 s while `OwnStep` reported 1.2 s. The summary now
uses `own.shown_s` with a localized decimal separator and shows exact milliseconds when
rounding would yield zero. The report previously printed 0 ms even without a measurement.
It now omits that phrase when `shown_ms` is absent. Both languages label the slow-file
threshold as inclusive of 3 s. Verified with `TestHARReportTime`, `TestHARPrivacy` and
`frontend/src/harTime.test.mjs`.

An update could restart a busy window and a delayed HAR import could start a check after dismissal.
Use the shared busy flag and check the original dialog after awaiting the read. Verified with
`TestUpdateRespectsActiveCheck` and isolated JavaScript handlers with delayed responses.

After a HAR comparison checked a different page, Repeat and the report used the new address
while Check and the browser action still read the old input. The window received only the host.
Pass the normalized `HARPage` address in `HARInfo.page` and apply it only after a successful
fresh check in site mode, preserving any edits made during the import. A failed recheck now
restores the previous result and lets the user retry. Verified with `TestHARComparisonUsesSamePage`,
`frontend/src/harAddress.test.mjs` and isolated handlers using synthetic files and stubbed checks.

## Site and game evidence

Timeouts looked like dead links, and empty logs or unexplained failures could give an all-clear.
Require both resolvers to confirm a missing domain and a successful main response in visible mode.
Require proxy-specific evidence before blaming the proxy. Include HTTP errors from HAR files
without inferring that another browser succeeded. See `rules/site_evidence_test.go` and `TestMatch`.

Independent spikes looked simultaneous. Disagreeing controls now give a partial result.
Silent links cannot explain a lag or improve a latency comparison. Verified with
`TestControlCoincidence` and `TestSilentLinkComparison`.

Slow replies from a router alone could blame Wi-Fi or a cable. A rise from 1 to 25 ms
entered the p95 check without confirmation, while a 90 ms spike counted as confirmed
when both controls skipped that tick. Compare each delay or loss with both controls
at the same tick. Keep raw router statistics and require enough shared delays to reach
p95 across all replies. A gap matters only if it can change the result.
`TestRouterJitterWithIndependentControls` checks isolated and simultaneous delays,
timeouts, missing readings, conflicting controls and the p95 boundary.

## Program recordings

Waiting for elevation consumed recording time. A connected helper could fail before starting ETW.
Start the timer after preparation, require a ready line and report an unexpected disconnect.
Reject a recording if no TCP table read succeeded. Test the protocol with a pipe in
`TestHelperStartAndDisconnect`. Native elevation and real ETW capture require a separate manual run.

A cancelled check still attempted pings and unsupported IPv6 pings looked lost.
Skip unsupported probes and check cancellation before each attempt. Rank before active name
lookups to limit them to 20 servers. Verify with synthetic traffic and call counts in
`rules/measurements_test.go`.

## HTTP/3 probe traps (x/net/quic)

- **Symptom:** a handshake that simply timed out read as `CONNECTION_REFUSED`, and a handshake with a server through the lab's fake network never completed.
- **Cause:** with the package's own handshake timeout left on, a local timeout is reported as a refusal by the peer. And the endpoint drops every datagram from a peer it did not dial: the lab dials another address than the one it was asked for.
- **Fix:** `HandshakeTimeout: -1` so the context deadline decides, and `ep.Dial` gets `raw.RemoteAddr().String()` of the connected socket, not the requested address. A refusal by the server is told by the error text `peer closed connection` (the type is not exported).
- **Verified:** `TestQUICLab` (silent, closed, foreign certificate) and `TestLab` cases with an HTTP/3 server on loopback.

## ISP stub pages in windows-1251 were not recognised

- **Symptom:** a stub page in windows-1251 gave `sni_blocked` instead of `isp_stub`, and its title was unreadable in the report.
- **Cause:** the markers are UTF-8 and were searched in the raw bytes. This was a known `shortcut:` in `internal/probe/http.go`.
- **Fix:** a page that isn't valid UTF-8 is searched both as it is and decoded from windows-1251, so a UTF-8 page with one broken byte keeps working.
- **Verified:** the lab case "unlisted stub in windows-1251" failed before the fix and passes after it. No live ISP stub in this encoding has been seen yet.

## CI: "found leaking pinned pointer" in the rules tests

- **Symptom:** the first CI run with the HTTP/3 lab server (Go 1.26.0, `-race`) ended with `runtime.Pinner: found leaking pinned pointer` in `whynet/rules`.
- **Cause (likely, not reproduced here):** Go before 1.26.2 corrupts memory on Windows when an unconnected UDP socket waits for a datagram ([golang/go#78041](https://github.com/golang/go/issues/78041)). The lab's QUIC server reads that way; the app's own attempt uses a connected socket. Nine lab runs on 1.26.0 without `-race` on the author's PC did not show it.
- **Fix:** `go 1.26.12` in `go.mod`, so CI and every build get a toolchain with the fix.
- **Verified:** by CI runs after the change, see the history of the `claude/http3` branch.

## Windows race tests could not start with the local compiler

- **Symptom:** `go test -race` stopped with “requires cgo”. Trying Zig 0.14.1 as the C compiler gave unresolved Windows synchronization functions. Even with the extra import library, ThreadSanitizer stopped before the first test with allocation error 87.
- **Cause:** this Windows setup had no C compiler on PATH. The alternate linker produced a test binary that the Go 1.26.12 race runtime could not start.
- **Fix:** use a compatible x64 MinGW-w64 GCC and set `CGO_ENABLED=1` for the test process. A portable compiler on the shell's PATH is sufficient.
- **Verified:** `go test -race -count=1 ./...` passed locally on Windows amd64 with Go 1.26.12 and WinLibs GCC 16.2.0 (POSIX, UCRT).

## CI: a child process test failed only with `-race`

- **Symptom:** `TestQUICChildFailures/child-garbage` got "the attempt did not end" after 1.02 s.
- **Cause:** a program built with `-race` sleeps one second before it exits, and the test's step waited exactly one second. The app waits 12 s.
- **Fix:** the test's timeout gives the step three seconds.

## zapret 2 (Flowseal 2.0.0) was not seen, so a running bypass read as "not running"

- **Symptom (expected from the code, no report yet):** with Flowseal 2.0.0 started by its `general*.bat`, a cut site gives `dpi_off`, "the bypass is installed but not running". Started as the `zapret` service it was recognised.
- **Cause:** since 2.0.0 (2026-12-03) the bundle runs `winws2.exe`, and `markers.yaml` knew only `winws.exe`. The WinDivert driver was there, so `local.dpi_installed=true` with `local.dpi_tool=none`. An unreadable process list gave the same false "none".
- **Fix:** `winws2.exe` in `dpi_processes`; `dpiTool` says `unknown` when the process list could not be read and no known service runs, and `dpi_off` needs `none`. Folder layout, list files, the IPSet Filter placeholder and `game_filter.enabled` are the same in the 2.0.0 sources.
- **Verified:** `TestZapretProcesses`, `TestDPITool`, a rules case; a harmless sleeping program named `winws2.exe` in a bundle-like folder was missed before the change and found after it, with its lists. Not seen with the real Flowseal 2.0.0.
