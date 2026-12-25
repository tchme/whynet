package probe

import (
	"context"
	"net/http"
	"sync"
	"time"
)

// Public thumbnail returned by Spotify oEmbed. No account or listening history.
const coverPath = "/image/ab67616d00001e02baf89eb11ec7c657805d2da0"

var spotifyHosts = []string{"i.scdn.co", "image-cdn-ak.spotifycdn.com", "image-cdn-fa.spotifycdn.com", "mosaic.scdn.co", "pl.scdn.co", "o.scdn.co"}

type SpotifyCheck struct {
	Host   string `json:"host"`
	Cover  bool   `json:"cover"`
	Result string `json:"result"`
	Status int    `json:"status,omitempty"`
}

func checkSpotify(ctx context.Context) []SpotifyCheck {
	tr := &http.Transport{DisableCompression: true, MaxResponseHeaderBytes: 64 << 10}
	defer tr.CloseIdleConnections()
	return spotifySamples(ctx, tr)
}

func spotifySamples(ctx context.Context, tr http.RoundTripper) []SpotifyCheck {
	out := make([]SpotifyCheck, len(spotifyHosts))
	var wg sync.WaitGroup
	for i, host := range spotifyHosts {
		wg.Go(func() {
			r := &out[i]
			r.Host = host
			switch host {
			case "i.scdn.co", "image-cdn-ak.spotifycdn.com", "image-cdn-fa.spotifycdn.com":
				r.Cover = true
				var im SteamImage
				im.remote(ctx, tr, "https://"+host+coverPath)
				r.Result, r.Status = im.Remote, im.Status
			default:
				// No verified sample for these endpoints. Any HTTP response proves HTTPS only.
				r.Result = "failed"
				ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
				defer cancel()
				req, _ := http.NewRequestWithContext(ctx, http.MethodHead, "https://"+host+"/", nil)
				if resp, err := tr.RoundTrip(req); err == nil {
					resp.Body.Close()
					r.Result, r.Status = "https", resp.StatusCode
				}
			}
		})
	}
	wg.Wait()
	return out
}
