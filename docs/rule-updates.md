# Signed diagnosis rules

A standard build uses embedded rules. It has no rules publisher, downloads nothing for this feature and ignores any previously installed rules file. The updater for the executable is separate.

## User flow

In **Help**, the diagnostic rules line shows the active set. A build with a publisher also offers **Check for updates**. Confirm the publisher name to download a single static file. The HTTPS server sees the client's network address. No site name, report, history, cookies or current revision is included in the request. WhyNet follows no redirect and stops after eight seconds.

The app verifies the signature, time window, revision and compatibility before offering **Install**. Confirm the exact revision to use it for subsequent checks. A completed check keeps its verdict through language changes, later installations and rollbacks. The Markdown summary identifies the rules. JSON adds `rule_revision` to verdicts from an installed set. Site comparisons explain a change in revision.

**Roll back** restores the previous verified set if still valid. Otherwise it offers the embedded set. The user must confirm the displayed target. A second rollback from the older revision returns to the embedded set. The highest accepted revision stays recorded, so the discarded update is not offered again. Publish a higher revision to reissue it.

## Build configuration

The operator selects both values at build time. The key must be the 64 hex digits of the raw 32-byte Ed25519 public key. Use a public HTTPS domain with a fixed file path and no credentials, port, query or fragment. The example uses a reserved domain. Replace it with the operator's endpoint.

```powershell
$flags = "-X whynet/internal/rulepack.PublicKeyHex=$publicKeyHex -X whynet/internal/rulepack.FeedURL=https://rules.example.org/v1.json"
wails build -ldflags $flags
go build -ldflags $flags -o whynet-cli.exe ./cmd/whynet-cli
```

The same configuration is needed in the CLI for it to read the installed set. It never fetches updates. There is no override in the UI or environment. Shipping a new public key requires a new executable. Keep revision numbers increasing across key changes.

## Preparing an update

Use the sources of the **target executable** to run the publisher on Windows. Copy `diagnoses.yaml`, `live.yaml`, `app.yaml` and `sites.yaml` to a separate input directory and edit the copy. Start with a new positive revision and a validity period of 1–180 days (default 30). Run the diagnosis tests for the proposed rules as well as the package tests.

```powershell
go run ./cmd/whynet-rules prepare -dir .\next-rules -revision 12 -days 30 -out message.json
```

Review the exact output. Use the operator's offline signing process to sign **the unmodified bytes** of `message.json` with Ed25519. Save the raw 64-byte detached signature as `message.sig`. Keep the private key outside the project, app, command line and web server. The helper accepts only the public key and signature.

```powershell
go run ./cmd/whynet-rules seal -message message.json -signature message.sig -key $publicKeyHex -out rules.json
```

The helper verifies the signature and the document again. Both commands refuse to overwrite an existing output. Only `rules.json` is intended for publication. Serve the exact bytes as a static HTTPS file. Formatting the JSON, adding a BOM or appending a newline makes the file invalid. Nothing in this repository automatically signs, publishes or schedules updates.

## Format and limits

- The envelope is compact JSON containing base64 `message` and `signature`. Limit 384 KiB. Verification of the exact message bytes precedes their interpretation.
- The compact message is at most 256 KiB. It includes `format` equal to `whynet.diagnoses.v1`, a positive 32-bit `revision`, Unix seconds `issued` and `expires`, and the four arrays `site`, `live`, `app`, `sites`. The start is inclusive and expiry exclusive. Both JSON layers must round-trip byte for byte.
- Entries contain only `id`, `confidence` and `when`. The executable defines each mode's set of verdict IDs, condition names, allowed values per condition, maximum confidence per verdict and final fallback. A mode can have up to twice its embedded entry count. The publisher can change ordering and combinations. A valid signature does not establish that a diagnosis is correct.
- New verdicts, translations, network targets, marker lists, executable code and Windows repair actions require an app build. Windows health always uses its embedded rules.
- The desktop and CLI re-verify the installed copy at startup. The desktop also checks validity before starting work. A check that is already running finishes on the same set. A missing, invalid or expired set falls back to the embedded one.
- `%LOCALAPPDATA%\whynet\rules-v1.json` holds the highest installed revision and up to two signed envelopes (2 MiB maximum). Changes reload under an exclusive lock, check for intervening writes, sync a temporary file and replace the old one. A malformed outer file is left in place. Close all windows and preserve a copy before moving it aside. Removing or restoring the file can reset the local revision limit. The limit guards against old downloads while this local state remains intact.

## Local verification

`go test ./internal/rulepack ./cmd/whynet-rules .` uses temporary keys and files, synthetic checks and a loopback TLS server. Cases cover signed changes in precedence, wrong keys and signatures, incompatible rules, expired packages, redirects, stale windows, lock contention, rollback, replay, disabled builds and preservation of old reports.
