package inspect

import (
	"bytes"
	"context"
	"io"
	"mime"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

// All paths are fixed public samples. The Steam IDs are constants shared by
// everyone, including computers without Steam. Never read a user's library.
type cdnAsset struct{ host, path, kind string }

var samples = [...]cdnAsset{
	{"shared.fastly.steamstatic.com", "/store_item_assets/steam/apps/440/header.jpg", "cover"},
	{"shared.akamai.steamstatic.com", "/store_item_assets/steam/apps/440/header.jpg", "cover"},
	{"cdn.cloudflare.steamstatic.com", "/steamcommunity/public/images/apps/730/69f7ebe2735c366c65c0b33dae00e12dc40edbe4.jpg", "icon"},
	{"cdn.jsdelivr.net", "/npm/jquery@3.7.1/dist/jquery.min.js", "script"},
	{"cdnjs.cloudflare.com", "/ajax/libs/jquery/3.7.1/jquery.min.js", "script"},
}

type CDNSample struct {
	Host     string    `json:"host"`
	Path     string    `json:"path"`
	Kind     string    `json:"kind"`
	Attempts []Attempt `json:"attempts"`
}

// Check an actual prefix, not merely the status code or an HTML gateway
// response. Do not retain response bytes, execute scripts or follow redirects.
func (a cdnAsset) check(resp *http.Response) (string, error) {
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return "http", nil
	}
	if resp.StatusCode == http.StatusPartialContent && !strings.HasPrefix(resp.Header.Get("Content-Range"), "bytes 0-") {
		return "content", nil
	}
	media, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	var prefix [32]byte
	if _, err := io.ReadFull(io.LimitReader(resp.Body, 512), prefix[:]); err != nil {
		return "body", err
	}
	if a.kind == "script" {
		if (media == "application/javascript" || media == "text/javascript" || media == "application/x-javascript") && bytes.HasPrefix(prefix[:], []byte("/*! jQuery v3.7.1 ")) {
			return "ok", nil
		}
	} else if media == "image/jpeg" && bytes.HasPrefix(prefix[:], []byte{0xff, 0xd8, 0xff}) {
		return "ok", nil
	}
	return "content", nil
}

func (s serverTest) tryAsset(ctx context.Context, a cdnAsset) CDNSample {
	row := CDNSample{Host: a.host, Path: a.path, Kind: a.kind}
	uses := make(map[netip.Addr]int)
	for i := 1; i <= 2; i++ {
		if ctx.Err() != nil {
			break
		}
		attempt := s.request(ctx, a.host, i, uses, &a)
		if ctx.Err() != nil {
			break
		}
		row.Attempts = append(row.Attempts, attempt)
		// Repeated HTTP errors, limits, redirects and unexpected content do
		// not establish a transport failure. Do not retry those responses.
		if attempt.Status != 0 || attempt.Stage == "unavailable" || attempt.Stage == "standin" || attempt.Stage == "unknown" {
			break
		}
	}
	return row
}

// CheckCDNs contacts this fixed list only. A blocked system resolver cannot
// prevent the other measurements or hold the entire Windows check open.
func CheckCDNs(ctx context.Context) []CDNSample {
	s := defaultServer()
	s.limit = 3 * time.Second
	return s.assets(ctx, samples[:])
}

func (s serverTest) assets(ctx context.Context, list []cdnAsset) []CDNSample {
	type result struct {
		i      int
		sample CDNSample
	}
	results := make(chan result, len(list))
	rows := make([]CDNSample, len(list))
	for i, a := range list {
		rows[i] = CDNSample{Host: a.host, Path: a.path, Kind: a.kind}
		go func() {
			r := result{i, CDNSample{Host: a.host, Path: a.path, Kind: a.kind}}
			defer func() { recover(); results <- r }()
			r.sample = s.tryAsset(ctx, a)
		}()
	}
	for range list {
		select {
		case v := <-results:
			rows[v.i] = v.sample
		case <-ctx.Done():
			return rows
		}
	}
	return rows
}
