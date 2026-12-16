# Optional second network

Disabled by default. No public WhyNet service is configured. A regular check, startup and history comparison never contact a status server. Only a separate confirmation in a site's result authorizes a download.

## Operator side

Use a separate machine with an independent internet connection. The owner chooses up to 32 unique public domains in a local UTF-8 text file, one lower-case ASCII name per line. Blank lines and lines beginning with `#` are ignored. Use only sites you are allowed to monitor. The list and the observations will be visible to anyone given the feed URL.

Build with `go build -trimpath -o whynet-status ./cmd/whynet-status`. The tool is a one-shot command, has no listener and receives no requests from the desktop. On the operator's machine, run `whynet-status sites.txt > status.next`. Publish a successful run as a static JSON file over HTTPS by renaming it in the same directory. Keep the prior file on failure. A typical refresh interval is one minute. Use the existing web server's request limits and keep caching shorter than a minute. Configure logging and access to suit the server owner. WhyNet creates no scheduled jobs and deploys nothing.

The publisher checks four sites at a time with a five-second limit per site. It resolves IPv4 once, skips missing, mixed private/public and special-use answers, and uses the first accepted address for a single HTTPS HEAD request to the root on port 443. Certificate verification uses the site name. No redirects, proxies, browser sessions, page contents, saved headers, arbitrary ports or client-supplied targets. Hosts that require other methods, IPv6 or redirects can behave differently in a real browser.

## Desktop side

Set `WHYNET_STATUS_URL` in the environment of the desktop process before starting it. Use a public HTTPS domain and a fixed file path, e.g. `https://status.example.org/v1.json`. No credentials, port, query or fragment are accepted. Leave the variable unset to disable the feature. An invalid value also disables it.

After a site check choose the second-network comparison, review the provider name and confirm. Every site uses the **same GET request**. The server sees the client's network address. No target domain, path, report, saved result or browser cookie is sent. The comparison only matches the exact host locally. No redirect is followed. The request times out after six seconds and reads up to 32 KiB of JSON.

```json
{"version":1,"sites":[{"host":"example.org","at":"2026-12-16T22:00:00Z","outcome":"reply","code":200,"ms":184}]}
```

The example timestamp is illustrative. The application rejects a measurement older than three minutes or over 30 seconds in the future. Duplicate hosts, invalid fields, unsupported versions and an empty list make the snapshot unusable. Missing sites, outdated entries and download errors are distinguished from an actual observation.

- `reply` records an HTTP response, including a redirect, denial or server error. The code and duration cover the root request including DNS.
- `no_reply` records a failed request. The snapshot cannot determine whether the site is down everywhere.
- `skipped` has no usable measurement.

Only the selected observation enters the current site report under `second_network`. No provider URL or unrelated rows are included. A new check discards it. Local history and the local verdict stay unchanged.

## Offline verification

`go test ./cmd/whynet-status ./internal/second .` uses local fixtures, injected measurements and a loopback TLS server for this feature. The tests cover the default-off behavior, refused addresses, partial snapshots, request privacy, redirects, stale data, cancellation and report scope. Running the live publisher is a separate operator action.
