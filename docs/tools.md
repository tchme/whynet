# Connection monitoring, Windows events and server tests

The Tools tab and `whynet-cli` use `internal/inspect.Run`. Only one check can run at a time. The window retains the last complete result of each tool in memory. Selecting another tool, changing language or editing a parameter leaves the previous report intact. Finish returns the observed interval. Cancel discards the active test.

## Connection monitoring

Choose 15, 60 or 180 minutes, or run `whynet-cli -monitor 15`. Ctrl+C ends the CLI observation early. Keep the application running. There is no background service or scheduled task.

- The physical IPv4 gateway is selected at the start using the same logic as latency under load. A VPN on the route is recorded separately. A silent or unavailable gateway cannot by itself establish an outage.
- Once a second, send a concurrent ICMP check to the gateway, `77.88.8.8` and `1.1.1.1`. Each echo has 650 ms. Check the A record of `example.com.` through the Windows resolver using [DNS_QUERY_WIRE_ONLY](https://learn.microsoft.com/en-us/windows/win32/dns/dns-constants) normally every ten seconds. Repeat during the first few samples of an interruption and while a DNS incident is open.
- A tick has 900 ms. An extra DNS lookup on the first pair of misses can use the time left in that tick. Only a scheduled lookup gets a full timeout. A blocked system call keeps its own slot until it exits. No second call to that target can pile up behind it.
- Both external probes missing opens an external incident. A reply from either ends it. If both answer and DNS fails, a DNS incident starts. A DNS reply records recovery. An unobserved recovery has no end time. Missing measurements are distinct from negative responses.
- A sampling gap over two seconds separates observations. Elapsed sleep does not extend an incident. The report retains 512 incident rows at most and counts all replies and misses. A pattern needs at least three closed episodes of the same kind at least ten seconds apart. Intervals may vary by the greater of two seconds or ten percent. Sampling gaps and truncation suppress pattern claims.

The result includes start and recovery times, approximate duration, per-target replies and attempts, unknown counts, evidence of very fast local replies and any recurring interval. An isolated failed echo can reflect ICMP filtering.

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
| `watch_*` | Suspect local replies, concurrent router loss, periodicity, paired external misses, DNS failure, incomplete data, quiet interval |
| `log_*` | Reset, startup failure, DHCP problem, failure after resume, disconnection, DNS timeout, incomplete data, quiet interval |
| `series_*` | Rate limit, unsupported HEAD, incomplete series, split by IP, mixed results, failed series, successful series |

The UI offers a relevant follow-up only for a matching observation. A suggested tool opens its settings. A failing public content host can populate the server test directly. A Steam timeline opens the local picker. No transfer starts on navigation. A partial [load test](stability.md#latency-under-load-230) can offer 16 → 64 or 64 → 256 MiB when both external baselines are usable, a short transfer reached its limit and no stage failed. The button names the new total and explains the extra traffic. A click starts that separate test. There is no automatic retry.

See [app delays and download rates](appcheck.md#stage-5-steam-timeline-and-download-rates-240) for the other two recording options. The Markdown report and the window share labels, summaries and rows. JSON includes bounded raw measurements and the rule verdict. A language change reformats existing measurements locally.
