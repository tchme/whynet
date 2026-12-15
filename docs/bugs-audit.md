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
