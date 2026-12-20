# Windows network measurements (2.6.1)

**Check Windows** and `whynet-cli -health` run ten [settings checks](health.md) and eight measurements together. The window shows one overall result followed by expandable measurements. Each row, including a failed or incomplete one, has its own entry in the report. Use the longer [stability check](stability.md) or [monitor](tools.md) to investigate a problem that did not occur during the sample.

## Execution

`health.RunWith` starts the measurements alongside the existing adapter counter window of eight seconds. Results return in display order. Progress emits each completed step and can revise its status when a later fact affects a rule. The app allows one minute for the full check. The new steps have independent limits of eight seconds for events, address families and CDNs, or twelve seconds for the longer series. A worker publishes a complete result once. Cancellation, panic or a late return cannot overwrite another result.

Loss, latency and optional per-app correlation share one echo series. The earlier IPv6 settings check and the family comparison share the same six possible TCP connects. WhyNet selects a physical adapter once using the route to 1.1.1.1. Link speed, Wi-Fi readings, error and traffic counters, gateway, IPv4 MTU and the reference snapshot use that selection. When the route uses a VPN or cannot be read, WhyNet prefers a physical adapter with a gateway. The window and CLI identify the adapter and flag an uncertain external route. DNS and address checks still cover all active physical adapters.

The DNS settings check and the five-query series start together. A repair can appear only after both finish. Each manual IPv4 address must appear among that adapter's effective servers, fail the settings probe and time out in all five samples. An omitted address, a failed measurement or a DNS error reply cannot qualify. Contradictory replies stay visible as an incomplete check. A separate query must confirm a different, working DHCP resolver on the same adapter. A link-local IPv6 resolver includes its IPv6 interface index in both deduplication and queries.

| Step | Measurement | Interpretation |
| --- | --- | --- |
| `health_loss` | Twelve rounds 700 ms apart. A 60-byte IPv4 echo to the gateway, 77.88.8.8 and 1.1.1.1 per round. | Count replies, true timeouts, unreachable responses and incomplete samples separately. A completely silent peer has no loss estimate. |
| `health_ping` | Per-peer median, maximum and spikes, with a timestamped table of individual round trips. | At least five replies are required for spike detection. A spike is at least 30 ms above that peer's median. Both external medians under 1 ms make the internet interpretation uncertain. |
| `health_dns_series` | Five individual A questions for `example.com.` 1.4 seconds apart to each of up to four distinct configured physical-adapter resolvers. Each uses UDP 53 and a 1.2 s deadline. | Each sample uses one datagram and checks the response ID, question, status and presence of an A answer. Refusal, server error, no address, truncation and timeout are separate. A returned address may be synthetic. This series never selects a replacement DNS server. |
| `health_traffic` | Eight one-second samples of the interface's byte counters and negotiated receive/send rates. Optional ETW samples traffic by program. | Divide counter differences by elapsed time. Discard resets, invalid samples and long gaps. A high rate relative to the link says little about a lower ISP rate limit. |
| `health_events` | The previous 24 hours of eight Windows event sources, up to 64 records per source. | Counts include DNS timeouts, DHCP errors, adapter resets or start failures and disconnects. Mark events within two minutes after waking. Missing or limited sources reduce coverage. |
| `health_path_mtu` | Two IPv4 paths to the same external echo peers, with DF set. Try 576, 1200, 1280, 1360, 1400, 1450 and 1492 bytes below the configured limit, then the limit up to 1500 bytes. | Packet size includes 28 bytes of IPv4 and ICMP headers. The largest reply is a lower bound for each path. Only an explicit too-large response above a confirmed success supports the size finding. |
| `health_families` | Try TCP 443 on paired IPv4 and IPv6 addresses with a three-second timeout per address. | Connect by address with no automatic fallback between families. Skip an unconfigured family. One host cannot establish failure of a protocol across the network. |
| `health_cdn` | Request the first bytes of five fixed public files over HTTPS. Record DNS, TCP, TLS, HTTP and total times, status and result per attempt. | A valid sample confirms the prefix of this file at this time. It cannot verify a whole transfer, client cache or rendering. |

The ICMP probes use [IcmpSendEcho](https://learn.microsoft.com/en-us/windows/win32/api/icmpapi/nf-icmpapi-icmpsendecho), [IPv4 request options](https://learn.microsoft.com/en-us/windows/win32/api/ipexport/ns-ipexport-ip_option_information) and the [reply status and size](https://learn.microsoft.com/en-us/windows/win32/api/ipexport/ns-ipexport-icmp_echo_reply). DF rounds start halfway between ordinary rounds. Requests can overlap up to their 1.5 s deadlines. A Windows timeout before 650 ms is marked `early` and excluded. An overloaded scheduler skips overdue rounds to avoid sending a burst.

## Fixed services and consent

| Service | IPv4 | IPv6 |
| --- | --- | --- |
| [Cloudflare](https://developers.cloudflare.com/1.1.1.1/ip-addresses/) | `1.1.1.1` | `2606:4700:4700::1111` |
| [Google](https://developers.google.com/speed/public-dns/docs/using) | `8.8.8.8` | `2001:4860:4860::8888` |
| [Quad9](https://docs.quad9.net/services/) | `9.9.9.9` | `2620:fe::fe` |

Only a TCP connection is made for each pair. The repeated DNS check uses the PC's configured resolvers. See [settings checks](health.md) for the separate verification of stale hosts entries.

The CDN list is in `internal/inspect/cdn.go`. The Steam cover for app 440 is requested from `shared.fastly.steamstatic.com` and `shared.akamai.steamstatic.com`. A public icon for app 730 comes from `cdn.cloudflare.steamstatic.com`. The reference script is the minified jQuery 3.7.1 file at `cdn.jsdelivr.net` and `cdnjs.cloudflare.com`. The IDs and paths are fixed for every user. No Steam account, library access, installed client, cookies, redirect following or script execution is involved.

Each HTTPS attempt uses a public address returned by the system resolver, verified TLS for the original host, a three-second budget and a range request for bytes 0–511. A valid sample requires HTTP 200 or 206, the expected media type and a matching prefix in the first 32 bytes. Partial content must start at zero. The response reader is capped at 16 KiB including headers. After a network failure the single retry uses a fresh DNS lookup. It prefers a public address in the other IP family and otherwise tries a different address when possible. An HTTP response, including a redirect, denial or rate limit, ends the sample. Unexpected content and non-public answers stay inconclusive. An answer consisting solely of `198.18.0.0/15` addresses is shown as a synthetic address with no direct request. No response body goes in the report.

The adapter measurement uses [Windows interface counters](https://learn.microsoft.com/en-us/windows/win32/api/netioapi/ns-netioapi-mib_if_row2) without elevation and includes the check's own traffic. **Show traffic by app** or `-health -traffic` asks once for the existing ETW helper before sampling. The setup wait is bounded to 25 seconds. The helper has its own 30-second limit. A late helper is stopped. Declining still runs the ordinary measurements. The per-app breakdown excludes WhyNet's PID, omits partial seconds, and groups TCP and UDP by application. It can show the busiest programs at the peak or during a missed reply or spike. Coincidence alone does not establish a cause.

Automatic checks after repairs or undo, checks launched from a site result, and checks prepared from a saved report start with the per-app option off. Event entries contain local timestamps, source categories, event codes and wake proximity. The report excludes event text, device names and network names from this observation. Application names and per-series DNS address labels are local-only even in unmasked exports. The existing settings section has its own privacy controls.

## Findings

`rules/health.yaml` evaluates these observations alongside the settings findings. None of the following rules contributes a fix. The pre-existing cache cleanup, repair plan, undo journal and saved settings comparison stay separate.

| Finding | Condition |
| --- | --- |
| `health_echo_local` | Both external medians are below 1 ms with at least five replies each. |
| `health_loss_pair` | Both peers missed the same round and each also answered. Local-looking series are excluded. |
| `health_loss_single` | A peer answered intermittently over at least five measured samples without a paired miss. If both external medians are below 1 ms, only the gateway contributes to the loss and spike summaries and traffic correlations. |
| `health_ping_varied` | At least one spike in an interpretable series. |
| `health_dns_mixed` | A complete series for one server contains both replies and failed lookups. |
| `health_link_busy` | At least two valid readings reached 80% of the negotiated link rate in either direction. |
| `health_event_history` | Three DNS timeouts, two DHCP errors, two failed Wi-Fi connections or one adapter reset or startup error. |
| `health_packet_size` | A packet was explicitly rejected above the largest confirmed size on that path. |
| `health_ipv4_failed` | All configured IPv4 attempts failed while two or more IPv6 controls connected. |
| `health_ipv6_broken` | The existing settings rule now requires a global IPv6 address, three unsuccessful IPv6 attempts and at least two IPv4 successes. |
| `health_family_partial` | Some, but not all, of the three targets connected on a configured family. |
| `health_cdn_mixed` | At least one confirmed file and a repeated network failure on another file. |
| `health_cdn_failed` | Every fixed sample failed twice at a network stage. |

## Verification

Run `go test ./...` and `node --test frontend/src/*.test.mjs`. On Windows run `go run ./cmd/whynet-cli -health -save` to check all 18 steps without elevation. Open the saved file under **Reports** and compare it with another run. A 2.5.0 report has no rows for the new measurements. Missing values stay blank. Use `-health -json` for the raw steps. Deterministic fixtures cover partial DNS responses, silent routers, skipped families, MTU rejections, declines and late helpers. The elevated capture needs a separate manual run on a consenting host.
