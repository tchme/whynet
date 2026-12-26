# WhyNet 2.8.1 audit corrections

The baseline is `v2.8.0` (`c918cf2`). The regressions below use synthetic recordings, loopback listeners and temporary files. None requires a personal browser export, a change to the Windows network configuration or an elevated capture.

## Site and browser evidence

| Symptom and cause | Correction | Verification |
| --- | --- | --- |
| A pasted address such as `example.org/login?next=https://example.com` failed because the inner scheme prevented HTTPS normalization. Site mode also accepted file and FTP URLs as web pages. | Detect the outer scheme before the path, query or fragment. Allow HTTP and HTTPS in site mode. Keep game server ports and remove private parameters when preparing a repeat. | `TestTarget`, `TestHARPage`, `TestToolOptions`, `TestArchiveDeltasAndBadFiles` |
| A HAR with only cancelled requests, non-network entries or long polls could get a clean verdict. The minimum used the total row count. | Require at least five usable requests on the selected page. Keep the original row count for display. Limit pasted, clipboard and file input to 200 MiB, including a file growing during the read. | `TestHARNeedsNetworkEvidence` and `TestUnreadableHARFile` cover unusable entries, a directory and an oversized file. |
| A 404 or a download with only headers looked successful. Subtracting failures from all requests also counted cancellations. | Count completed transfers with a successful status or 304. Keep completion evidence from logs that omit the response event. Compare only the server if the file URL was redacted or the method was not GET. | `TestHARComparisonRequiresCompletedResponse`, `TestHARNoFileMatchAfterRemovingQuery`, `TestOwnStep` |
| An unrelated success could suppress a QUIC failure. A query-free path had been used as the retry key regardless of method or order. | Require a later completed success with the same method and original URL. The temporary lookup stays inside the browser aggregation. Only the sanitized file URL goes into the file table. | `TestTransferNeedsSameLaterRequest`, `TestBrowserTransferEvidence`, `TestImageDNSBrowser` |
| Fetch requests, extensionless files and failures beyond the first 30 rows disappeared from QUIC totals. | Count explicit failures before shortening the visible table to ten rows. Keep the existing static GET restrictions on active comparisons. | `TestBrowserTransferEvidence`, `TestTransferCountBeforeTruncation`, `TestTransferHAR` |

## Stability and app checks

| Symptom and cause | Correction | Verification |
| --- | --- | --- |
| Local echo errors and panics looked like packet loss in a game, a trace or a load test. | Only count a completed measurement. Keep actual timeouts, skip unmeasured trace hops without losing later hops and leave an empty series out of delay comparisons. | `TestEchoErrorIsNotLoss`, `TestSessionPanicContained`, `TestLoadSkipsFailedMeasurements`, `TestLoadFacts` |
| The verdict could blame the router when every local ping attempt failed before it could measure anything. | Give an unmeasured link its own state in the analysis, rules, window and reports. Reserve the silent state for measured timeouts. | `TestUnmeasuredLinkVerdict`, `TestLiveMatch`, `TestLiveMissingAndSilent` |
| A gap shifted later samples in the running graph, turned red as packet loss in the final graph and could make the second run look better. | Keep the missing time slot, draw it in gray and omit comparisons without any attempts. Actual timeouts still compare by loss. | `TestMissingPingKeepsTimeSlot`, `TestUnmeasuredLinkVerdict`, `TestUnmeasuredLinkComparison`, `TestSilentLinkComparison` and `frontend/src/series.test.mjs` |
| A late reply from the original server could overwrite a discarded sample after switching to the last responding hop. | Check the current destination under the session lock. Require a real missed reply before selecting a substitute. | `TestStandInIgnoresLateReply`, `TestSessionStandIn` |
| A 0 ms Windows reply disappeared from a support chart. A period of total loss displayed zero delay in a report. | Distinguish intervals without replies from measured zero latency. Show missing measurements separately from an actual 100% loss. | `TestSupportLetterZeroPing`, `TestLiveMissingAndSilent`, `TestEchoErrorIsNotLoss` |
| Failed UDP server ping measurements could count as either a reply or a loss. A synthetic proxy address could be mistaken for the remote server. | Preserve ICMP errors across the app boundary. Count only completed IPv4 attempts on real endpoints. Keep recorded UDP traffic separate from ICMP. | `TestUDPNeedsRealPingEvidence`, `TestUDPTimeoutStillCounts`, `TestIPv6SkipsIPv4Ping` |
| The app table and reports joined IPv6 addresses and ports with a bare colon. | Format TCP and UDP endpoints with `net.JoinHostPort`, including the domain table. | `TestAppIPv6Display`, `TestAppDomains` |
| Repeating an app check could carry over the previous DNS/SNI choice when the checkbox was hidden. | Clear it when preparing a saved report and ignore the hidden choice on the result screen. An explicit picker choice still works for normal recordings. | The app options test in `frontend/src/diagnostics.test.mjs` and a synthetic repeat from the archive screen. |

## Windows settings and reports

| Symptom and cause | Correction | Verification |
| --- | --- | --- |
| A listening proxy could be offered for removal because a login was passed as part of the address. | Parse each mapping, remove the login before lookup, use the scheme's default port and return an unknown state for invalid settings. | `TestProxyAddrs`, `TestWorkingProxyWithLogin` |
| A remote file PAC could look like a missing local file. | Accept an absolute local file on a drive for the existence check. Leave unsupported locations, malformed URLs and unreadable files unresolved. | `TestPACNeedsLocalEvidence` |
| Case differences and short names exposed profile folders in Windows paths. | Mask the profile component under a drive's Users directory in report text and JSON. Preserve original observations and unmasked output. | `TestMaskedWindowsProfilePaths`, `TestMaskedArchivePreservesSchema` |
| A healthy UDP verdict appeared as a new problem in saved comparisons, while errored steps were omitted. | Treat `app_udp_ok` as a healthy result and include measurement errors in step differences. | `TestArchiveIssuesMatchMeasurements` |
