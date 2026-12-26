package twitch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pedrosatin/ttv-tui/internal/catalog"
)

func TestChannelsByLoginsLatencyBaseline(t *testing.T) {
	if os.Getenv("TTV_PERF_BATCHES") == "" {
		t.Skip("set TTV_PERF_BATCHES=1 to measure batch latency")
	}
	const delay = 200 * time.Millisecond
	for _, size := range []int{100, 300, 1000} {
		t.Run(fmt.Sprintf("%d", size), func(t *testing.T) {
			const n = 5
			durs := make([]time.Duration, 0, n)
			var maxPeak int32
			for i := 0; i < n; i++ {
				var concurrent, peak int32
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					cur := atomic.AddInt32(&concurrent, 1)
					for {
						old := atomic.LoadInt32(&peak)
						if cur <= old || atomic.CompareAndSwapInt32(&peak, old, cur) {
							break
						}
					}
					time.Sleep(delay)
					atomic.AddInt32(&concurrent, -1)
					var req gqlRequest
					_ = json.NewDecoder(r.Body).Decode(&req)
					logins, _ := req.Variables["logins"].([]any)
					users := make([]string, 0, len(logins))
					for j, l := range logins {
						users = append(users, fmt.Sprintf(`{"id":"%d","login":%q,"displayName":%q,"stream":null}`, j, l, l))
					}
					w.Header().Set("Content-Type", "application/json")
					_, _ = fmt.Fprintf(w, `{"data":{"users":[%s]}}`, strings.Join(users, ","))
				}))
				logins := make([]string, size)
				for j := range logins {
					logins[j] = fmt.Sprintf("canal%04d", j)
				}
				src := NewGQLSource(GQLConfig{Endpoint: srv.URL, HTTPClient: srv.Client()})
				start := time.Now()
				got, err := src.ChannelsByLogins(context.Background(), logins)
				elapsed := time.Since(start)
				srv.Close()
				if err != nil {
					t.Fatalf("ChannelsByLogins: %v", err)
				}
				if len(got) != size {
					t.Fatalf("len(got)=%d want %d", len(got), size)
				}
				durs = append(durs, elapsed)
				if peak > maxPeak {
					maxPeak = peak
				}
			}
			sort.Slice(durs, func(i, j int) bool { return durs[i] < durs[j] })
			med := durs[len(durs)/2]
			t.Logf("delay=%s channels=%d batches≈%d median=%s min=%s max=%s peak_concurrent=%d",
				delay, size, (size+99)/100, med, durs[0], durs[len(durs)-1], maxPeak)
		})
	}
}

func TestChannelsByLoginsParallelCapsConcurrencyAndKeepsOrder(t *testing.T) {
	const delay = 50 * time.Millisecond
	var concurrent, peak int32
	var mu sync.Mutex
	var seen [][]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cur := atomic.AddInt32(&concurrent, 1)
		for {
			old := atomic.LoadInt32(&peak)
			if cur <= old || atomic.CompareAndSwapInt32(&peak, old, cur) {
				break
			}
		}
		time.Sleep(delay)
		atomic.AddInt32(&concurrent, -1)

		var req gqlRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		raw, _ := req.Variables["logins"].([]any)
		batch := make([]string, len(raw))
		users := make([]string, 0, len(raw))
		for i, l := range raw {
			login, _ := l.(string)
			batch[i] = login
			users = append(users, fmt.Sprintf(`{"id":"%d","login":%q,"displayName":%q,"stream":null}`, i, login, login))
		}
		mu.Lock()
		seen = append(seen, batch)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"data":{"users":[%s]}}`, strings.Join(users, ","))
	}))
	defer srv.Close()

	logins := make([]string, 350)
	for i := range logins {
		logins[i] = fmt.Sprintf("canal%03d", i)
	}
	src := NewGQLSource(GQLConfig{Endpoint: srv.URL, HTTPClient: srv.Client()})
	got, err := src.ChannelsByLogins(context.Background(), logins)
	if err != nil {
		t.Fatalf("ChannelsByLogins: %v", err)
	}
	if len(got) != 350 {
		t.Fatalf("len(got)=%d want 350", len(got))
	}
	for i, ch := range got {
		if ch.Login != logins[i] {
			t.Fatalf("got[%d].Login=%q want %q", i, ch.Login, logins[i])
		}
	}
	if got := atomic.LoadInt32(&peak); got < 2 {
		t.Fatalf("peak concurrent=%d, want >=2", got)
	}
	if got := atomic.LoadInt32(&peak); got > maxConcurrentLoginBatches {
		t.Fatalf("peak concurrent=%d, want <=%d", got, maxConcurrentLoginBatches)
	}
	if len(seen) != 4 {
		t.Fatalf("batches=%d want 4", len(seen))
	}
}

func TestChannelsByLoginsParallelFailedBatchFailsWholeLookup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req gqlRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		raw, _ := req.Variables["logins"].([]any)
		for _, l := range raw {
			login, _ := l.(string)
			// Only the second batch includes canal100, so every retry of that batch fails.
			if login == "canal100" {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
		}
		users := make([]string, 0, len(raw))
		for i, l := range raw {
			users = append(users, fmt.Sprintf(`{"id":"%d","login":%q,"displayName":%q,"stream":null}`, i, l, l))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"data":{"users":[%s]}}`, strings.Join(users, ","))
	}))
	defer srv.Close()

	logins := make([]string, 250)
	for i := range logins {
		logins[i] = fmt.Sprintf("canal%03d", i)
	}
	src := NewGQLSource(GQLConfig{
		Endpoint:   srv.URL,
		HTTPClient: srv.Client(),
		Sleep:      func(context.Context, time.Duration) error { return nil },
	})
	got, err := src.ChannelsByLogins(context.Background(), logins)
	if err == nil || len(got) != 0 {
		t.Fatalf("got (%d items, err=%v), want failure with no items", len(got), err)
	}
	if catalog.KindOf(err) != catalog.Servidor {
		t.Fatalf("KindOf=%q want %q (err=%v)", catalog.KindOf(err), catalog.Servidor, err)
	}
}

func TestChannelsByLoginsParallelHonorsCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tr := &stallingTransport{onCall: func(int32) { cancel() }}
	src := NewGQLSource(GQLConfig{
		Endpoint:       "http://gql.invalid/gql",
		HTTPClient:     &http.Client{Transport: tr},
		RequestTimeout: time.Hour,
		Sleep: func(context.Context, time.Duration) error {
			t.Error("canceled caller context must not retry")
			return nil
		},
	})
	logins := make([]string, 250)
	for i := range logins {
		logins[i] = fmt.Sprintf("canal%03d", i)
	}
	_, err := src.ChannelsByLogins(ctx, logins)
	if catalog.KindOf(err) != catalog.Rede {
		t.Fatalf("KindOf=%q want Rede (err=%v)", catalog.KindOf(err), err)
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v, want context.Canceled", err)
	}
}
