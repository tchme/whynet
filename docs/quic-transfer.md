# HTTP/3 resource failures

A working QUIC handshake on the main host only proves that the handshake worked. A different connection can stall while downloading a script or picture from another host.

## Reproducing the diagnosis

Open Site, check the page in a separate window and scroll to the affected content. Alternatively, record all requests in the user's browser before reloading and import the sanitized HAR through Check my browser. Import the original recording on the affected network. The Markdown report is a summary and cannot replay a HAR.

The browser and HAR steps count explicit QUIC errors outside known ad hosts. A single error is evidence about that request. Several failures may share one connection. The `quic_transfer` rule reports host names, request count and the number of repeated retransmission timeouts. Neither a 498 response nor a slow request alone triggers it. The cause may be anywhere on the path.

## Site identity over HTTP/3

Different DNS answers and a TCP reset on the system address could trigger `dns_spoofed` even when QUIC verified the site there. The rule checked only the two TCP handshakes. It now excludes `quic.status=ok`, allowing `tcp_cut_h3_ok` to explain the difference between the two protocols. A local hosts entry retains its own priority.

The site probe accepts a successful HTTP/3 handshake only for the selected IP, port 443 and the requested name. Missing or conflicting target evidence leaves the raw handshake in the report with `target_mismatch=true` and sets `quic.status=error`. An open UDP port alone cannot verify the site.

`TestVerifiedQUICContradictsDNSSpoof` compares a verified handshake, a foreign certificate and a reply for the alternative address on loopback. It checks all matching rules. `TestQUICVerifiedTarget` covers missing metadata, IP spelling, host names and ports.

The default build uses the embedded rules. On builds with a [rules publisher](rule-updates.md), an active pack can still carry the previous condition. Publishers should include the updated `dns_spoofed` condition when preparing a pack for this version.

## Active comparison

`internal/probe/transfer.go` selects at most one eligible HTTPS GET per step. Only static image, script, font or stylesheet paths on port 443 qualify. The test skips query strings, user information and non-public destinations. It sends fresh requests without original headers, cookies or redirects. Only import recordings from trusted sources. A path can itself contain private information.

The two requests use the same system-resolved public IPv4 address, separate TLS connections and a shared six-second budget including DNS. The HTTP/3 client uses quic-go. The HTTP/2 client uses Go's HTTP/2-only transport. A successful response must use the requested protocol, return 200 or 206 and deliver data. Each measurement reads at most 64 KiB. Success cannot establish that the full object loads. A timeout does not identify a provider, server or filtering tool as the cause.

The `transfer.*` facts are local to the step. The summary prefers an imported QUIC failure over an earlier browser sample. The original measurements remain in their respective steps. The app never changes browser or zapret settings.

## Empty visible recording

A visible check could end with zero requests and a successful status because the collector considered the launcher exit final and the aggregator initialized its status to OK. A browser relaunch is one possible reason for an early exit. The original incident had no process trace.

If the launcher exits within three seconds before the log appears, allow five seconds for a replacement writer. Continue reading until the log ends, the user finishes or the session times out. Never close a window by an exited launcher's PID. A relaunched window may need manual closing. If no page requests remain after filtering, record `br.status=empty`, warn and suggest HAR import.

Tests cover delayed logs, empty results, the seven-error Wildberries case, URL eligibility, local-address rejection, redirects, the read limit and an HTTP/3 response that stalls after headers while HTTP/2 succeeds. See TestDelayedNetlog, TestEmptyVisibleWindow, TestQUICTransferReport, TestTransferHAR and TestTransferPair.
