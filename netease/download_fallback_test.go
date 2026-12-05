package netease

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/guohuiyuan/music-lib/model"
)

func TestPublicDownloadURLParsesPlayerURLV1(t *testing.T) {
	var requestURL string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestURL = r.URL.String()
		if got := r.URL.Query().Get("ids"); got != "[3416268491]" {
			t.Errorf("ids = %q, want [3416268491]", got)
		}
		if got := r.URL.Query().Get("level"); got != "exhigh" {
			t.Errorf("level = %q, want exhigh", got)
		}
		if got := r.URL.Query().Get("encodeType"); got != "mp3" {
			t.Errorf("encodeType = %q, want mp3", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"url":"https://cdn.example/song.mp3","code":200,"type":"mp3","br":320004,"level":"exhigh","encodeType":"mp3"}]}`))
	}))
	defer server.Close()

	oldPublic := neteasePublicDownloadURL
	neteasePublicDownloadURL = server.URL + "/api/song/enhance/player/url/v1"
	t.Cleanup(func() { neteasePublicDownloadURL = oldPublic })

	url, ext, bitrate, level, err := New("").getPublicDownloadURL("3416268491", "exhigh")
	if err != nil {
		t.Fatalf("getPublicDownloadURL: %v", err)
	}
	if url != "https://cdn.example/song.mp3" || ext != "mp3" || bitrate != 320004 || level != "exhigh" {
		t.Fatalf("unexpected public result: url=%q ext=%q br=%d level=%q", url, ext, bitrate, level)
	}
	if !strings.Contains(requestURL, "level=exhigh") || !strings.Contains(requestURL, "encodeType=mp3") {
		t.Fatalf("unexpected public request URL: %q", requestURL)
	}
}

func TestGetDownloadURLPrefersPublicAPI(t *testing.T) {
	var eapiCalls, publicCalls int
	var order []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/eapi/"):
			eapiCalls++
			order = append(order, "eapi")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"url":"https://cdn.example/eapi.mp3","code":200,"type":"mp3","br":320004,"level":"exhigh"}]}`))
		case strings.HasPrefix(r.URL.Path, "/api/"):
			publicCalls++
			order = append(order, "public")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"url":"https://cdn.example/public.mp3","code":200,"type":"mp3","br":320004,"level":"exhigh","encodeType":"mp3"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	oldEAPI := neteaseDownloadEAPIURL
	oldPublic := neteasePublicDownloadURL
	neteaseDownloadEAPIURL = server.URL + "/eapi/song/enhance/player/url/v1"
	neteasePublicDownloadURL = server.URL + "/api/song/enhance/player/url/v1"
	t.Cleanup(func() {
		neteaseDownloadEAPIURL = oldEAPI
		neteasePublicDownloadURL = oldPublic
	})

	song := &model.Song{Source: "netease", ID: "987654321"}
	url, err := New("").getDownloadURL(song, []string{"exhigh"}, false)
	if err != nil {
		t.Fatalf("getDownloadURL: %v", err)
	}
	if url != "https://cdn.example/public.mp3" || song.Ext != "mp3" {
		t.Fatalf("result = %q ext=%q, want public URL and mp3", url, song.Ext)
	}
	if publicCalls != 1 || eapiCalls != 0 || strings.Join(order, ",") != "public" {
		t.Fatalf("expected public-first without EAPI fallback, order=%v eapi=%d public=%d", order, eapiCalls, publicCalls)
	}
}

func TestGetDownloadURLFallsBackToEAPIWhenPublicIsEmpty(t *testing.T) {
	var eapiCalls, publicCalls int
	var order []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/eapi/"):
			eapiCalls++
			order = append(order, "eapi")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"url":"https://cdn.example/eapi.mp3","code":200,"type":"mp3","br":320004,"level":"exhigh"}]}`))
		case strings.HasPrefix(r.URL.Path, "/api/"):
			publicCalls++
			order = append(order, "public")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"url":"","code":200}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	oldEAPI := neteaseDownloadEAPIURL
	oldPublic := neteasePublicDownloadURL
	neteaseDownloadEAPIURL = server.URL + "/eapi/song/enhance/player/url/v1"
	neteasePublicDownloadURL = server.URL + "/api/song/enhance/player/url/v1"
	t.Cleanup(func() {
		neteaseDownloadEAPIURL = oldEAPI
		neteasePublicDownloadURL = oldPublic
	})

	song := &model.Song{Source: "netease", ID: "987654322"}
	url, err := New("").getDownloadURL(song, []string{"exhigh"}, false)
	if err != nil {
		t.Fatalf("getDownloadURL: %v", err)
	}
	if url != "https://cdn.example/eapi.mp3" || song.Ext != "mp3" {
		t.Fatalf("result = %q ext=%q, want EAPI fallback", url, song.Ext)
	}
	if publicCalls != 1 || eapiCalls != 1 || strings.Join(order, ",") != "public,eapi" {
		t.Fatalf("expected public then EAPI, order=%v eapi=%d public=%d", order, eapiCalls, publicCalls)
	}
}
