# Roadmap

Order of work agreed on 2026-12-16. The app stays on Go + Wails: a Rust rewrite was considered and rejected (the time goes to the network and the browser, and the bugs are about diagnosis logic, not memory). The reasoning behind the older items is in [design.md](design.md), "Later stages".

| # | Item | State |
|---|---|---|
| 1 | CI: tests, vet, frontend and the exe on every push | done; the first GitHub run was green on 2026-12-16 |
| 2 | ISP stub pages in windows-1251 | done, lab case; not seen live yet |
| 3 | Check popular sites in one click: everything broken, or only some sites? | done: a button in "Сайт" and `whynet-cli -sites`. Seen live only from the console on the author's PC (12 of 12 in 3.5 s). Not seen live: the window itself (checked in a browser with a stubbed backend), a block, a dead router VPN, a slow line |
| 4 | HTTP/3 (QUIC) as its own fact: browsers use it, the checks go over TCP only | done: step `quic`, verdict `tcp_cut_h3_ok`, no new dependency (`golang.org/x/net/quic` in a child process). Tested on loopback servers and live for the "ok" and "closed" facts; not seen: a network that cuts TCP and passes QUIC (needs a friend on Beeline) |
| 5 | "Compare without the bypass": stop zapret/GoodbyeDPI for one check | not started; needs the owner's approval, it stops a running program |
| 6 | English UI | not started |

Needs the owner, not code: a code-signing certificate, a VPS for "down for everyone or only for you?", runs on more ISPs and on Windows 10.
