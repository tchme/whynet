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
- **Not verified:** the real window's close (the GUI was not launched), a close during the visible-browser check, a run as administrator (Edge may restart itself without the rights, outside the job: `msedge.dll` has a `do-not-de-elevate` switch; suspected, not seen).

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
