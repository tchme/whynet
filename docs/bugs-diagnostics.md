# Diagnostics after 1.1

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

An update could restart a busy window and a delayed HAR import could start a check after dismissal.
Use the shared busy flag and check the original dialog after awaiting the read. Verified with
`TestUpdateRespectsActiveCheck` and isolated JavaScript handlers with delayed responses.

## Site and game evidence

Timeouts looked like dead links, and empty logs or unexplained failures could give an all-clear.
Require both resolvers to confirm a missing domain and a successful main response in visible mode.
Require proxy-specific evidence before blaming the proxy. Include HTTP errors from HAR files
without inferring that another browser succeeded. See `rules/site_evidence_test.go` and `TestMatch`.

Independent spikes looked simultaneous. Disagreeing controls now give a partial result.
Silent links cannot explain a lag or improve a latency comparison. Verified with
`TestControlCoincidence` and `TestSilentLinkComparison`.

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

## CI: a child process test failed only with `-race`

- **Symptom:** `TestQUICChildFailures/child-garbage` got "the attempt did not end" after 1.02 s.
- **Cause:** a program built with `-race` sleeps one second before it exits, and the test's step waited exactly one second. The app waits 12 s.
- **Fix:** the test's timeout gives the step three seconds.

## zapret 2 (Flowseal 2.0.0) was not seen, so a running bypass read as "not running"

- **Symptom (expected from the code, no report yet):** with Flowseal 2.0.0 started by its `general*.bat`, a cut site gives `dpi_off`, "the bypass is installed but not running". Started as the `zapret` service it was recognised.
- **Cause:** since 2.0.0 (2026-12-03) the bundle runs `winws2.exe`, and `markers.yaml` knew only `winws.exe`. The WinDivert driver was there, so `local.dpi_installed=true` with `local.dpi_tool=none`. An unreadable process list gave the same false "none".
- **Fix:** `winws2.exe` in `dpi_processes`; `dpiTool` says `unknown` when the process list could not be read and no known service runs, and `dpi_off` needs `none`. Folder layout, list files, the IPSet Filter placeholder and `game_filter.enabled` are the same in the 2.0.0 sources.
- **Verified:** `TestZapretProcesses`, `TestDPITool`, a rules case; a harmless sleeping program named `winws2.exe` in a bundle-like folder was missed before the change and found after it, with its lists. Not seen with the real Flowseal 2.0.0.
