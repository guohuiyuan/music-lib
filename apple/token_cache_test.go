package apple

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/guohuiyuan/music-lib/utils"
)

type tokenTestTransport func(*http.Request) (*http.Response, error)

func (f tokenTestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func mockAppleRequests(t *testing.T, api func(*http.Request) int) *atomic.Int32 {
	t.Helper()
	previous := http.DefaultTransport
	original := developerTokens.current
	developerTokens.current = nil
	t.Cleanup(func() {
		http.DefaultTransport = previous
		developerTokens.current = original
	})
	var fetches atomic.Int32
	http.DefaultTransport = tokenTestTransport(func(req *http.Request) (*http.Response, error) {
		code, body := 200, "{}"
		switch req.URL.String() {
		case appleHomepageURL:
			fetches.Add(1)
			time.Sleep(time.Millisecond)
			body = `<script src="/assets/index-test.js"></script>`
		case appleHomepageURL + "/assets/index-test.js":
			body = fmt.Sprintf("eyJraWQiOiJXZWJQbGF5S2lkIn0.e30.fake%d", fetches.Load())
		default:
			if req.URL.Hostname() != "amp-api.music.apple.com" {
				return nil, errors.New("unexpected test host")
			}
			code = api(req)
		}
		return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	return &fetches
}

func TestDeveloperTokenConcurrentRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var reject atomic.Bool
		fetches := mockAppleRequests(t, func(r *http.Request) int {
			if reject.Load() && strings.HasSuffix(r.Header.Get("Authorization"), ".fake1") {
				time.Sleep(2 * time.Millisecond)
				return http.StatusUnauthorized
			}
			return http.StatusOK
		})
		shared := New("")
		for pass := int32(1); pass <= 2; pass++ {
			reject.Store(pass == 2)
			var wg sync.WaitGroup
			for i := range 8 {
				wg.Go(func() {
					client := shared
					if i%2 == 0 {
						client = New("")
					}
					if _, err := client.SearchAlbum("test"); err != nil {
						t.Error(err)
					}
				})
			}
			wg.Wait()
			if fetches.Load() != pass {
				t.Fatalf("after pass %d: %d fetches", pass, fetches.Load())
			}
		}
		time.Sleep(10 * time.Minute)
		if _, err := shared.Search("test"); err != nil || fetches.Load() != 3 {
			t.Fatalf("fallback expiration: %v, fetches=%d", err, fetches.Load())
		}
	})
}

func TestDeveloperTokenIsolationAndRetry(t *testing.T) {
	var calls int
	status := http.StatusOK
	var wantCookie string
	var manual bool
	fetches := mockAppleRequests(t, func(r *http.Request) int {
		calls++
		if r.Header.Get("Cookie") != wantCookie || (r.Header.Get("Authorization") == "Bearer manual") != manual {
			t.Error("unexpected user cookie or developer token")
		}
		return status
	})
	run := func(config string, code, wantCalls, wantFetches int) {
		t.Helper()
		status, calls = code, 0
		manual = strings.Contains(config, "token=manual")
		_, err := New(config).SearchAlbum("test")
		if code == 200 && err != nil || code != 200 && !errors.Is(err, utils.HTTPStatusError(code)) {
			t.Fatalf("unexpected error for status %d: %v", code, err)
		}
		if calls != wantCalls || int(fetches.Load()) != wantFetches {
			t.Fatalf("status %d: calls=%d fetches=%d", code, calls, fetches.Load())
		}
	}
	wantCookie = "media-user-token=user1"
	run("media-user-token=user1", 200, 1, 1)
	wantCookie = "media-user-token=user2"
	run("token=manual;media-user-token=user2", 401, 1, 1)
	wantCookie = ""
	run("token=manual", 200, 1, 1)
	run("storefront=cn", 403, 1, 1)
	run("", 500, 1, 1)
	run("", 401, 2, 2)
	run("", 200, 1, 3)
}

func TestTokenRefreshTime(t *testing.T) {
	now := time.Unix(1700000000, 0)
	for _, ttl := range []time.Duration{-time.Second, 30 * time.Second, time.Hour} {
		payload := fmt.Sprintf(`{"exp":%d}`, now.Add(ttl).Unix())
		token := "test." + base64.RawURLEncoding.EncodeToString([]byte(payload)) + ".test"
		got := tokenRefreshTime(token, now)
		if ttl < 0 && got.After(now) || ttl > 0 && (!got.After(now) || !got.Before(now.Add(ttl))) {
			t.Errorf("ttl %s: refresh in %s", ttl, got.Sub(now))
		}
	}
}

func TestDeveloperTokenFetchFailureIsRetried(t *testing.T) {
	fetches := mockAppleRequests(t, func(*http.Request) int { return http.StatusOK })
	healthy := http.DefaultTransport
	http.DefaultTransport = tokenTestTransport(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("temporary network failure")
	})
	if _, err := New("").SearchAlbum("test"); err == nil {
		t.Fatal("expected initial fetch to fail")
	}
	http.DefaultTransport = healthy
	first, err := developerTokens.get()
	if err != nil {
		t.Fatal(err)
	}
	developerTokens.invalidate(first)
	second, err := developerTokens.get()
	if err != nil {
		t.Fatal(err)
	}
	developerTokens.invalidate(first) // delayed rejection of the old token
	got, err := developerTokens.get()
	if err != nil || got != second || fetches.Load() != 2 {
		t.Fatalf("delayed 401 caused another refresh: fetches=%d, err=%v", fetches.Load(), err)
	}
}
