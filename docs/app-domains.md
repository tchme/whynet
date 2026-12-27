# App domains and Spotify covers

## Shared CDN names in app results

- **Symptom:** Spotify showed generic Akamai and Spotify names, so routing those names did not reliably route artwork.
- **Cause:** the TCP table supplies endpoints. A handshake without SNI can return a shared certificate, and a wildcard does not identify a subdomain. Windows can deny access to its DNS cache.
- **Fix:** label certificate guesses and exclude them from follow-up series. The optional desktop DNS/SNI checkbox starts a separate UAC helper for a normal recording. It periodically matches the Windows DNS cache to app connections and reads visible TLS ClientHello names. Only matching process sockets are returned. The recorder checks both endpoints again. The first SNI takes precedence over DNS, certificates and PTR. The domains table preserves up to 16 different SNI names per endpoint. A DNS cache hit only suggests a host.
- **Verification:** TestAppClientHello uses a Go TLS handshake, truncated inputs, shared endpoints and mismatched sockets. TestNamesUnavailable covers missing elevation. TestAppDomains checks both languages, including the distinction between certificate names and sampled hosts. The non-elevated helper completed a local run without a raw socket. Live elevated capture still needs Windows validation.

The helper uses IPv4 raw sockets in IP-level mode. It keeps no packet files or URLs. The report contains hostnames. TCP sampling can miss short connections. Only a complete SNI extension in the first segment is parsed. Existing sockets, QUIC, IPv6, fragmented names, tunnels and encrypted ClientHello may hide the intended name. If raw sockets are unavailable, DNS matches can still be returned. Recording UDP as well can prompt twice.

## Evidence for filtering by name

On a shared address, a server could reject the name inferred from its certificate, a DNS cache entry or a PTR record while accepting the name the app used. The check compared every rejected name with a control and could report filtering with high confidence. Retrying the control name itself could produce the same false result.

The check keeps the name source, TCP measurements and TLS failure detail. A failed guess leaves the TCP result `open` (name unverified). Recorded connection trouble can still trigger `app_blocked_maybe`. Only a failed handshake with the app's first observed SNI and a response to a different control name on the same endpoint set `app.sni`. The explanation lists those names in `app.sni_hosts`. Other rules retain the combined failure summary in `app.blocked_hosts`.

`TestAppNameEvidenceForBlock` uses in-memory TLS with wildcard and exact certificates, cache and PTR names, multiple SNI names, missing names and ambiguous controls. `TestAppLab` checks mixed failures and `TestAppMarkdown` verifies the two lists in Russian and English.

## Unavailable name capture

When elevation failed or only DNS was available, the app and Markdown report could say that no SNI or DNS names were found. The summary depended only on the number of rows. It now requires an active SNI listener and zero observed names. A failed or DNS-only capture keeps its status note, any DNS matches and the ordinary TCP results.

`TestAppDomainsCaptureAvailability` checks both languages with capture disabled, unavailable, limited to DNS or listening. It keeps the empty summary for a working listener with no names and verifies that fallback DNS rows remain visible.

## Independent samples

A Spotify.exe check requests a fixed public album thumbnail from i.scdn.co and the Akamai and Fastly image-cdn hosts. A successful result requires a decoded image. The other three addresses receive HEAD / only. An HTTP error still confirms an HTTPS response, not image delivery. Requests run concurrently with a five-second timeout each and no redirect following. Samples never enter app connection counts or the blocking verdict.

TestSpotifySamples covers valid JPEG, HTML, redirects, HTTP denial and cancellation. A local CLI run returned three decodable images, HTTP 403 for mosaic.scdn.co and o.scdn.co, and no HTTPS response from pl.scdn.co. Results depend on routing and sample availability.

To verify elevated capture, select Spotify, enable DNS and SNI, accept UAC and open uncached albums during recording. Compare the observed names with the independent samples. Repeat without elevation to verify the sample table remains available.
