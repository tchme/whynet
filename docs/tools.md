# Connection monitoring, Windows events and server tests

The Tools tab and `whynet-cli` use `internal/inspect.RunWith`. Only one check can run at a time. The window retains the last complete result of each tool in memory. Selecting another tool, changing language or editing a parameter leaves the previous report intact. Finish returns the observed interval. Cancel discards the active test.

## Connection monitoring

Choose 15, 60 or 180 minutes, or run `whynet-cli -monitor 15`. Ctrl+C ends the CLI observation early. Keep the application running. There is no background service or scheduled task.

- The physical IPv4 gateway is selected at the start using the same logic as latency under load. A VPN on the route is recorded separately. A silent or unavailable gateway cannot by itself establish an outage.
- Once a second, send a concurrent ICMP check to the gateway, `77.88.8.8` and `1.1.1.1`. Each echo has 650 ms. An early Windows timeout counts as an unavailable measurement. Two early timeouts in one tick cannot open an incident. Check the A record of `example.com.` through the Windows resolver using [DNS_QUERY_WIRE_ONLY](https://learn.microsoft.com/en-us/windows/win32/dns/dns-constants) normally every ten seconds. Repeat during the first few samples of an interruption and while a DNS incident is open.
- A tick has 900 ms. An extra DNS lookup on the first pair of misses can use the time left in that tick. Only a scheduled lookup gets a full timeout. A blocked system call keeps its own slot until it exits. No second call to that target can pile up behind it.
- Both external probes missing opens an external incident. A reply from either ends it. If both answer and DNS fails, a DNS incident starts. A DNS reply records recovery. An unobserved recovery has no end time. Missing measurements are distinct from negative responses.
- A sampling gap over two seconds separates observations. Elapsed sleep does not extend an incident. The report retains 512 incident rows at most and counts all replies and misses. A pattern needs at least three closed episodes of the same kind at least ten seconds apart. Intervals may vary by the greater of two seconds or ten percent. Sampling gaps and truncation suppress pattern claims.

The result includes start and recovery times, approximate duration, per-target replies and attempts, unknown counts, evidence of very fast local replies and any recurring interval. An isolated failed echo can reflect ICMP filtering.

### Recovery after an unavailable sample

The tracker used to forget an external incident as soon as a tick was unavailable. If a whole tick was absent, it could count the skipped second toward a continuous interval instead. A reply from either external control now records recovery up to two seconds after the last paired miss. A fresh pair of misses after an unknown or skipped tick starts a separate incident. A longer pause leaves the previous recovery unobserved.

The table omits duration when the observed failures do not cover the interval. The support request lists the observed misses and the later reply separately. The JSON fields `last_seen_s`, `checks` and `restored_s` keep their existing meanings. `TestRecoveryAfterUnknownSample` checks the time boundary, repeated loss and a separate DNS failure. `TestMonitorRecoveryEvidence` checks both languages across midnight.

## Optional observations (2.5.0)

The default monitor still uses only the original controls. `whynet-cli -monitor 60 -correlate -traffic example.org` illustrates the three independent options.

- A public hostname or IP adds a fresh series-style HTTPS request at the start and every 30 seconds, up to 360 attempts. Only the server name survives URL parsing. Each attempt resolves addresses again, selects a public address, connects over TCP, verifies TLS and requests `HEAD /`. There is no request body, redirect following, cookie or page download. A 429, 405, 501, unavailable address or stuck resolver ends the service observations while the other probes continue. Finishing during a request leaves its outcome unknown.
- The service table records the four durations, response status and whether **both** external addresses replied immediately before the request. This is a point in time. A working endpoint says nothing about a specific voice call, signed-in page, CDN object or game session.
- `-traffic` requests a separate Windows permission for [inbound and outbound process totals](stability.md#traffic-at-the-time-of-a-delay-250). Live counters appear in the window. Anonymized ranks remain in JSON and Markdown, including with `-no-hide`. Declining the prompt leaves the network check running.
- `-correlate` reads the eight event sources below, keeps events inside this recording and merges them by timestamp with outage boundaries, large signal changes, simultaneous latency spikes, service failures and recoveries, and traffic peaks when enabled. The same option is available for normal app recordings and game checks in the window. Partial reads and caps are reported. This timeline cannot establish causation.

For a simultaneous spike both external latencies must increase by at least 30 ms over their respective recent medians. Keep up to 60 successful pairs, require 10, reset after a sampling gap and group peaks at most two seconds apart. Preserve the strongest sample in each of the first 128 groups. One-minute reply and miss counts feed the [support charts](reports.md#support-requests).


## Windows events

Use `whynet-cli -events 1` or `-events 24`. This reads existing logs, including times when WhyNet was closed. It does not enable logging, modify channels or elevate. Each source is queried separately, newest first, with a six-second overall deadline and up to 64 rows per source. Missing permissions, query failures, truncation and timeouts are visible in coverage.

| Source | Event IDs | Observation |
| --- | --- | --- |
| NetworkProfile | 10000, 10001 | Connection and disconnection |
| WLAN-AutoConfig | 8001, 8002, 8003 | Wi-Fi connection, failed connection and disconnection |
| DHCP Client | 1001, 1002, 1003, 1005, 1006 | Address or lease issues |
| NDIS | 10400 | Adapter reset started |
| Kernel-PnP | 410, 411 | Network-class device start and startup failure |
| Kernel-Power / Power-Troubleshooter | 42 / 1 | Sleep and resume |
| DNS Client | 1014 | Name resolution timed out |

[EvtQuery](https://learn.microsoft.com/en-us/windows/win32/api/winevt/nf-winevt-evtquery) runs on its creating OS thread. [EvtRender](https://learn.microsoft.com/en-us/windows/win32/api/winevt/nf-winevt-evtrender) reads system properties. Only the time, code, allowlisted source and category survive. No XML, message body, device identifier, SSID, account or queried domain goes into the result. Events within two minutes after resume are labelled for comparison. The label alone cannot establish cause.

## Server test

Use `whynet-cli -series 10 example.org`. The CLI accepts 10 through 30 attempts. The window offers steps of five. Each attempt resolves the public hostname again, rotates among returned public addresses, opens a fresh TCP connection on port 443, verifies TLS for the original host and sends `HEAD /` over HTTP/1.1. A supplied public IP skips DNS. The certificate must be valid for that IP.

The parser discards paths, queries and fragments. Credentials and unsupported ports are rejected. No cookies, redirects or response bodies are used. Response headers are limited to 16 KiB. Each attempt has four seconds with a one-second pause before the next. An HTTP 429, 405 or 501 stops further attempts. A missing usable address or an unexpected internal failure also stops the series. A refusal of HEAD can be specific to the method.

The report shows the stage of failure, status code, timeout count, median successful time and slowest time across all attempts. An address difference requires at least two successes at one IP and two transport failures at another, with no contrary transport outcomes. The server sees the test IP and the hostname. Ordinary DNS and routing caches still apply.

## Rules and next checks

`rules/tools.yaml` is embedded separately from signed rule bundles. The first matching rule is scoped by `tool`. `TestToolRules` exercises each verdict.

| Family | Priority |
| --- | --- |
| `watch_*` | Suspect local replies, concurrent router loss, periodicity, paired external misses, DNS failure, service failure with replies, other service errors, incomplete service or network data, quiet interval |
| `log_*` | Reset, startup failure, DHCP problem, failure after resume, disconnection, DNS timeout, incomplete data, quiet interval |
| `series_*` | Rate limit, unsupported HEAD, incomplete series, split by IP, mixed results, failed series, successful series |

The UI offers a relevant follow-up only for a matching observation. A suggested tool opens its settings. A failing public content host can populate the server test directly. A Steam timeline opens the local picker. No transfer starts on navigation. A partial [load test](stability.md#latency-under-load-230) can offer 16 → 64 or 64 → 256 MiB when both external baselines are usable, a short transfer reached its limit and no stage failed. The button names the new total and explains the extra traffic. A click starts that separate test. There is no automatic retry.

See [app delays and download rates](appcheck.md#stage-5-steam-timeline-and-download-rates-240) for the other two recording options. The Markdown report and the window share labels, summaries and rows. JSON includes bounded raw measurements and the rule verdict. A language change reformats existing measurements locally.
