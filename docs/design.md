# whynet design

Status: approved 2026-11-15 for v1 (release v0.1.0). Later stages are a direction, not a commitment.

## Intent

A site doesn't open, and the person has no idea why. whynet answers that question. You type an address, it walks the path from your computer to the site, finds the step where the path breaks, and says in plain words what happened and what to do. The technical facts stay behind a "Details" (Подробнее) button for people who want them.

It must run on the person's own machine: blocking and breakage live in their network (their ISP, their router, their PC), so a website or a server-side bot would test from the wrong place.

The author wants a long-lived open-source project that many people use, built in their own area of interest (networking, VPN, server hardening).

## Goals (v1)

- Check one site and give one verdict: what broke, how sure we are, what to do.
- Cover the ~12 causes behind most real cases (see [diagnoses.md](diagnoses.md)).
- Plain Russian by default, full technical facts on demand.
- **The AI report is the core feature** (the author's top priority, 2026-11-15): one button saves everything whynet learned into one file that a person drops into ChatGPT/Claude and gets an analysis. Even if whynet never grows big, it must be a stable app that does this well. See "AI report" below.
- **Stability:** no check may crash the app or hang it. Every step has its own timeout and panic recovery; one failed step never stops the others; a report is always saved, partial if need be, with what could not be checked.
- One portable `.exe`, no install, no admin rights.

## AI report

The built-in rules cover common cases; the report covers the rest, so probes record **raw evidence** even when no rule needs it: exact error texts, DNS answers, certificate chain, redirect chain, response headers, every step's timing.

- **Format:** one Markdown file (`whynet-<site>-<date>.md`), the format language models read best. Top: an instruction to the AI, so the file can be dropped into a chat with no prompt. Then a summary with whynet's own verdict, the computer and network (OS, adapters, VPN found or not, proxy, DNS servers, ISP and country, clock), each step in plain words (what was checked, what came back), and last the raw data as JSON.
- **Language:** the UI language (Russian in v1).
- **Privacy:** by default the report hides the public IP (only ISP, AS number and country stay), computer name, Windows user name and MAC addresses. Before saving, the app shows what goes into the file; a "don't hide" checkbox keeps everything for advanced users. Masking runs over the whole finished text, so it also catches these values inside raw evidence.
- The CLI saves the same file (`--save`), so the report can be built and tested before the UI exists.

## Non-goals (v1)

- A helper server, slow-load analysis, live monitoring, per-app traffic (later stages below).
- Remote rule updates, auto-update, English UI, macOS/Linux builds, a code-signed exe.

## Anti-goals

These would make whynet a failure even if it worked:

- **Confident wrong answers.** When the evidence is ambiguous, the verdict says "probably" and why. A timeout looks the same whether the server is down or the address is blocked; v1 says so instead of guessing.
- **Jargon in the main verdict.** "DNS", "TLS", "SNI" belong under Details.
- **Sending the user's data anywhere** beyond what a check needs (DoH lookups of the checked domain, and in the Windows check of hosts names whose pinned address shows another site's certificate; local names are never sent). No telemetry. *(Author-of-the-design call.)*
- **Becoming a bypass tool.** whynet diagnoses and advises; it does not tunnel traffic. *(Author-of-the-design call; keeps the project simple and its GitHub repo low-risk.)*

## Approaches considered

| Approach | Verdict |
|---|---|
| Batch file (`nslookup` + `curl`) | Fine for a one-evening spike; Windows-only text console, hacky checks (no control SNI), not something to be proud of. |
| Website on a VPS | Rejected: checks would run from the VPS, which isn't blocked. Browser JS can't do raw DNS or TLS checks. |
| **Go + Wails desktop app** | **Chosen.** Go's net/tls stack allows exact checks (custom SNI, per-IP dials, error classes); Wails gives an HTML/CSS UI in a single small exe; the same core also builds a CLI and, later, other OSes. |
| Desktop app + VPS helper | Chosen as stage 2 on top of the above. |

## Decided

- Go + Wails v2, Windows first. Russian is the default. The window and reports use the same dictionaries in `locales/ru.yaml` and `locales/en.yaml`.
- **Facts vs rules.** Probes produce a flat map of facts (`tls.status=reset`, `dns.match=differ`, …). A rules file (`rules/diagnoses.yaml`, embedded with `go:embed`) maps facts to a diagnosis: ordered rules, a list of conditions each, first match wins. No expression language.
- A CLI (`whynet-cli`) shares the core; it is the main tool for development and testing.
- Tests include a "lab": a fake network for timeouts, DNS spoofing and NXDOMAIN, plus real local servers that reset TCP, cut TLS after ClientHello, or serve an ISP-style stub page.
- **Window size (2026-11-16, the author's request):** it opens as just the address bar and one line of help, then grows to fit each result and "Details" (up to 90% of the screen, moving up when needed). "Details" starts with a table of the servers the page loads from: what each serves, ping (TCP connect time: ICMP is often filtered and the TCP delay is what a browser feels), speed, the browser's requests and failures, the result. A server without its own check says why (2026-11-16, the author's request): the site itself (its ping from the TCP step; steps 2-5 check it), or over the limit of 20 servers checked per page (failed and late ones first, ads last); what it serves comes from the browser's request types. Steps 6 and 7 are named for what they mean to a person: "Загрузка картинок, видео и скриптов", "Проверка серверов содержимого".
- **Window:** variant A of three mockups (chosen by the author 2026-11-15): input bar on top, steps on the left with a one-line note under a failed step, verdict card on the right (tone icon, confidence, title, explanation, "what to do"), then "Save AI report" (preview with a "don't hide" checkbox, native Save dialog), "Copy", "Details" (facts per step). Always dark, whatever the Windows theme (the author's choice, 2026-11-16: one look, no variants). The other variants were a path diagram (B) and a big-answer friendly screen (C).
- License MIT. Repository `whynet` on the author's GitHub; publishing only when the author says so.

## Content checks (decided 2026-11-15)

A site can open while its images, video or scripts don't. Two steps cover this, on Windows 10 and 11 alike:

- **Browser:** a hidden Edge (Chrome if Edge is missing; skipped with a note if neither) with a fresh throwaway profile loads the page over the DevTools protocol and records every request: errors per server, requests that never got an answer, speed of big files. It sees what scripts load (video servers), which HTML parsing can't. It uses the system proxy, like the person's browser.
- **Content servers:** servers named in the HTML, known servers of popular sites (`related` in markers.yaml, for content loaded by scripts) and the servers the browser failed on, each checked like the site itself plus one real file, watching for the "freezes after ~16 KB" pattern and for throttling.
- Ads and counters are reported but never make a site "broken": a built-in list of 76k ad and tracker domains from StevenBlack/hosts (MIT, `rules/ads.txt.gz`, rebuilt with `tools/adlist`), plus a short hand list in markers.yaml.
- **Visible window (decided 2026-11-16):** "Проверить в окне браузера" opens a plain Edge window with a throwaway profile; the person passes an anti-bot check, logs in or plays a video, then presses "Готово" or closes the window, and whynet checks everything the page loaded. Live counters show while it is open; it gives up after 10 minutes. It is not automated in any way the site can see: no debugging port (sites like ozon.ru turn away a browser with one), its own User-Agent; whynet reads Chromium's network log instead. No page timings or page text there, only the window title.
- **Slow pages:** the time until the page is parsed and shown (DOMContentLoaded) is measured; over 8 s, or never within the 20 s budget, gives `page_slow` — unless the site's own block page (anti-bot, "turn off VPN") already explains it.
- **Slow files (2026-11-16, the author's request: "which block, from which address, its ping, how to fix"):** the hidden browser keeps DevTools' timing of every request, split into phases (waiting in the browser, DNS, connect, TLS, the server's answer, download). Files the person sees missing (images, scripts, styles, fonts) that took 3 s or more, never answered or failed are listed by address (no query: signed links carry tokens) with the phase that took the time; HTTP/2 files queued behind a slow connect are blamed on that connect. Their servers are checked first in the content step, whose ping is now 5 tries: the median, and how many tries lost a packet (a try 800 ms slower than the best one: Windows resends a lost connect after 1 s). Behind a fake-ip router the router answers a connect itself in 0 ms, so the ping there is a TLS handshake. Verdicts by phase: lost packets (connect/TLS, or the server loses ping tries), a slow server (`wait`), or plain "late"; a lossy server alone gives `content_lossy` even when nothing came late this time. The visible window has no DevTools timings: only "until the answer" and the download.
- Browser runs never sign in or sync (Edge does both on its own otherwise, see bugs.md).

## The person's own browser (2026-11-16, the author's request)

whynet checks in its own clean browser, so it can't see what the person's browser adds: extensions, an ad blocker, a built-in VPN. The case that started it: dzen.ru showed grey placeholder blocks in the author's Opera while whynet's Edge loaded everything; a private window worked.

- **Buttons (layout A of the approved mockup `docs/mockups/har.html`):** under the verdict, "Save the AI report | Copy" as one split button; below a line, "У тебя в браузере не так, как здесь?" with "Разобрать мой браузер" and "Открыть в окне браузера". "Details" is a full-width bar under the result. Opening it widens the window to the widest table (up to 1400 px and the screen), closing it narrows the window back. The stability mode keeps its own buttons.
- **The record:** a dialog with three steps for Chromium browsers or Firefox (the default browser picks the tab), then Ctrl+V into the window, "Paste from clipboard", "Pick a file" or a dropped `.har`. The author's Opera could only copy, not save, hence paste first. The instructions ask for "Copy all as HAR (sanitized)": no cookies. A record of one request ("Copy as HAR" on one row, the author's first try) gets its own hint. So does a record under 5 requests (the Network tab filtered to "Doc", the second try): it is not judged at all.
- **Privacy:** only addresses without the query, kinds, statuses, errors, timings and server IPs are decoded; cookies, headers and bodies are never read or kept, and the AI report gets only the decoded fields.
- **Comparison:** the record becomes the 8th step of the last check (`own.*` facts); a record of another site runs that site's check first. Each shown file is matched to whynet's browser by address, else by server ("сервер работал: 5 из 5").
- **Verdicts** come after whynet's own network and broken-content verdicts and before its "late"/"lossy"/"fine" ones: the person's browser stopped the page's own files (`own_blocked`), requests broke there (`own_failed`), files came late there (`own_late`), only ads were stopped (`own_blocked_ads`), nothing went wrong in the record (`own_clean`: record again while the blocks hang).
- Firefox's way of marking requests an extension stopped is not known yet: its status-0 requests count as "no answer" until a live record shows more.

## Updates (2026-11-16, the author's request)

On start whynet asks GitHub Releases for the latest version. When it is newer, a banner offers "Да, обновить / Нет". "Yes" requires a valid GitHub SHA-256 digest, verifies the download, and uses `ReplaceFileW` to install it and keep the previous executable as `whynet.exe.old`. Only one process can install an update to the same path at a time. The old window quits after Windows starts the replacement. If the start fails, whynet restores the previous executable. A recovery failure lists the backup path. The backup remains available until the next replacement, and the release page offers a manual download when automatic installation fails. The executable is unsigned, so update trust depends on the GitHub account and HTTPS.

## Which way to the site (2026-11-16)

For a site behind Cloudflare, whynet asks the site's own `/cdn-cgi/trace` where it sees the person and compares that country with the one an independent server sees. "The site sees you from Germany (Frankfurt node): you reach it through a VPN or proxy" — or "directly". Made for people with a VPN on the router, where it's otherwise unclear which sites go where. The address the site sees is masked in the report (it may be the person's own VPS).

## HTTP/3 as its own fact (2026-12-16)

The checks go over TCP, browsers also use HTTP/3 over UDP 443, so whynet said `sni_blocked` for a site the person's browser opens (Beeline). The attempt starts in the background with the TLS step and a new last step collects it, so it hides behind the TCP timeouts and covers both "TCP cut, QUIC passes" and "only QUIC is cut". The other way, trying QUIC only after a TCP cut, never sees the second case and adds up to 5 s after the cut. Our own minimal QUIC client would be about 200 lines of packet protection with no certificate check ("someone answered", not "the site answered"); a real HTTP/3 request needs a package x/net does not have.

- **A child process**, not the library in the app: `x/net/quic` runs its own goroutines, and a panic in someone else's goroutine can't be recovered, which the "no step may crash the app" rule forbids. The same exe started with `-quic`, 15 ms to an answer, no new file to ship, no new dependency (`golang.org/x/net` was already there).
- **Silence alone means nothing** (measured on the author's network, 49 sites): github.com, vk.com, wikipedia.org and others are silent, and none of them offers HTTP/3. So a silent handshake is `silent` only when the site offered it (`Alt-Svc`, 18 sites, all answered) or answered the version question (a made-up QUIC version, no name in it; Google, Cloudflare, Meta and Yandex answer, Akamai never does, so its silence means nothing). Otherwise it is `unknown`.
- **Rejected:** the HTTPS/SVCB DNS record (a new parser, and youtube.com's has no `alpn`); a control name over QUIC (unstable: cloudflare.com and instagram.com timed out for example.org). One handshake in 18 failed by chance (discord.com, three QUIC flows at once through a fake-ip router), hence "this time" in the note.
- "QUIC alone fails" gets no verdict: browsers fall back to TCP, and on a network that drops QUIC every such site would turn from fine into a warning. The row is yellow with a note, the overall verdict stays.
- Not in the popular sites check (see architecture.md): measured on a scratch copy, 12 sites, 2.8-3.6 s without the step, 3.2-4.0 s with it where QUIC works, 7.6-7.8 s where it is dropped.
- A Windows or antivirus rule against a program starting itself is the risk: the fact is then `error` and the rest of the check is unaffected. Not tested with third-party antivirus.

## Checks (v1)

1. **Local:** route to the internet; system proxy (registry `HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings`); `hosts` entry for the domain; clock skew against the `Date` header of DoH responses (alarm above 5 minutes).
2. **DNS:** system resolver vs DoH over IP literals (1.1.1.1, 8.8.8.8, 9.9.9.9, in turn). Differing answers plus no valid certificate for the domain at the system-resolved IP means spoofing. No DoH reachable at all is a fact of its own and lowers confidence.
3. **TCP:** connect to 443 (and 80) on each IP; classify timeout / reset / refused (Windows errno 10060 / 10054 / 10061, `net.Error.Timeout()`).
4. **TLS:** handshake with the real SNI and a control handshake to the same IP with a neutral SNI. Real fails while control succeeds: blocking by name (DPI). Certificate errors are checked against clock skew and the issuer (antivirus interception).
5. **HTTP:** status, redirects, ISP stub pages (`rules/stubs.yaml`), 403/451 and geo-block hints from the site itself, 5xx, Cloudflare challenge.

Each step records its duration; v1 shows timings under Details, stage 2 builds slow-load analysis on them.

## Later stages

Order of priority (set 2026-11-16, the author's ideas first). The same rules hold for every stage: probes gather facts, rules decide, everything lands in the AI report, nothing may interrupt a VPN.

1. **App check** (the author's idea; was v4; stage 1 designed in [appcheck.md](appcheck.md)). The person picks a running program (a game, Discord, a launcher); whynet records where it connects for a while and checks each address: connect time, the name it belongs to (DNS cache, reverse DNS), its network owner (AS), signs of blocking (no answer, cut by name), whether zapret covers it (name and address lists, Game Filter ports and IPSet Filter), then advice and an AI report for that program.
   - Stage 1, no admin rights: TCP connections with their owning process (`GetExtendedTcpTable`), checked like the content servers of a site.
   - Stage 2 (built 2026-11-17, see appcheck.md): UDP, where most games live. Windows keeps no remote address for UDP sockets, so this needs a kernel network trace (ETW, admin rights, asked for explicitly). Stability over minutes: loss, jitter, reconnects. Full packet capture (Npcap) stays out of scope.
   - First rule, possible on facts whynet already has: Game Filter on with IPSet Filter `none` reaches no address (Flowseal's game sections use `--ipset=ipset-all.txt`).
   - The computer's own load next to the network in the stability check: CPU every 0.5 s (no admin, built 2026-11-16), later frame times (admin), so "the network was calm, the PC was not" is measured. Replaces judging lag by the person's "лагнуло" marks, which come too late to be evidence (see stability.md).
2. **Windows network health** (the author's idea; designed and stage 1 built 2026-11-17, see [health.md](health.md)), a separate button, not part of every check. Read-only first: adapters (errors, link speed, Wi-Fi signal, power saving), DNS servers (answer, speed), Winsock catalog (third-party layers), system and WinHTTP proxy (a stale one pointing nowhere), `hosts`, TCP global settings (autotuning, ECN, RSS), MTU per interface and the real path MTU, broken IPv6 (an address but no route), interface order (a VPN adapter taking the default route), the time service (stopped on the author's PC).
   Fixes come second, in tiers, each shown before it runs, with the old value saved and one-click undo: safe ones without admin (flush the DNS cache, turn off a dead system proxy); admin ones (autotuning back to normal, start time sync); risky ones that need a reboot or can break VPN clients (`netsh winsock reset`, `netsh int ip reset`, which also drops static addresses) only as advice with an explicit warning. VPN adapters and routes are never touched.
3. **Repeat and compare.** The person can change connections between checks. WhyNet repeats the same page in a fresh browser without changing network settings or stopping programs. It compares measurements and explains when the two checks used different modes or rules. [Local history](history.md) can supply an earlier successful baseline.
4. **Second network.** An operator can publish a [static snapshot](second-network.md) of HTTPS root responses for a fixed list. The client fetches the same file for every comparison and matches the domain locally. The service stays off until configured. A single remote measurement cannot establish global availability.
5. **Live mode:** ping router, first ISP hop and an internet target at once to tell Wi-Fi from ISP trouble. "Check everything" over a list of popular sites is built (2026-12-16): a button on the idle screen of "Сайт", not a fifth mode (the question is the same, "a site doesn't open"; the rows lead into the site check). It runs the same steps and rules as the site check, without the browser and the content servers, over 12 built-in sites (`popular` in `rules/markers.yaml`), and says whether the whole internet is down, a part of it, or one site. One silent site is never called a block. Console: `whynet-cli -sites`.
6. **Diagnosis maintenance.** Real-world runs on more ISPs and community-contributed diagnoses feed the lab cases. [Signed updates](rule-updates.md) can adjust existing verdicts when a build trusts a publisher. New probes, texts, destinations and Windows repairs ship in the executable.

## Left to the builder

Exact fact keys and rule schema details, UI layout and styling, timeouts per step, the list of neutral SNI names and DoH endpoints, the ISP stub patterns (collected from real runs).
