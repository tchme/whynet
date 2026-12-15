# Bugs found by the audit of 2026-12-16

## The program list jumped to the top every 4 seconds

- **Symptom:** in the app check the list scrolled back to the start while the person looked for a program; the keyboard focus was lost too.
- **Cause:** a 4 s timer reads the programs again and `render()` replaces the whole page, so `.plist` starts at scroll 0.
- **Fix:** `keepPlace` in `main.js` carries the scroll and the focus over a render; the timer renders only when the list changed; typing a search starts at its first match.
- **Verified:** the built frontend with a stubbed backend and 40 programs in headless Edge: before, scroll 1049 -> 0 at the 4th second; after, 1049 and the focus stay with a list that changes on every read and after picking a program.

## A short user name broke words in the masked report

- **Symptom:** with a Windows user called `art` or `www`, the masked report had `st[user-name]` inside ordinary words and `[user-name].google.com` as the checked site.
- **Cause:** the private values were replaced as plain substrings.
- **Fix:** `replacePrivate` replaces whole words only. An escape before a value (`\n`, `%5C`, `\u0022`) does not count as a part of the word, so the name does not leak through escaped text. The checked site's address is left alone unless it names this computer or a masked IP.
- **Verified:** `TestPrivateValuesAreReplacedAsWholeWords`, and the existing privacy tests unchanged.

## An unreadable HAR file showed a raw system error

- **Symptom:** dropping a folder or a locked file on the window showed an English Windows error.
- **Fix:** `own_unreadable` in `ru.yaml`.
- **Verified:** `TestUnreadableHARFile`.

## Closing or killing whynet left the hidden browser running

- **Symptom:** after the window was closed (or whynet was killed, crashed, or the person signed out) in the middle of a site check, the hidden Edge stayed alive with its debugging port, and its throwaway profile folder stayed in the temp folder (it can hold login cookies).
- **Cause:** nothing cancelled the running check on close, and the browser was a plain child process: Windows does not end children with their parent. A folder in use cannot be removed, and a killed whynet cannot remove its own.
- **Fix:** (1) the browser's main process is put into a job object with KILL_ON_JOB_CLOSE and SILENT_BREAKAWAY_OK (`dieWithUs`): the last handle closes when whynet ends by any means, Windows ends the browser and its renderer, GPU and network processes follow it. Silent breakaway keeps what the person opens from the visible browser window (a downloaded file, a mail client) outside the job, so it does not die with it. Putting whynet itself in a job was rejected: the updated whynet and the person's own browser would die too. (2) `shutdown` cancels the window's context and waits up to 10 s for the running check's cleanup; begin() refuses new checks once the window is closing. (3) `SweepProfiles` (at start and before each browser run) removes old `whynet-browser-<n>` folders: a direct child of the temp folder, a real directory (not a link or junction), untouched for 20 minutes, and renameable (Windows refuses while any process has a file open in it); removed under the new name. It does nothing when whynet runs as administrator, so an administrator never deletes recursively in a folder an unprivileged process could swap.
- **Verified:** with the real CLI, hidden: 14 processes had the profile folder in their command line before the kill and 15 two seconds after it on the old build; 7 before and 0 two seconds after on the new one (the folder stayed, as designed). Setting that folder's time back an hour and running the CLI again removed it. The site check itself still works under the job: github.com gave `br.status ok` with 105 requests on the old build and 104 on the new. Tests: `TestBrowserDiesWithParent` (with a control without the job), `TestReleaseEndsBrowser`, `TestSweepProfiles` (an open file, other names, a plain file), `TestSweepSkipsJunction`, `TestShutdown*`.
- **The real window:** CI opens the built exe, starts a check and closes the window (`.github/window-smoke.ps1`): 5 browser processes during the check, 0 processes and 0 folders after the close, exit code 0.
- **Not verified:** a close during the visible-browser check; a run as administrator on an ordinary PC (Edge may restart itself without the rights, outside the job: `msedge.dll` has a `do-not-de-elevate` switch; suspected, not seen).

## A recording as administrator could outlive whynet

- **Symptom (by reading the code only, never seen):** when whynet itself ran as administrator, the ETW session for frames or UDP was started in its own process; a kill or crash left the session `whynet-etw-<pid>` running until reboot.
- **Cause:** `etw.Stream` had an in-process branch for an elevated whynet.
- **Fix:** the branch is gone: the recording always goes through the helper, which stops its session when the connection breaks, however whynet died. The helper also closes the connection when its session was stopped from outside. A killed helper (needs administrator rights) still leaves its session: `shortcut:` in `runHelper`.
- **Verified:** the code builds and the tests pass; the elevated path itself (`runas` from an elevated process shows no prompt, frames are recorded) was not run: it needs an administrator console.

## A local program could make whynet eat memory while it waited for the helper

- **Symptom:** a local client that sent bytes without a newline made `accept` (the key check of the helper's connection) allocate 3.1 GB in one 2 s turn.
- **Cause:** `ReadString('\n')` has no limit on the line.
- **Fix:** `ReadSlice('\n')` stops at bufio's 4 KB (the key is 33 bytes). Left on purpose, with a `shortcut:`: connections are read one at a time, so a silent program can use up 2 s of the 15 s; it can only make the recording fail, not get in.
- **Verified:** `TestAcceptRejectsOversizedLine` fails on the old code (the connection stays open past the deadline) and passes now. New tests without UAC or ETW: the key check, the helper's jobs and refusal of unknown job names, the job time limit, a broken stream, and the fix helper's malformed input.

## A frame recording that died looked like 0 fps

- **Symptom:** when the helper died halfway, the chart showed 0 fps for the rest of the recording, `live.frames` said "recorded" and the verdict said the game ran evenly; the live row kept the last fps for ever. A recording that died before 30 s said "no game in front", also false.
- **Cause:** the read error of the frame stream was dropped. The window in front was still recorded every tick, so the analysis saw "in front, no frames".
- **Fix:** the stream's error is kept (`Errors["frames"]`) and the frames count up to the last frame of any program; after it the game is "unknown" (-1, like not in front), with the fact `live.frames_end_s`, the line `frames_cut`, the chart hover `tip_game_cut`, a "—" in the live row after 3 s without a frame, and no stalls row in a comparison. The stalls before the break are real and stay. A stream that ended at or after the end of the recording (the one-hour cap) is no break.
- **Verified:** `TestFramesCut` reproduces the case (a 200 s recording, frames end at 100 s: 144 fps at 35 s, -1 at 150 s; a recording without the cut keeps 0 for a game that hangs), `TestSessionBrokenFrames`, `TestUpdateDropsStaleFPS`, `TestCompareSkipsCutFrames`, the report test. Not seen with a real helper dying.

## A correct hosts line was offered for removal

- **Symptom:** "Сеть Windows" called a hosts line "stale" and offered to comment it out when port 443 at its address refused the connection (or answered without TLS, or with a certificate of another site). A private game server, an HTTP-only host or a VPN port looks exactly like that, and the common "fix everything" button took such a line with the rest unseen (the finding shows two names and "(+29)", the confirmation a count).
- **Cause:** a refusal only proves that no HTTPS server stands there; `dead`, `no_tls` and `other_cert` were all taken as "the address is outdated".
- **Fix:** a line is stale only when another site answers at its pinned address (`other_cert` for every name) and public DNS (DoH by IP, ignoring proxies) gives every name another address where HTTPS works with that name's own certificate. A refusal or a port without TLS is never fixable: the new info finding `health_hosts_unsure` says "not sure" and advises `#` by hand; it does not turn the area yellow and carries no names in the report. Public answers that are loopback, private or overlay (100.64/10, 25/8, 26/8) are never dialled, pins to overlay networks count as local, names without a dot or in a local zone are never sent to public DNS, IPv6 pins are kept. `dohQuery` starts from the server that answered last, so a blocked 1.1.1.1 costs one wait. Cost: really outdated lines whose address refuses the connection are no longer repaired by the button. Known limit (`shortcut:`): a private server that answers HTTPS with another name's certificate for a name whose real site works still looks stale; undo brings the line back.
- **Verified:** `TestOnlyAnotherSitesPinIsStale` (14 cases through `readHosts` and `MakePlan`, with local TLS servers), `TestRefusingServerIsNotInTheCommonFix` (30 moved lines plus one private server: the fix has exactly the 30), `TestPinJudgeLimits` (local names never asked, a hanging lookup ends with the parent's deadline, a panic keeps the line, no names in the unsure evidence), `TestOverlayPinsAreLocal`, `TestDoHStartsFromTheServerThatAnswered`, the adapted `TestHostsFixRequiresConfirmedPinFailures` (refusal and failed handshakes no longer offer the line). Live network, temporary files: `kws1.web.telegram.org` at 149.154.167.220 is stale (public 149.154.174.100), `web.telegram.org` there is kept. Not seen: the window, a real fix.

## The undo warning never went away after someone else changed the setting

- **Symptom:** after a fix, if a VPN client or the person changed the same setting, every later check showed the yellow "check the setting by hand" for ever; a hosts undo became impossible after any unrelated edit of the file; W32Time after a reboot (another service process id) did the same.
- **Cause:** `InspectUndo` reported every entry whose undo could not run; a hosts undo needed the whole file to hash as recorded.
- **Fix:** a finished entry whose setting was read and differs from both recorded values is skipped silently by a check (nothing is written: a VPN client that restores the old value makes the undo possible again), and the person's next undo reports it once and drops it, with the text "настройку после этого изменила другая программа или ты сам". Pending, conflicting, 0.7.0 and unreadable entries are never dropped and keep warning; a fix batch never drops anything. Hosts undo takes the entry's own marker off the lines that still carry it (the marker must match its exact shape, because the elevated helper no longer has the file hash to vouch for the entry) and leaves every other byte alone; lines deleted since are counted and said. Entries of 0.7.0 (no marker) still need the whole file to match. The undo's own journal entry records the hash of its result, so a lost reply is recognised on the next run. The journal format is unchanged; a literal 1.1.1 journal is tested. Known limit (`shortcut:`): a restored line stands where it was, above a newer line for the same name that a bypass pack may have appended.
- **Verified:** `TestHostsUndoKeepsForeignLines` (BOM, CRLF, a changed and an added line, verified backup, journal gone), `TestHostsUndoWithDeletedLines`, `TestHostsUndoStates` (forged marks, another fix's mark), `TestJournalFrom111`, `TestInterruptedHostsUndoRecovers`, `TestSettledUndoEntryIsSilentAndKept`, `TestUnsettledUndoEntriesAreReported`, `TestUndoBatchDropsOverwrittenSettingOnce`, `TestUndoNeverDropsWhatItCannotJudge`, `TestFailedDropLeavesTheJournal`, `TestFixBatchKeepsOverwrittenEntry`, `TestW32TimeEntryOfAnotherProcessIsSilent`; `TestHostsReplacementBackupAndPartialUndo` passes unchanged. All on temporary files and a stubbed registry. Not seen: the window, the elevated helper, a real undo. Left: an undo is offered only while some entry can be restored, so an overwritten entry alone stays in the journal (silent) until another fix makes one available.
- **Also (item 9):** the dead `proxy_enable`, `pac_set` and `time_resync` cases of `apply` are gone (the captured path in `applyCaptured` is the only writer of those settings), and the comment of a deleted `editHostsFile` is replaced by the real description above `prepareHostEdit`.


## A correct clock was called 3 minutes off

- **Symptom:** found by the live run before 1.2.0: "Часы компьютера ушли на 3 мин" on a PC whose clock agreed with time servers to 0.1 s; the next run said 82 s. 1.1.1 has it too.
- **Cause:** when `1.1.1.1` does not answer, the time comes from `https://8.8.8.8/`. It redirects to `https://dns.google/`, a page from a cache (`max-age=300`), and Go followed: the `Date` was the page's, up to 5 minutes old.
- **Fix:** `serverDate` does not follow redirects and takes the `Date` of the first answer.
- **Verified:** `TestServerDateIgnoresRedirectTarget` (fails without the fix); live, `curl` shows the redirect's own `Date` equal to the local time and the cached page's 2.5-4 minutes behind.
