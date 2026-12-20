# WhyNet 2.6.1 audit corrections

The numbers follow the Ponytail audit of 2.6.0 (`26280d4`). Tests use simulated failures, documentation addresses and temporary storage. The checks below require no changes to Windows network settings.

## Settings and reports

| ID | Symptom and cause | Correction | Verification |
| --- | --- | --- | --- |
| 1 | WhyNet could offer to replace a working manual DNS server. A missing address counted as a failure, and a successful second probe was ignored. | [Check every manual IPv4 address](windows-measurements.md#execution) against the adapter and both probes before testing DHCP. Keep the original ordered list for undo. | `TestDNSRepairRequiresEveryAddressAndWorkingDHCP` checks the rules, action and undo, including absent, mixed and incomplete samples. |
| 2 | Bare proxy credentials survived URL redaction in settings and repair records. | Strip each login in a Windows proxy list before processing embedded URLs in text and JSON. Keep the original settings intact. | `TestProxyCredentialsHiddenAcrossReports` covers enabled and disabled proxies, mixed schemes, IPv6 and repair records. |
| 3 | A failed public lookup or a VPN left a directly assigned public IPv4 visible. | Mask all public IPv4 addresses on active adapters and the separately observed egress address. | `TestAdapterAddressMaskIndependentOfPublicLookup` |
| 6 | A login such as `dns` changed step IDs and made the saved file unreadable. | Preserve the report schema and identifiers while filtering free text and external keys. | `TestMaskedArchivePreservesSchema` writes and opens both languages with colliding logins. |
| 7 | Settings selected the first gateway while traffic followed another interface. | Use one physical adapter and IPv4 MTU throughout the run and its reference. Show the data source and flag an uncertain route. | `TestNetworkMeasurementsReuseSeriesAndRunIndependently` and `TestPathFallbackDoesNotPretendToKnowTheRoute` |
| 8 | Subtracting a reset unsigned error counter produced a huge positive delta. | Keep the final count and mark that interval incomplete. | `TestAdapterErrorsExcludeReset` covers a reset, unchanged counts and growth by 9 or 10. |
| 12 | A partial hosts scan hid a confirmed problem in the saved card. | Apply the [same status priority](reports.md#format-and-limits) to the saved labels. Skip predicates and repair instructions. | `TestArchivedHealthPreservesProblemOnPartialStep` |

## Measurements and command line

| ID | Symptom and cause | Correction | Verification |
| --- | --- | --- | --- |
| 4 | Two premature Windows echo timeouts could start a monitoring incident. | Mark a premature return as unknown before the monitor counts misses. | `TestMonitorEarlyTimeoutPairIsNotAnOutage` compares 9, 47 and 650 ms. |
| 5 | A TCP socket already open at the first poll could look like a new reset. | Treat its age as unknown in the common recorder. | `TestRecorderFirstSnapshotMatchesWatch` checks both recording modes. |
| 9 | Two failed IPv6 attempts could exhaust the CDN sample despite an available IPv4 address. | Prefer the other family in the second DNS answer. Keep the two-attempt cap and stop on an HTTP response. | `TestAssetRetryChangesFamily` and `TestAssetRetryAndDeadline` |
| 10 | Suspiciously fast external echoes suppressed a genuine gateway spike. | Exclude only the external measurements from the summaries and correlations. Retain the individual samples. | `TestSubMillisecondExternalEchoKeepsGateway` and `TestGatewaySummaryWithLocalEcho` |
| 11 | Two link-local DNS addresses on different interfaces collapsed into a single target. | Keep the IPv6 scope when recording, deduplicating and querying the address. | `TestDNSAddressUsesIPv6InterfaceOnlyForLinkLocal` and `TestLinkLocalDNSKeepsInterfaceInQueries` |
| 13 | Multiple CLI modes silently selected one branch. Health validation depended on the traffic flag. | Validate the selected mode and its options before dispatch. | `TestExclusiveModes` covers all 28 pairs with and without a target. |
| 14 | Three copies of the CLI table printer treated empty notes differently. | Share one writer and let each caller set the spacing. | `TestWriteAppTable` covers indentation, absent notes and empty tables. |
| 15 | An unused health wrapper and obsolete clock captions outlived their callers. | Use `RunWith` in the [architecture map](architecture.md) and remove only the unused symbols. | The window and CLI still run 18 steps including `health_clock`. Check with `go test ./...` and `whynet-cli -health -save`. |
