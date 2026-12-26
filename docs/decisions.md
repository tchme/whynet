# Implementation decisions

## Importing large HAR files on Windows, 2026-12-26

[ReadHARFile](../app_har.go) already knows the size of the open file. In Go 1.27.4, `io.ReadAll` collects chunks and copies them into one final slice. Reserving a `bytes.Buffer` from the measured size lets the JSON parser reuse the input bytes. The buffer leaves `bytes.MinRead` for the final EOF check and one extra byte to detect overflow.

The file size is a capacity hint. The importer rejects files over 200 MiB before reserving memory. It reads at most 200 MiB plus one byte and checks the actual length again. A file can grow or shrink between these checks. Clipboard import and the parsing and masking rules are unchanged.

### Measurements

Medians of eight paired runs with alternating order on Windows 11 x64, Go 1.27.4, CGO disabled. Both versions ran the same [benchmark](../app_har_test.go) against newly generated files with five HTTPS requests and a synthetic response body. The timing includes opening a cached file, reading, parsing and retaining the sanitized result. It excludes fixture generation, UI rendering and network checks.

| File | v2.8.1 time | Buffered time | v2.8.1 bytes allocated | Buffered bytes allocated |
| --- | ---: | ---: | ---: | ---: |
| 64 KiB | 0.100 ms | 0.074 ms | 145,633 | 81,246 |
| 8 MiB | 6.50 ms | 5.73 ms | 17,071,913 | 8,404,519 |
| 32 MiB | 25.78 ms | 21.77 ms | 77,261,399 | 33,570,544 |

Bytes are total Go allocations per import. Peak working set and performance on recordings dominated by large request counts remain unmeasured.

### Reproduction

Run the following command at the repository root with the same Go version and `CGO_ENABLED=0`. For the baseline use `v2.8.1` (`59d3b97`) with the same `app_har_test.go` copied into a separate checkout.

```powershell
go test -trimpath . -run '^$' -bench '^BenchmarkReadHARFile$' -benchmem -benchtime 400ms -cpu 1 -count 8
```

`TestReadHARFile` checks the sanitized result and preserves it when the next import is truncated. `TestUnreadableHARFile` covers directories and oversize inputs. A separate local fixture verified the exact 200 MiB boundary. A test-only copy of the method also grew and shrank a temporary file immediately after `Stat`, including growth past the limit by one byte.
