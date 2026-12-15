package probe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
)

// A blocked first server costs 4 s per question: the next ones start from the server that answered.
func TestDoHStartsFromTheServerThatAnswered(t *testing.T) {
	var hits [2]atomic.Int32
	var down atomic.Int32 // the server that answers 500
	down.Store(0)
	var srv [2]*httptest.Server
	for i := range srv {
		srv[i] = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits[i].Add(1)
			if int(down.Load()) == i {
				http.Error(w, "blocked", http.StatusInternalServerError)
				return
			}
			w.Write([]byte(`{"Status":0,"Answer":[{"type":1,"data":"192.0.2.1"}]}`))
		}))
		defer srv[i].Close()
	}
	old, oldFirst := dohServers, dohFirst.Load()
	dohServers = []string{srv[0].URL, srv[1].URL}
	dohFirst.Store(0)
	t.Cleanup(func() { dohServers = old; dohFirst.Store(oldFirst) })

	ask := func() {
		t.Helper()
		if a, err := dohLookup(context.Background(), "a.example"); err != nil || len(a.IPs) != 1 {
			t.Errorf("lookup: %+v, %v", a, err)
		}
	}
	ask() // the first fails, the second answers
	ask() // goes straight to the second
	if hits[0].Load() != 1 || hits[1].Load() != 2 {
		t.Fatalf("the first server was asked again: %d and %d", hits[0].Load(), hits[1].Load())
	}
	down.Store(1) // now the second one breaks: fall back to the first
	ask()
	if hits[0].Load() != 2 || hits[1].Load() != 3 {
		t.Fatalf("no fall back: %d and %d", hits[0].Load(), hits[1].Load())
	}
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() { defer wg.Done(); ask() }()
	}
	wg.Wait()
}
