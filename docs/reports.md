# Saved reports and support requests

## Privacy on export

The window and CLI use the same privacy setting for a saved report and its suggested filename. Previously, a site, game server or app name could expose the target in the filename. A different capitalization of the computer name could also bypass masking in the text and embedded JSON.

Masked exports use the check's recorded private values. Computer names match regardless of case, including `.local` and `.lan` addresses and the ASCII form of internationalized names. A matching label inside an unrelated public domain stays readable. Exporting with masking off (CLI `-save -no-hide`) keeps the original target. The CLI `-json` stream is raw diagnostic data. Neither the in-memory check nor existing files are rewritten.

`TestMaskedLocalExportTarget` checks text, JSON keys and values, URL structure and archive reopening in both languages. `TestMaskedUnicodeLocalTarget` covers internationalized names even when a matching Windows login replaces the computer's mask. `TestLocalTargetReportNames` covers the window's three target-based filename suggestions with masking on and off.

## Opening and comparing

Open **Reports** and choose a local WhyNet Markdown file, or drop one or two `.md` files on the window. Drop onto a particular card to replace it. The HAR import dialog continues to accept browser records separately. Opening a report makes no network requests and leaves current measurements, history, repair plans and undo state intact. Closing the window discards both imported cards.

The first card is the reference for the second. Use **Swap reports** to reverse the comparison. The table aligns metrics by stable identifiers. New and missing findings come from the stored observations, including failing or warning steps, saved diagnoses and individual Windows findings. A missing row does not establish that the issue was repaired. A skipped probe, changed rules or a shorter recording can also explain the difference. Comparing different check types or targets shows the two summaries without a change list. Health reports compare the original observations before repairs. The original report text includes subsequent repairs and rechecks.

**Prepare to repeat** opens the corresponding form. The user starts the check separately. Settings available for reuse depend on what the file retained.

| Check | Reusable settings |
| --- | --- |
| Site | Validated public host and page path, without credentials, query or fragment |
| Popular sites, Windows | The corresponding check with the current built-in configuration |
| Games | Public server with its optional game port and the timeline option |
| Latency under load | 16, 64 or 256 MiB budget |
| App | Executable basename for the running program, library scrolling, background recording or event correlation when available |
| Connection monitoring | Requested minutes, optional public endpoint and event correlation |
| Windows events | One or 24 hours |
| Server test | Public host and number of attempts |

Game reports used to lose both comparison and repeat when a port such as `27015` failed the HTTPS server check. The viewer now parses the game address offline and checks the public host separately. ICMP comparisons use the normalized host alone. The repeat form keeps ports from 1 to 65535 and drops URL paths, queries and fragments. `TestGameArchiveTargetWithPort` checks both languages, mixed port formats and blocked targets.

The viewer never replays account data, HAR requests or a repair action. It cannot restore redacted AppIDs. FPS, UDP, transfer counters and online artwork checks require a fresh selection. Changing the language rerenders the comparison with the bundled labels and preserves the original report text.

## Format and limits

- `internal/report/archive.go` reads the final fenced JSON followed by a recognized Russian or English WhyNet footer and version. Both three- and four-backtick fences are accepted. UTF-8 BOM and CRLF are supported. A footer identifies the format and does not authenticate the file.
- The window accepts regular files on local drives up to 16 MiB each. A failed two-file import changes neither slot. A reader that finishes after the eight-second deadline cannot update the window.
- A bounded, typed projection keeps the saved verdict and measurements. It accepts masked values outside the fields it needs and skips packet data, repair instructions, page contents and other large evidence. Imported Markdown is escaped text. The original preview shows up to 256 KiB before the raw section. Use the original file for unabridged evidence.
- Masked exports preserve check identifiers, status codes, timestamps and fact names, including when a login matches part of a name. WhyNet removes proxy credentials from the text and embedded evidence and masks public IPv4 addresses assigned to adapters even if the public IP lookup fails.
- Windows cards combine the saved step status with the saved finding's area and kind using the same priority as the live view. A confirmed problem remains visible after a partial check. Imported findings cannot run rules or create a repair plan.
- Tests include all nine check types, both languages, incomplete or malformed files, comparison direction, local file restrictions, escaping and an independent history store.

## Support requests

After **Connection monitoring** or a game ping measurement, select **Prepare a support request**. Review the text and copy it or save a local HTML file with charts. WhyNet does not send mail, upload the document or contact a provider.

`internal/report/support.go` builds the request from timestamps with UTC offset, response counts, delays, outage intervals, and relevant limitations. The monitor can include a count of successful HTTPS checks, without the service name. The monitor chart counts missed replies per minute. The game chart uses maximum observed latency per interval. Hatching represents missing measurements. A missed ping is insufficient evidence of an outage.

The request omits process names, credentials, private targets, Wi-Fi names, raw Windows events and full reports. The saved document contains no scripts or external resources. Open it locally to print it or attach it to a support ticket.
