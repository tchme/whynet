# Synthetic HAR fixtures

Run from the repository root with Go. The generator uses only the standard library, makes no network requests and reads no browser data. It requires a new or empty output directory. Keep it outside the checkout.

```powershell
$small = Join-Path $env:TEMP ('whynet-small-' + [guid]::NewGuid())
go run ./tools/harfixtures -out $small
if ($LASTEXITCODE) { throw 'Fixture generation failed' }
Get-Content -LiteralPath (Join-Path $small 'fixtures.json') -Raw
```

The default set contains four files. To include all three size boundaries, use another directory with at least 433 MiB available.

```powershell
$full = Join-Path $env:TEMP ('whynet-full-' + [guid]::NewGuid())
if ((Get-Item -LiteralPath $env:TEMP).PSDrive.Free -lt 433MB) { throw 'Need 433 MiB' }
go run ./tools/harfixtures -out $full -large
if ($LASTEXITCODE) { throw 'Fixture generation failed' }
$entries = Get-Content -LiteralPath (Join-Path $full 'fixtures.json') -Raw | ConvertFrom-Json
foreach ($entry in $entries) {
    $file = Get-Item -LiteralPath (Join-Path $full $entry.file) -ErrorAction Stop
    if ($file.Length -ne $entry.bytes -or (Get-FileHash -LiteralPath $file.FullName -Algorithm SHA256).Hash -ne $entry.sha256) {
        throw "Unexpected file $($entry.file)"
    }
}
```

| File | Bytes | Requests | Expected import |
| --- | ---: | ---: | --- |
| `broken.har` | 2,930 | 0 | `own_not`, three bytes removed from the end of `mixed.har` |
| `empty.har` | 226 | 0 | `own_empty`, no entries |
| `short.har` | 1,756 | 4 | `own_few`, below the five-request minimum |
| `mixed.har` | 2,933 | 7 | `mixed`, one blocked script, one HTTP 404 and one 4,600 ms image |
| `ok-32.har` | 33,554,432 | 8 | `clean`, another page |
| `max-200.har` | 209,715,200 | 5 | `clean`, exactly at the limit |
| `too-large.har` | 209,715,201 | 5 | `own_big`, rejected before parsing |

`fixtures.json` is written last. Each row gives the file name, byte length, SHA-256, usable request count in the source, expected import outcome and page path without a query or fragment. The malformed input has zero usable requests. An oversized file still contains five valid requests. Its size blocks the import.

Each recording uses `/har-check` except `ok-32.har`, which uses `/another-page`. Both use a synthetic `example.com` origin and a 1,250 ms page timing. The strings `HAR_PRIVATE_282`, `HEADER_PRIVATE_282`, `COOKIE_PRIVATE_282` and `IGNORE_ME_282` exercise query, header, cookie and response-body filtering. Check that they stay out of exported reports. Use an isolated lab for interactive import tests because a comparison can trigger network requests.

The generator requests each file's final length before streaming its contents. Sparse filesystems can delay allocation. If a write fails, check the error, keep any completed files separate and retry in a fresh directory. Only a successful exit and a verified manifest identify a complete set.

Run `go test ./tools/harfixtures` to check reproducibility, collision handling and size controls. Tests use scaled-down bodies. No 200 MiB file is needed for routine tests.
