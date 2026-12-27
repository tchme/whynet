# Windows network health (design)

As of 2.6.0 the Windows button runs ten settings checks and [eight network measurements](windows-measurements.md) in parallel. The latter have no associated repair actions. The measurements page documents the current IPv6 and path MTU behaviour, fixed destinations, permissions, time limits and interpretation.

Status: approved 2026-11-17 with the mockup `docs/mockups/health.html` ("макет ок"); the author agreed to the heavy reset as stage 2 and the name "Сеть Windows". Roadmap item 2 in [design.md](design.md). Stage 1 BUILT 2026-11-17 (`internal/health`, `rules/health.yaml`, `app_health.go`, `internal/report/health.go`, `whynet-cli -health`); plan `~/.claude/plans/whynet-health.md`. See "Built: stage 1" at the end for what differs from the design and what was verified.

## Intent

"Something on this PC doesn't work and I don't know what" — the moment the author used to answer by typing `ipconfig /flushdns`, `netsh winsock reset` and the like one after another, blind. The site check looks at one site; this mode looks at Windows itself: the adapter, its address and route, DNS, proxy, hosts, the TCP stack, the clock. One button checks everything, the screen lists what is wrong, and one more button fixes what was found, with the old values saved and one-click undo. Then the person goes back to what failed and tries again.

The author picked approach A on 2026-11-17: the same "one button" feeling as the forum combo, but only fixes for problems the check actually found, everything undoable, and the heavy forum resets kept behind a second step with an honest list of what they would break on this PC.

## Goals

- One check of the PC's network setup, ~15 s, no admin rights.
- A list of findings, each one: what is wrong, how sure we are, what it breaks, what to do.
- "Починить всё найденное" applies the fixes for the findings on screen plus a safe cache cleanup; one UAC prompt at most for the whole batch, through the existing helper.
- Every change saves the old value first; "Вернуть как было" restores the last batch.
- After the fixes the check runs again and shows what changed; buttons lead to the site check and the app check to try the failing thing again.
- The AI report for the PC's network setup, with the same masking as the other reports.
- The console: `whynet-cli -health [-json] [-save]` (read-only).

## Non-goals

- Optimising a healthy PC ("ускоритель интернета"): no tweak is offered without a finding behind it.
- Changing DNS servers to public ones, editing routes, touching VPN adapters.
- Background monitoring or scheduled fixes.
- Fixing the router or the ISP: those get advice only.

## Anti-goals (failure even if it works)

- **Breaking a VPN or a bypass.** VPN adapters (TUN/TAP/WireGuard/sing-tun/OpenVPN DCO, the markers whynet already has) and their routes are never touched; DNS is never switched away from what the router hands out (a fake-ip router like the author's would cut the PC off its VPN).
- **"Fixing" a deliberate setting.** A lowered MTU, a hosts list from a zapret pack, telemetry blocks in hosts, a stopped-but-manual service: shown, never reverted unless the check proves it breaks something.
- **A change without undo,** except caches (nothing to restore) and the heavy reset (stage 2, restores what it can and says what it can't).
- **Running anything the person didn't see first:** the batch is listed before the button is pressed, the UAC prompt names whynet, the result of each step is shown.
- **Saying "fixed" when the re-check still fails.**

## What was measured (2026-11-17, the author's PC: Windows 11 26H2, cable, fake-ip router, all without admin)

- Readable: adapters with link speed (`Get-NetAdapter`: Realtek 2.5GbE at 1 Gbps), error and discard counters (1953 discards of 85 M packets: normal, so discards alone are no finding), `netsh int tcp show global` (autotuning `normal`, RSS on), WinHTTP proxy (direct), service states, the Winsock catalog (Microsoft entries only), Windows' own connectivity verdict per profile (`IPv4Connectivity Internet`, `IPv6Connectivity NoTraffic`), default routes and metrics, DNS servers per adapter, MTU per interface, the hosts file.
- Not readable: adapter power management (`Get-NetAdapterPowerManagement` fails on this NIC); the DNS cache (`ipconfig /displaydns` needs elevation, see appcheck.md).
- **hosts holds 289 active lines**: 200 names pinned to one Cloudflare address (104.25.158.178), 36 to a Telegram address (149.154.167.220), Steam/Akamai pins: a zapret-pack style hosts list. Pins go stale when the service moves, and the site then breaks silently. This is the strongest real-world case found.
- **Ethernet MTU 1400** (default 1500), set by someone on purpose: an example of a deliberate setting to show, not fix.
- `W32Time` is Stopped with start type Manual and `NlaSvc` is Stopped/Manual: normal on Windows 11 (trigger-start), so a stopped service alone is no finding; a wrong clock is.
- IPv6: only ULA (`fd39::/16`) and link-local addresses, no `::/0` route: not broken, just no IPv6.
- OpenVPN TAP and DCO adapters installed, disconnected.

## Approaches

| | Approach | Trade-off |
|---|---|---|
| **A (picked)** | "Doctor": check, list findings, fix only what was found plus a safe cleanup, undo everything; heavy reset behind a second step | The forum combo's convenience without its damage; more work: a fix and an undo per finding |
| B | One "reset everything" button running the forum combo (flushdns, release/renew, winsock reset, int ip reset, reboot) | Familiar and simple, but blind: wipes manual IP/DNS/MTU, can drop VPN clients, no undo; against "never interrupt a VPN" |
| C | Check and advise, no fixes (copyable commands) | Safest, little use to a person who wants "press, fixed" |

## How it works

### 1. Checks

All run in parallel with their own timeouts and panic recovery; ~15 s in total (the error counters are read at the start and the end). Each check records raw facts (`health.*`) and evidence for the report even when nothing is wrong.

| Area | What is read | Finding when | Fix (tier) |
|---|---|---|---|
| Address | each physical adapter that is up: address, gateway, DHCP | 169.254.x.x (no answer from DHCP) or no gateway | new address from the router for that adapter only (admin) |
| Route | default routes, metrics, adapter kinds | the default route goes through a VPN adapter whose program is not running (a leftover after a crash) | advice: start or reconnect the VPN client, or restart the PC; never touched |
| Cable / Wi-Fi | link speed, error counters (start vs end), Wi-Fi signal and band (`internal/live` already reads WLAN) | wired at 100 Mbps or less ("probably the cable or the port"); errors growing during the check; weak Wi-Fi | advice |
| DNS servers | Up to three attempts per configured server and a separate [five-query series](windows-measurements.md) | Compare timeouts with replies for the same address | Offer automatic IPv4 DNS only after every manual address on that adapter fails both checks and a different DHCP resolver answers. Requires confirmation, elevation and a saved undo. |
| DNS service | `Dnscache` state | not running | start it (admin) |
| hosts | active lines: pins (name → real address) and blocks (0.0.0.0/127.0.0.1); pins grouped by address | another site answers at a pinned address and public DNS gives the name another address where the site works (stale pin); a block of Windows' connectivity check names | stale pins: comment them out with a `# whynet <date>-<random>` mark, backup copy first (admin, undo); a pin that fails without that proof: an info line "not sure" and advice, no fix; blocks: advice only |
| Proxy | WinINET (HKCU: on, server, PAC), WinHTTP | all configured endpoints refuse connections on this PC, or the PAC script is missing or its local port refuses connections | turn it off (WinINET: no admin; WinHTTP: admin; undo) |
| TCP stack | `netsh int tcp show global`, the Winsock catalog | autotuning not `normal`, RSS off (game "boosters" do this); non-Microsoft Winsock entries (named by their DLL) | autotuning / RSS back (admin, undo); Winsock: advice, heavy reset in stage 2 |
| IPv6 | configured global address and three TCP 443 comparisons | all IPv6 connections fail while two or more IPv4 controls work | advice only |
| MTU | configured IPv4 MTU and two paths with several don't-fragment packet sizes | a larger packet is explicitly rejected after a smaller success | advice only |
| Clock | skew against the internet (the site check's measure), `W32Time` | skew over 2 min | start time sync and resync now (admin); undo returns the service's previous state |
| Windows' "no internet" | profile connectivity vs whynet's own reachability | Windows says "no internet" while the internet works: some programs (Store, Office, games' launchers) then refuse to go online | advice naming the likely cause found above (hosts block, proxy, DNS) |
| Interfering programs | processes/services from a list in `rules/markers.yaml`: Killer, SmartByte, cFosSpeed, NetLimiter; non-Microsoft adapter bindings; WinDivert (the DPI facts) | a known throttler runs | advice; WinDivert and bindings are info for the report |

### 2. Findings

Facts go through `rules/health.yaml`. Unlike the other modes, **every** matching rule fires: the screen lists all findings, not one verdict. Each rule has an id, its facts, a kind (`problem` — something is broken; `advice` — likely a problem we can't fix from here; `info` — worth knowing, shown folded) and an optional fix id. The texts live in `locales/ru.yaml`. The top line sums up: "Нашёл 2 проблемы и 1 совет" or "С сетью Windows всё в порядке".

### 3. Fixing

- The button says what it will do: "Починить всё найденное (2)"; with no fixable findings it is "Почистить кэш" (the safe cleanup alone), so the person always has their one button.
- **Safe cleanup**, always in the batch: flush the DNS cache (`DnsFlushResolverCache`) and the neighbour (ARP) cache (`FlushIpNetTable2`, admin). No undo: there is nothing to restore; the button's hint says so.
- Fixes run in a fixed order (proxy, hosts, DNS, stack, address, clock: least disruptive first); a failed one doesn't stop the rest; each shows ✓ or ✗ with the error.
- **Admin**: if any fix in the batch needs it, one UAC prompt starts the existing helper with a new job, `whynet.exe -helper <addr> <key> fix 60`. After the key, the window sends the batch as one JSON line; the helper runs only actions from a fixed list with validated parameters (adapter by its LUID and never a VPN adapter; enum values; hosts lines matched by their exact text), never a shell string, reports each result, and exits. UAC declined: the no-admin fixes still run, the rest stay listed with "нужны права администратора".
- **Closing the window during a batch** never interrupts it: whynet waits (up to 5 minutes, the helper's own limit) for the batch to finish, with no window on screen. The journal is written before each action, so what was applied can still be undone.
- **Undo**: before the batch, the old values go to `%LOCALAPPDATA%\whynet\health\<time>.json` (plus the hosts backup next to it). "Вернуть как было" restores the last batch through the same path. It stays offered while that file exists.
- **Re-check**: after the batch the checks run again; the screen shows what went away, what stayed, and buttons "Проверить сайт" and "Проверить программу".

### 4. Stage 2: heavy reset

Behind "Не помогло?" under the findings: `netsh winsock reset` and `netsh int ip reset` (+ IPv6), which need a reboot and wipe manual settings. Before it runs, whynet lists what **this PC** would lose, from a snapshot it takes first: manual IP addresses and DNS servers per adapter, MTU, interface metrics, the TCP globals, non-Microsoft Winsock entries (and which program installed them). The person confirms; whynet runs it through the helper and offers to reboot now or later. On the next start the mode offers "Вернуть ручные настройки" from the snapshot. Windows' "Network reset" (`netcfg -d`) is never offered: it removes VPN adapters.

### 5. Report and window

- AI report: the PC (OS, adapters with kinds, masked as elsewhere), every check with its raw values (ok ones too), the findings, the batch that ran and each result, the re-check, raw JSON. hosts: counts and the stale pins, not the whole file.
- The window: a fourth mode "Сеть Windows" next to "Сайт", "Стабильность" and "Программа"; screens as in `docs/mockups/health.html`: start, checking (the areas tick off live), findings, fixing, result after the re-check, undo.
- Later, not in this design: the site check's verdicts that point at the PC (`proxy_in_way`, `clock_wrong`, `hosts_entry`, `isp_dns_down`) get a "Проверить сеть Windows" button.

## Constraints

- Windows 10 and 11; the check itself without admin; no new dependencies (iphlpapi, dnsapi, registry, `netsh` started without a shell, as the probes already do).
- Every check has its own timeout and panic recovery; one failing check never hides the others.
- Facts in probes, decisions in rules, texts in `locales/ru.yaml`.
- Nothing touches a VPN adapter, a route or the DNS a router hands out.

## Calls made by the designer (the author may change them)

- All matching findings are shown, not the first match (a PC can have three independent problems).
- Stage 1 = checks, the safe cleanup, targeted fixes, undo, the report, the CLI; the heavy reset is stage 2, so stage 1 ships without the riskiest part.
- The CLI only checks; fixing is in the window, where the batch is seen before it runs.
- hosts: only pins proven stale are fixed (see "Built": another site answers there and public DNS knows a working address), by commenting out with a backup; a zapret pack may rewrite hosts on its next update — then the pins come back and the advice says to update the pack's hosts list instead.
- A stopped service is a finding only when its job is visibly broken (a wrong clock, no DNS service), never by itself.
- Thresholds: clock 2 min, wired link 100 Mbps, DNS 3 queries.
- The mode's name "Сеть Windows".

## Left to the builder

Whether `DnsFlushResolverCache` and DHCP renew need admin on Windows 10 / 11 (measure; the tier follows), reading adapter power saving without admin (drop the check if it can't be read), the exact check list order on screen, hosts pin sampling (how many names per pinned address), fact names, finding texts, timeouts, the helper's `fix` job format.

## Built: stage 1 (2026-11-17)

Measured before building (the author's PC, no admin): `DnsFlushResolverCache` works without admin; `FlushIpNetTable2` is refused without it (so the ARP cache is flushed only when the batch already runs elevated: no UAC prompt for it alone); `GetNetworkConnectivityHint` and `WinHttpGetDefaultProxyConfiguration` work without admin. `netsh int tcp show global` prints labels in the Windows language (Russian on the author's PC) but English values in a fixed line order, so it is read by order and value; the Winsock catalog is read from the registry (`Protocol_Catalog9\Catalog_Entries*\PackedCatalogItem`, the provider path first) instead of netsh. The adapter's own MTU (`IP_ADAPTER_ADDRESSES.Mtu`) stays 1500 when a person lowers the IPv4 MTU: the check reads the IPv4 interface's `NlMtu` (`GetIpInterfaceEntry`).

Differences from the design (the builder's calls):

- IPv6 "address but no route": advice only (turning IPv6 off on one adapter has no clean API without PowerShell).
- "Default route through a VPN adapter whose program is not running": not detected (no reliable sign that the VPN program is gone); VPN adapters are listed in the report.
- Stage 1 recorded the configured MTU only. The [2.6.0 path test](windows-measurements.md) adds don't-fragment samples and keeps settings unchanged.
- Starting the DNS Client service has no undo (stopping it again helps nobody); a new DHCP address, time resync and the caches have nothing to undo either.
- Proxy checks used to treat any failed connection as a dead proxy. One DNS or routing failure could offer to disable WinINET, clear the PAC URL and reset WinHTTP together. Each setting now needs its own evidence. A successful connection wins over failures at other addresses. A proxy is dead only if every endpoint explicitly refuses a loopback connection. A missing local script, a refused local PAC port or a direct HTTP 404 or 410 can justify removing a PAC URL. Other failures, including failed redirects, leave the check incomplete and the setting alone. Verified with synthetic connection errors, a loopback HTTP server and both languages of the window model in `TestProxyNeedsLocalRefusal`, `TestPACNeedsConfirmedFailure` and `TestHealthProxyUncertainWhileOffline`.
- hosts pins: one TCP connect per pinned address, then a TLS handshake per name (up to 400 address/name pairs, 16 at a time, 4 s each). A pair fails when the connection is refused, the certificate is for another name (`other_cert`), or both TLS handshakes fail explicitly (`no_tls`). Timeouts, cancellation, unknown results and pairs beyond the cap are unchecked. A failure alone proves nothing (2026-12-16 audit: a game server on a private address looks the same), so a line is **stale** only when every name on it got `other_cert` (another site answers there) **and** public DNS (Cloudflare 1.1.1.1, else Google 8.8.8.8, over HTTPS by IP, ignoring proxies) gives each name an address where HTTPS works with that name's own certificate: one lookup per name, at most 2 addresses tried, 10 s for all of it. Refused ports, ports without TLS, an unknown name, an unreachable DNS, the same address, a failing or loopback / private / overlay public answer and IPv6 pins keep the line: it is counted in `health.hosts_unsure` and shown as the info finding "Не уверен насчёт строк в hosts" (the address, never the names, in the report) with advice to put `#` in front of the line by hand. Unsure lines do not turn the area yellow. Names are sent to public DNS only when another site's certificate was seen at their pinned address; a name without a dot or in a local zone (`.local .lan .home.arpa .internal .corp .home .localhost .test`) is never sent. Pins to overlay networks (100.64.0.0/10: Tailscale, carrier NAT; 25/8 Hamachi; 26/8 Radmin VPN) count as local and are not checked at all. Known limit: a private server that itself answers with another name's certificate, for a name whose real site works, still looks stale (the line can be put back with "Вернуть как было"). The DoH client asks first the server that answered last, so a blocked 1.1.1.1 costs one wait, not one per name.
- Findings show all matching rules (`rules.MatchAll`); a rule has `kind`, `area`, `fix`. A `"!x"` condition passes when the fact is missing, so such rules are guarded by a fact the area always sets (a test caught `health_throttler` firing with no facts; it now uses `health.throttler_found`).
- Incomplete areas are shown during progress and alongside the findings. Each fix batch is verified against its immediately preceding check. A successful operation and a re-check confirming its intended effect are both required to count a repair. An incomplete hosts check can confirm a comment if the exact lines are absent from the active file. The list of active lines stays in memory for this comparison.
- DNS recovery used to count a reply to a random, nonexistent name as proof of working DNS. That probe still checks whether configured servers respond. Before offering DHCP, a different IPv4 resolver must now return a matching A answer for `example.com.` within 1.5 seconds. After a successful switch, the same adapter name and interface index must have no remaining manual server and at least one responsive automatic IPv4 resolver with a positive A answer in its own series. Missing or failed observations leave recovery unconfirmed. The window and Markdown report show the operation separately from each batch's repair count. Verified with synthetic packets and bilingual results in `TestDNSRepairRequiresPositiveOffer`, `TestDNSRepairRequiresPositiveRecheck` and `TestDNSRepairBatchSummary`.
- Fix batch: actions run in a fixed order. WinINET settings and the DNS flush run in the window's process. Administrative steps use one UAC session. The helper checks each command and its target adapter, returns a snapshot, and waits for confirmation that the window wrote the undo entry. It stops receiving operations when the connection breaks.
- The window locks `%LOCALAPPDATA%\whynet\health\undo.json.lock` throughout the batch and updates `undo.json` through a synced temporary file in the same directory. The newest changes are restored first. A pending operation records the writer identity and the expected states. A live writer prevents another undo, and a conflict or unknowable outcome leaves the entry for manual verification. The 0.7.0 journal lists inverse actions alone. A matching restored value or an exact whynet hosts marker can be verified from that history. A finished entry whose setting someone else changed later (a third value) is neither a warning nor an offer: a check keeps it silently and writes nothing, so the undo comes back by itself when whynet's value returns (a VPN client that restores the old proxy on exit). The next undo the person presses names it once ("настройку после этого изменила другая программа или ты сам") and drops it, only when the value was read, differs from both recorded ones and the entry is complete. Pending, conflicting (`Manual`), 0.7.0 and unreadable entries are never dropped and keep warning; an overwritten entry does not hide an older one for the same setting. W32Time after a reboot (another process id) is such a case too.
- Each hosts operation syncs and verifies a copy alongside the active file, marks only the planned lines, and uses `ReplaceFileW` to preserve Windows security information. The report names the backup. Undo takes the entry's own random mark (`# [whynet <date>-<26 letters>] `, checked against that exact shape, since the journal is user-writable and the helper elevated) off the lines that still carry it and leaves every other byte alone, so lines others added or changed since stay, and a half-restored file can be finished. No marked line left but all lines active (put back by hand): nothing to do. Nothing of ours left and the lines gone: the entry is overwritten (see above). Lines someone deleted after the fix are counted (`Outcome.Missing`) and the result says "Строк, которые кто-то удалил… Их не вернул". Only 0.7.0 entries (a date-only mark, no marker in the journal) still need the whole file to match its recorded hash. The undo's own entry records the hash of its result, so a lost reply is recognised on the next run. Known limit: a restored line stands where it was; a bypass pack that appended a newer line for the same name below leaves the old one first, and Windows takes the first (`shortcut:` in `hostsUndoMarked`). Backup, acknowledgement, the "hosts changed before replacement" check and `ReplaceFileW` are unchanged.
- DHCP renewal, cache flushing, starting the DNS Client service and adjusting the clock do not have automatic inverses. W32Time can be stopped by undo after a confirmed start by whynet, including when the subsequent time resync fails. The checked service host process identity must match.

Verified on the author's PC (2026-11-17): `whynet-cli -health` and the built window (UI Automation + PrintWindow): areas tick off live, the findings screen as in the mockup. Found live: 31 stale hosts lines of 289 (17 addresses): checked by hand with curl/schannel — `kws1.web.telegram.org` at 149.154.167.220 gets `SEC_E_WRONG_PRINCIPAL` (DNS now gives 149.154.174.100) while `web.telegram.org` there works and is kept; Akamai/anticheatexpert addresses time out, 47.246.2.226 refuses, gryphline answers no TLS. MTU 1400 found after switching to `NlMtu`. Fix and undo in the window, the same day with the author's go (they clicked "Да" in UAC twice): "Починить всё найденное (1)" commented exactly the 31 lines (314 lines before and after), `hosts.whynet-2026-11-17` byte-identical to the original, DNS and ARP caches flushed, the re-check said "Починил 1 из 1" (pins 289 -> 258); "Вернуть как было" gave hosts back byte for byte (same SHA-256) and removed undo.json. Also live the same day: a real leftover proxy (`http://127.0.0.1:12334` with nothing listening, switched on for the test) found as `health_proxy_dead`, fixed without a UAC prompt ("Починил 1 из 1", ProxyEnable back to 0); then "Вернуть как было" with the author clicking "Нет" in UAC: the proxy part went through, the hosts part came back failed with "Права администратора не дали…", hosts stayed as the author had left it and undo.json kept only the hosts entry (the proxy was then switched back off by hand). Fixed after that: done lines in the past tense and with the values of the check the batch was planned on, the raw "declined" error hidden, "Вернул N из M" for a half-done undo (`TestHealthViewAfterBatches`). Not seen live yet: APIPA, a dead manual DNS, autotuning off, a throttler, Wi-Fi, Windows 10.

Changed by the audit of 2026-12-16 (`claude/audit-fixes`; tests with local TLS servers and temporary files, nothing real touched): the 31 stale lines above were found by the first rule (a refusal or another certificate counted as stale). Now only a line whose address answers with another site's certificate and whose names have a working public address is offered; with the live network, `149.154.167.220 kws1.web.telegram.org` is still stale (public address 149.154.174.100) and `web.telegram.org` at the same address still works and stays; `box.corp` and a name without a dot are "not sure" and never sent; 26.1.2.3 and 100.100.1.1 are local. Not tried: the window, the elevated helper, a real fix or undo with the new hosts rule, a blocked 1.1.1.1, Windows 10.

## Working settings reference (2.5.0)

After a check, **Save working settings** explicitly records the current result. The next check compares the new measurements with this reference. Replacing and deleting the reference require confirmation. Neither operation changes Windows settings, the history store or the repair journal. After a repair, the latest recheck is the source of a new reference.

The comparison covers the physical adapter, link rate, ordered DNS by adapter, system proxy, PAC, WinHTTP proxy, active VPN adapters, gateways, IPv4/IPv6 routes, MTU, RSS, TCP auto-tuning and active hosts lines. Route snapshots use [GetIpForwardTable2](https://learn.microsoft.com/en-us/windows/win32/api/netioapi/nf-netioapi-getipforwardtable2) and ignore age and lease countdowns. A missing measurement is shown separately. A difference alone is never a diagnosis.

`%LOCALAPPDATA%\whynet\network-baseline.dat` holds one versioned record protected by [Windows DPAPI](https://learn.microsoft.com/en-us/windows/win32/api/dpapi/nf-dpapi-cryptprotectdata) for this user. Addresses for the local DNS comparison stay out of the comparison exported to reports. Routes, gateway entries, adapter IDs, proxy targets and normalized active hosts lines are represented by fingerprints. Changes are serialized with a file lock and stale versions cannot overwrite a newer record. A damaged reference is left in place until the user chooses to delete it.
