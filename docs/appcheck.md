# App check (design)

For the current desktop delay measurements and their limits, see [Stage 3](#stage-3-app-delays-220).

Status: approved 2026-11-16; stage 1 built the same day (`internal/probe/app*.go`, `app_program.go`, the window's "Программа" mode as in `docs/mockups/app.html`, `whynet-cli -app`). Verified live on the author's PC: the picker, names from certificates through the fake-ip router (Discord `discord.gg`, `discord.media`; Spotify), Telegram named by its network only, `app_ok` for four working programs, `app_unreachable` for a test program dialling a silent address. Not seen live yet: a real blocked program (the author's network routes the blocked ones through the router VPN), the DNS cache as a name source (refused without admin on the author's Windows 11 26H2). Seen live (the running exe's window was then driven on the author's PC through UI Automation, 2026-11-16: picker, recording, check, verdict, Details, the report preview; it showed whynet itself in the list and "в списках" for a zapret that was installed but stopped, both fixed). Stage 1 (TCP, no admin rights) is designed here; stage 2 (UDP, admin rights) shares the program picker with the stability check's stage 2 ([stability.md](stability.md)) and is not designed here.

## Intent

"Discord (a game, a launcher) doesn't connect, or works only partly." A site check can't answer this: the program talks to its own servers, on its own ports, by names the person never sees. The app check lets the person pick the running program, records where it connects while they repeat what fails, then checks each of those servers the way whynet checks a site's content servers and says which ones are blocked or unreachable, why, and what to do. Everything goes into the AI report.

The author picked this as the next stage (2026-11-16): games and their stability matter to them, and in Russia the programs that break are mostly blocked services (Discord, launchers, game stores). Stage 1 answers "it doesn't connect"; "it lags in the game" needs UDP and is stage 2.

## Goals

- Pick a running program from a list; record its TCP connections for as long as the person needs (until "Готово", 2 min at most); no admin rights.
- Name each server it talked to when possible, and say who owns the network (AS).
- Check each server ourselves: does it answer on that port, does it lose packets, is it cut by name, does zapret cover it.
- Use what the program itself went through as evidence: connections stuck waiting for an answer, connections cut right after they opened.
- One verdict with advice, a servers table in Details, everything in the AI report, the same privacy masking as the site check.
- The console: `whynet-cli -app <program> [-for 30s]`.

## Non-goals

- UDP (game traffic itself, Discord voice): stage 2, admin rights.
- Fixing anything: no changes to zapret lists, the router or Windows; advice only.
- Browsers: picking one says "для браузера — проверка сайта" and offers the site mode.
- Background monitoring: it records only while its screen says so.
- Packet capture or payloads.

## Anti-goals (failure even if it works)

- Blaming a server the program only touched in passing (an ad or analytics server, a CDN probe) for the program not working.
- A confident verdict on a server whose name is unknown: without a name, "cut by name" can't be told apart, so it says "probably" or only "doesn't answer".
- Needing admin rights for the core answer.
- Touching a VPN, a route or any setting; traffic beyond the program's own servers and the lookups whynet already does.

## What was measured (2026-11-16, the author's PC: Windows 11 26H2, fake-ip router)

- The TCP table with owning processes (`Get-NetTCPConnection`, i.e. `GetExtendedTcpTable`) is readable without admin. Opera, Discord, Telegram, Spotify, Yandex Messenger and others showed 3-24 connections each; behind the router most remote addresses are fake-ip (198.18.x.x).
- The Windows DNS cache is **not** readable without admin on this PC (`Get-DnsClientCache` empty, `ipconfig /displaydns`: "requires elevation"). It probably is on Windows 10 (not checked).
- The router gives no PTR for fake-ip addresses; real addresses have PTR rarely and with internal names (`xiva-daria.stable.qloud-b.yandex.net` for Yandex Messenger).
- A TLS handshake **without SNI** returns a certificate that names the service for many servers, through the fake-ip router too: Discord `discord.gg` (443) and `discord.media` (2053, 2096), Spotify `*.spotify.com`, Razer `*.razer.com`. It fails for Cloudflare-fronted services (ChatGPT, Claude: handshake failure) and for non-TLS protocols (Telegram's MTProto on 443, Spotify on 4070).
- Ports are not only 443: Discord 2053/2096, Spotify 4070, Google 5228.

## Approaches

| | Approach | Trade-off |
|---|---|---|
| **A (picked)** | Record the program's connections, then check every server ourselves; the program's own experience (stuck, cut) is evidence too | The same logic as the site check: the program shows what got stuck, our checks say why. More work than B or C. |
| B | Observe only: judge from the TCP table | Fast, but can't tell a cut by name from any other drop and knows no names: weak verdicts |
| C | List the servers with names and owners for the AI, no verdict | A quick draft; breaks "rules decide" |

The author picked A (2026-11-16).

## How it works

### 1. Pick a program

A list of running programs: those with a visible window and those with TCP connections right now, windowed ones first; one row per program (exe name, window title), not per process. All processes of that exe and their child processes count as the program (Discord, launchers and Electron apps run several). System processes (`svchost` and the like) are not listed. A browser in the list leads to the site check instead.

### 2. Record

While recording, the screen shows the servers as they appear. Every 250 ms whynet reads the TCP table (`GetExtendedTcpTable`, `TCP_TABLE_OWNER_PID_ALL`, IPv4 and IPv6) and keeps, per remote address and port: when first and last seen, how many separate connections, the states seen, whether a connection stayed in `SYN_SENT` (sent, no answer) for more than 3 s, how many connections were cut within 2 s of being established, the longest one. Loopback and LAN addresses are dropped; fake-ip addresses are marked. Recording ends with "Готово" (5 s at least) or after 2 min.

An established socket in the first usable TCP table has an unknown start time. Both foreground and background recordings exclude it from the two-second cutoff. Connections that appear later, including a handshake seen in progress in the first table, remain eligible.

Short connections can fall between two reads; that is fine: whynet checks every server it saw at least once itself, and blocked connects wait long in `SYN_SENT`.

### 3. Name and owner

For each server, the first source that gives a name: the DNS cache (`DnsGetCacheDataTable`, then a cache-only query per name; skipped when Windows refuses), the certificate from a handshake without SNI (the first name; a wildcard `*.discord.gg` gives `discord.gg`), the PTR record. Otherwise "name unknown". The owner network (AS and its name) through the lookup whynet already has (`probe.ASN`); for a fake-ip address, through the real address of its name when the name is known (DoH).

### 4. Check each server

Up to 20 servers, troubled ones first (stuck or cut by the program), then by traffic; ads and counters (the ad list) are checked last and never blamed.

- Connect on the server's own port, 5 tries: answer time and lost tries (the content check's `ping`).
- With a name and a TLS answer: a handshake with the name and one with the neutral name, as the site check does (`sni` / `ip` / `closed` / ok).
- zapret: the name against its lists, the address against its ipset (and its IPSet Filter mode), the port against Game Filter ports.
- Behind a fake-ip router: the router answers the connect itself, so the answer time is a handshake (as the content check does).

### 5. Verdict

Facts `app.*` from the steps above go through a separate rules file (`rules/app.yaml`, like `live.yaml`), first match wins. A first set, to settle against real runs:

| id | When | Says |
|---|---|---|
| `app_no_traffic` | no TCP connections during the recording | the program made no TCP connections: it may be offline, waiting, or using UDP only (stage 2); repeat the action while recording |
| `app_dpi_conflict`, `app_dpi_not_listed`, `app_dpi_fails` | a bypass runs and a server is cut | as the site verdicts, per server |
| `app_game_filter_none` | Game Filter on, IPSet Filter `none`, the program's ports in the Game Filter range | Flowseal's game sections reach no address in this mode |
| `app_blocked_name` | a non-ad server cut by name | names the server(s); VPN or bypass |
| `app_blocked_maybe` | a server stuck or cut, name unknown, the path to the address open | probably blocked; VPN or bypass |
| `app_unreachable` | a server doesn't answer on its port at all | blocked by address or down |
| `app_router_path` | everything goes through the fake-ip router and breaks there | the router's VPN path; add the names to its list |
| `app_lossy` | servers answer but lose packets | unstable path; the stability check |
| `app_ok` | no clear failure on checked TCP paths | delivery and rendering time remain unknown |
| `unknown` | none of the above | save the AI report |

### 6. Report and window

- AI report: the program (exe name; its path masked like other personal paths), the recording's length, a servers table (name and how it was found, address, port, owner, what the program saw, what whynet's check found, zapret coverage), the verdict, raw JSON.
- The window: a third mode "Программа" next to "Сайт" and "Стабильность": the picker, the recording screen with the servers appearing live, the result (verdict card, servers table in Details, the AI report buttons). An HTML mockup comes before any UI code, as for the other two modes.

## Stage 2: UDP (built 2026-11-17)

The author's calls: admin rights through an on-demand helper, UDP inside the "Программа" mode, ETW read with own syscalls (no new dependency). Mockup: `docs/mockups/app-udp.html` (approved). Plan: `~/.claude/plans/whynet-app-check-udp.md`.

- **Source.** Windows keeps no remote address for UDP sockets, so the program's datagrams come from the kernel's network events: a real-time ETW session on Microsoft-Windows-Kernel-Network (events 42/43 IPv4 send/receive, 58/59 IPv6), package `internal/etw`. Payload: PID, size, daddr, saddr, dport, sport (ports big-endian). The addresses are the packet's own destination and source, so the remote end is saddr on a receive (checked live: DNS answers from 77.88.8.8:53).
- **Admin rights.** The checkbox "И UDP" (remembered in the window) makes `RecordApp` call `probe.StartUDP`: the recording always goes through the helper, even when whynet already runs elevated (no prompt then; the helper ends its session when the connection breaks, however whynet died); `ShellExecute("runas")` starts `whynet.exe -helper 127.0.0.1:<port> <key> udp 180` (UAC prompt; the same helper records frames for the stability check). The helper connects back, sends the one-time key first (anything else is dropped), then every datagram as a JSON line, flushed every 200 ms; it stops when the window closes the connection or dies, or after the time it was given (3 minutes here). Declined UAC: the recording goes on with TCP only, `app.udp = declined`, and a line under the verdict says so. `whynet-cli -app -udp` uses the same path.
- **Recording.** Datagrams of the program's processes (re-read every 2 s) to internet addresses, DNS (port 53) excluded, grouped by remote address and port. Per server: packets and bytes each way, first/last second, the average incoming interval (not the median: a call mixes speakers into bursts, the median was 0.1 ms on Discord), the share of seconds with an incoming packet (steady: 90 %+ over 5 s+).
- **Freezes.** A pause in the incoming stream over max(250 ms, 5 × the average interval) while the program sent 3+ packets in it. Both sides quiet (nobody speaks in a call) is no freeze. A server that answered and then stayed quiet 2 s+ to the end while the program kept sending is "stopped". No reply: 5+ sent, nothing back.
- **Check.** Names from the DNS cache or PTR (certificates need TCP), owners by AS, 5 ICMP pings each (`live.Ping` through `Env.Echo`); many game and voice servers ignore ICMP (Discord's Cloudflare voice address does): shown as "не отвечает на пинг", never blamed.
- **Verdicts** (after the TCP ones, `rules/app.yaml`): `app_udp_no_reply` (the busiest UDP server never answered), `app_udp_freezes` (a steady stream froze 2+ times), `app_udp_stopped`, `app_udp_ok`, and `app_no_traffic_any` when neither TCP nor UDP went out.
- **Live (2026-11-17, the author's PC):** Discord in a voice channel: 104.29.136.195:19300 (Cloudflare), ~300 packets/s in, steady, no freezes, `app_udp_ok`; the helper path (UAC, 127.0.0.1, exit on close) and the window verified. **Simulated blocks (same day):** a Windows Firewall outbound block on Discord.exe changed nothing: firewall rules are checked when a flow starts, and rejoining the channel reused the voice socket. A /32 route of the voice server to a dead LAN gateway loses only our packets; the server kept sending, so whynet saw both ways until the person rejoined the channel, then the server fell back to about a packet a second: `app_udp_freezes` (5 freezes up to 1 s). A block that drops the server's packets too (a real DPI) should give `app_udp_no_reply`/`app_udp_stopped`; that needs a router-side or packet-level block to reproduce. **Not seen live:** a server that never answers, the declined path in the window (the CLI path printed nothing to test), a game with an anti-cheat.

## Stage 3: App delays (2.2.0)

Select the running app and start recording. Reproduce the delay and use **Ctrl+Alt+L** or the **Сейчас тормозит** button. Leave a second for a following sample, finish and open Details. The console accepts the same shortcut during `whynet-cli -app -for 30s steam`. A storefront page check observes a separate browser session and cannot measure the desktop library.

### What the recorder sees

- **Ownership.** The Steam, Epic Games, Battle.net, EA and Ubisoft launchers may give a known helper the visible window. Follow the helper chain to the matching parent. Preserve the title for the picker only. A windowed game stays separate. Discord editions group by executable. A separately named executable or helper PID remains selectable in the console.
- **Marks.** Use a recording-relative clock after any UDP prompt. Register the app shortcut until recording ends and retain polling for games that suppress registered hotkeys. Coalesce taps less than half a second apart. Match up to 120 marks to the previous 10 seconds and the next second within the recording. Keep connection waits past 3 seconds, early TCP drops, steady UDP gaps and newly observed WebHelper errors separate. Exclude known ads and the later active checks. A wait that ended successfully remains visible near a mark without counting as a failed connection.
- **Local measurements.** A separate worker samples about once per second. It compares process and thread CPU times using ID and creation time, with 100% representing one logical processor. A process and the busiest thread in a sample receive separate recording-local numbers. [Process I/O](https://learn.microsoft.com/en-us/windows/win32/api/winbase/nf-winbase-getprocessiocounters) includes pipes and network traffic. Physical disk rates from Windows performance counters cover the whole PC. Unknown fields use a dash in the window. Limit sampling to 32 simultaneous processes, 1,024 threads and 128 process lifetimes. If the worker misses its 750 ms finish budget, keep the last completed snapshot and mark it partial.
- **Response.** One visible, non-minimized window receives `WM_NULL` with a 350 ms limit. Only consecutive missed replies on the same window count as a repeated timeout. Permission failures and missing windows are unknown. Chromium can acknowledge a message while its renderer is waiting. The measurement cannot determine when pixels appeared.
- **Add-ons.** Match a short list of loaded module names, including RTSS, Discord, Steam and NVIDIA overlays and ReShade. A local `version.dll` needs matching Millennium product metadata. Discard paths and unrecognized names. A loaded module alone gives no verdict. There is no removal or injection.
- **Content.** Tag known content domains on observed connections for the supported profiles. Check troubled servers before content servers, respect the 20-server budget and put ads last. No extra hosts are contacted. A server name can be inferred from a certificate and does not identify a particular file.

### Steam evidence and privacy

Open the selected local Steam installation as an `os.Root`. Record starting offsets for `logs/webhelper_js.txt` and `logs/cef_log.txt`. Inspect only appended lines during recording. Count JS network and details-cache errors separately from CEF handshake errors. Limit each read to 64 KiB, discard uncertain ranges after rotation or truncation and flag missing coverage. The clock describes observation of new lines. A log flush can lag the event.

At the end, sample JPEG signatures for icons and library backgrounds in up to eight numeric folders under `appcache/librarycache`. Support flat and hash-directory layouts. Count how many modification times predate the recording. Never follow a path supplied by a log entry. The sample may represent other games and cannot confirm the selected image or decoding time. No game IDs, image bytes, window titles, module paths or raw log lines enter the activity result, including CLI JSON.

Network findings and interrupted TCP checks take priority over a slow window or a nearby Steam error. Marks alone keep the cause unresolved. See [the rule order](diagnoses.md#app-check-verdicts) and [the Steam picker regression](bugs-diagnostics.md#steam-and-its-library-window-appeared-as-separate-programs).

## Stage 4. Intermittent delays (2.3.0)

### Two recordings

The user explicitly chooses an ordinary recording as the reference and repeats an action in the same executable. A different game can be selected in Steam. Cancellation keeps the first run available. After a successful repeat, only a bounded summary of the reference survives alongside the current run. It excludes the first run's server list, paths, game identity and earlier comparisons. Changing language rebuilds the table from those values. No app history is written.

The window and Markdown use the same table. Compare duration, TCP connections, largest observed wait, stalled attempts and cuts, WebHelper network errors, peak CPU and busiest thread, window responses and timeouts, steady UDP gaps when available and selected artwork when both runs include it. Percentages use one logical processor as 100%. A TCP wait starts with an observed connection attempt and ends on establishment, disappearance or recording end. A 250 ms poll often misses a fast handshake. A dash preserves missing data. Compare similar durations because counts and peaks depend on coverage.

### Selected Steam artwork

The local picker reads bounded binary KeyValues from v42 `appcache/appinfo/appinfo_XX.vdf` shards or v41 `appcache/appinfo.vdf`. The two-digit suffix is hexadecimal. Unknown formats fall back to numeric cache directories or manual AppID entry. See the [appinfo format reference](https://github.com/Matoking/protontricks/blob/master/src/protontricks/steam.py). Only the picker receives game titles and AppIDs.

The probe checks the expected icon and library hero under the selected numeric directory. It takes metadata at start and reads files after recording, so a preflight decode cannot warm the cache. Ambiguous or truncated listings cannot establish a unique fallback file. JPEG and PNG decoding is limited to 8 MiB and 8.5 million pixels per file. A changing file, unsupported format, unreadable file and failed decode are distinct observations. Local decoding time cannot measure when Steam displayed an image.

The separate online option permits up to two anonymous HTTPS GETs to `cdn.cloudflare.steamstatic.com` and `shared.fastly.steamstatic.com`. The request paths contain the selected AppID and validated asset names. No cookies, user URLs or redirects are used. Timeout is 5 seconds per file. The result contains status, elapsed time and the decode outcome. A separate server request may use a different CDN route from the client. No title, AppID, path, filename, image bytes or URL from this check enters the report or CLI JSON.

### Background capture

The window hides only after [Shell_NotifyIconW](https://learn.microsoft.com/en-us/windows/win32/api/shellapi/nf-shellapi-shell_notifyiconw) accepts the tray icon. Clicking the icon or losing it restores the window without ending the recording. The console stays visible. Neither mode takes screenshots. Regular recordings retain the two-minute limit and optional elevated UDP helper. Background mode uses unprivileged TCP and app measurements only.

Keep the last 60 seconds of app-owned TCP frames (at most 512 rows per poll), local counter snapshots and Steam events. The first Ctrl+Alt+L or button mark pins the left edge and sets the end 10 seconds later. Manual stop keeps the available interval. Cancel discards it. Rebuild peaks, deltas and relative timestamps inside the retained interval. Ignore missing TCP frames when determining whether a socket disappeared. Treat sockets established at the left edge as having unknown age. If selected, the artwork metadata baseline refers to the start of monitoring.

Tests include `TestWatchWindow`, `TestWatchTCP`, `TestWatchRebaseCounters`, `TestTrayNotification`, `TestAppComparison`, `TestSteamCatalog`, `TestSteamSelectedArtwork` and `TestSteamCDN`.

## Stage 5. Steam timeline and download rates (2.4.0)

**Steam timeline.** Select a game and enable the timeline, or run `whynet-cli -app -timeline -steam-game 730 -for 30s steam`. Replace 730 with the chosen AppID. Press Ctrl+Alt+L once on opening the game page and once when its image appears. The button uses the same clock. Repeat pairs as needed. An unmatched mark is kept without inferring a duration. Background capture uses a different single-mark stop rule and cannot be combined with this option.

The timeline samples only the selected files' metadata approximately every 250 ms. It reports initial presence, appearance, changes, removal and at least 500 ms of stable size and modification time following a change. A gap over 750 ms breaks continuity. A lead time is shown only when the observed change and subsequent stable state fall inside the same pair with no later mutation or interrupted observation. An older copy already on disk cannot provide a new write time. Local read and decode run after recording. No screenshot, AppID, hash or path appears in the timeline.

TCP connection observations exclude established sockets from the initial table. The timeline includes transitions in window responsiveness and new WebHelper errors. These events characterize the program as a whole. They cannot identify the particular image request. The second mark describes the user's observation.

**Slow download.** Start a real transfer in the launcher, select the download option and record for 30–60 seconds. The console equivalent is `whynet-cli -app -download -for 60s steam`. This option is separate from UDP, the Steam artwork check and background recording. It does not generate a test download.

The existing UAC helper can subscribe to Microsoft-Windows-Kernel-Network receive events for TCP (11, 27) and UDP (43, 59). It aggregates 100 ms totals by process before forwarding counts. The window matches event time to the selected process group, excludes the first second and final two seconds for buffering and keeps complete one-second rates. The report contains neither traffic payloads nor process IDs. Refusal or interruption leaves ordinary app measurements available. Missing ownership, overflow and absent counters limit interpretation.

One CPU core counts as 100%. PDH counters cover all physical disks across the PC and include busy time when available. Two seconds of at least 256 KiB/s establish a baseline using the lower rate. A pause requires two or more seconds at or below 10% of baseline followed by a rebound to at least 50%. The end of a download does not count. Two coincident samples with disk activity at least 85% or app CPU at least 80% provide context. These observations cannot establish which process used the disk or prove unpacking. The interactive chart aligns all three tracks with the same second in the table.

See `TestTimelineChangeDetection`, `TestTimelineEvidence`, `TestDownloadIntervalsAndCounters`, `TestReceiveOnlyNetworkEvents` and `TestTimelineAndDownloadReport`. Other follow-up checks live in [Tools](tools.md).

## Steam library scrolling (2.5.0)

Select Steam in the window, enable **Steam library scrolling**, record for up to two minutes and scroll normally. Mark a visible delay with Ctrl+Alt+L. After recording, choose any game that changed, search the local catalog or type an AppID. Repeat the selection without recording again. No Steam restart, screen capture, network artwork request, cache write or elevated access is required for the library watcher.

- `steam_library_windows.go` opens the local `appcache/librarycache` subtree and listens with [ReadDirectoryChangesW](https://learn.microsoft.com/en-us/windows/win32/api/winbase/nf-winbase-readdirectorychangesw). The overlapped handle must match the directory opened under the confined Steam root. Filtering retains only supported icon and background filenames under a numeric AppID.
- At most 8,192 notifications and 1,500 game groups can enter the index. Adjacent duplicate events within 100 ms are folded. Queue overflow, partial reads and unavailable directories remain explicit. [CancelIoEx](https://learn.microsoft.com/en-us/windows/win32/api/ioapiset/nf-ioapiset-cancelioex) is followed by completion before the pinned buffers are released.
- The index exists only with the most recent app recording. Apply catalog filename checks where metadata is available. The finished report contains counts and the selected game's relative asset changes, marks and Steam activity. It omits AppIDs, game titles, paths and hashes. The local artwork check runs at selection time. File notifications cannot establish when pixels appeared.
- Library scrolling is separate from selecting a game in advance, background mode and download measurement. The optional [shared timeline](tools.md#optional-observations-250) measures the network alongside the app, stops the controls before server rechecks and adds matching Windows events. Changing the selected game replaces only its image rows.


## Constraints

- Windows 10 and 11, no admin rights for TCP (UDP asks for them), no new dependencies: `GetExtendedTcpTable` (`iphlpapi`), `DnsGetCacheDataTable` (`dnsapi`), process names through the snapshot `dpi_windows.go` already uses.
- Every step has its own timeout and panic recovery; a refused DNS cache or a failed name lookup never stops the check.
- Never interrupts a VPN, never changes a setting.
- Facts in probes, decisions in rules, texts in `locales/ru.yaml`.

## Calls made by the designer (the author may change them)

- Recording until "Готово", 2 min at most, 5 s at least.
- Up to 20 servers checked, troubled ones first.
- A separate rules file `rules/app.yaml` instead of more rows in `diagnoses.yaml`: the facts are per program, not per site.
- Browsers are pointed to the site check rather than checked as programs.
- The window title is shown only in the picker and never goes into the report (a Discord channel or a document name can be personal); the report names the exe.

## Left to the builder

Exact thresholds (stuck after 3 s, cut within 2 s) after real runs, the poll interval if 250 ms costs too much CPU, fact names, verdict texts, the window layout after the mockup, how child processes are found.
