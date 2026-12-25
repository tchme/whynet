package probe

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"testing"
)

type sampleRoundTrip func(*http.Request) (*http.Response, error)

func (f sampleRoundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestSpotifySamples(t *testing.T) {
	if !contentHost(appProfile("Spotify.exe"), "i.scdn.co") || contentHost("spotify", "scdn.co") || contentHost("spotify", "i.scdn.co.example.org") {
		t.Fatal("profile")
	}
	var img bytes.Buffer
	if err := jpeg.Encode(&img, image.NewGray(image.Rect(0, 0, 3, 3)), nil); err != nil {
		t.Fatal(err)
	}
	rows := spotifySamples(t.Context(), sampleRoundTrip(func(req *http.Request) (*http.Response, error) {
		if req.URL.Scheme != "https" || req.URL.RawQuery != "" {
			t.Error(req.URL)
		}
		data := img.Bytes()
		status := 200
		switch req.URL.Host {
		case "i.scdn.co":
			if req.Method != "GET" || req.URL.Path != coverPath {
				t.Error(req.URL)
			}
		case "image-cdn-ak.spotifycdn.com":
			data = []byte("<html>not an image")
		case "image-cdn-fa.spotifycdn.com":
			status = 302
		default:
			if req.Method != "HEAD" || req.URL.Path != "/" {
				t.Error(req.URL)
			}
			status = 403
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(data))}, nil
	}))
	if len(rows) != 6 {
		t.Fatal(rows)
	}
	for i, want := range []string{"ok", "invalid", "http", "https", "https", "https"} {
		if rows[i].Result != want || rows[i].Cover != (i < 3) {
			t.Fatal(rows)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, x := range checkSpotify(ctx) {
		if x.Result != "failed" {
			t.Fatal(x)
		}
	}
}
