# Site history

Only the desktop site check can record visits. Recording starts off. The first explicit setting change or favorite creates `%LOCALAPPDATA%\whynet\sites.json`. An ordinary check with recording off creates nothing. The file is local, unencrypted and independent of report masking.

## File format

- Version 1 JSON stores `enabled`, up to 20 favorite domain names and up to 100 entries in reverse completion order. Favorites open the HTTPS root, never a saved URL.
- An entry holds a readable ASCII domain, `page` (hex SHA-256 of the canonical host, a NUL byte and the escaped path) and a typed `report.SiteSummary`. The hash supports equality checks. Someone with the file could guess a common path and check its hash.
- The summary contains the start time, diagnosis identifier, confidence, optional signed rule revision and a limited set of numeric timings, statuses and counts. A missing revision means built-in rules. No headers, user names, content, IP addresses, report text, raw URLs or browser records are copied into it.
- Skip URLs containing `?`, `#` or `@`, visible browser checks even if the browser fails, HAR analysis, IP literals and names outside known public DNS suffixes. A public suffix alone cannot guarantee a public destination. Only an explicit favorite action stores a favorite.
- Every change reloads the file under an exclusive Windows handle, syncs a temporary file in the same directory and renames it. An unreadable, malformed, incompatible or oversized (over 1 MiB) file is left in place. The check still returns its diagnosis. Close other windows and move an incompatible file aside before starting fresh.

## Comparisons

The graph shows HTTP step time from the last 12 checks of a domain, oldest to newest. A missing response leaves a gap. This number includes any redirects handled by that step.

A successful baseline requires the same domain and path fingerprint, an earlier start time, `all_ok` and a measured browser load event. “Compare with last success” reads the file again, runs no network check and adds no entry. Only the chosen summary enters the report. “Repeat and compare” uses the previous in-memory result independently of history.

Turning recording off leaves existing entries available. Clearing removes entries and a history-derived comparison in the current window. It preserves favorites and the recording preference. It cannot change a report already saved or copied elsewhere.
