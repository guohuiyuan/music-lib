package qq

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
)

func TestQQSearchSign(t *testing.T) {
	body := []byte(`{"comm":{"ct":"19","cv":"1859","uin":"0"},"req_1":{"method":"DoSearchForQQMusicDesktop","module":"music.search.SearchCgiService","param":{"grp":1,"num_per_page":20,"page_num":1,"query":"2001","search_type":0}}}`)
	if got := qqSearchSign(body); got != "zzce5b60c4o5tbkpgztks8qhr1trimotpxg7k02b84242" {
		t.Fatalf("unexpected search signature: %q", got)
	}
}

func TestRequestMusicuSearchShapeAndHeaders(t *testing.T) {
	var attempts atomic.Int32
	var firstSign atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("expected JSON POST, got %s %q", r.Method, r.Header.Get("Content-Type"))
		}
		if got := r.Header.Get("X-Forwarded-For"); got != "" {
			t.Errorf("musicu search must not send X-Forwarded-For: %q", got)
		}
		if got := r.Header.Get("Cookie"); got != "uin=123" {
			t.Errorf("unexpected cookie: %q", got)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		sign := r.URL.Query().Get("sign")
		if sign != qqSearchSign(body) {
			t.Errorf("signature does not match request body")
		}
		checkMusicuSearchPayload(t, body)
		w.Header().Set("Content-Type", "application/json")
		// HTTP 200 仍可能包含模块错误码 2001。
		if attempts.Add(1) == 1 {
			firstSign.Store(sign)
			_, _ = w.Write([]byte(`{"code":0,"req_1":{"code":2001}}`))
			return
		}
		if firstSign.Load() == sign {
			t.Error("retry reused the same signed request")
		}
		_, _ = w.Write([]byte(`{"code":0,"req_1":{"code":0,"data":{"body":{"album":{"list":[{"albumMID":"album1","albumName":"2001"}]}}}}}`))
	}))
	defer server.Close()

	oldEndpoint := qqMusicuSearchEndpoint
	qqMusicuSearchEndpoint = server.URL
	t.Cleanup(func() { qqMusicuSearchEndpoint = oldEndpoint })

	albums, err := New("uin=123").SearchAlbum("晴天 & hello world")
	if err != nil {
		t.Fatalf("SearchAlbum: %v", err)
	}
	if len(albums) != 1 || albums[0].ID != "album1" || attempts.Load() != 2 {
		t.Fatalf("unexpected result after %d attempts: %v", attempts.Load(), albums)
	}
}

func checkMusicuSearchPayload(t *testing.T, body []byte) {
	t.Helper()
	var payload struct {
		Req struct {
			Module string `json:"module"`
			Method string `json:"method"`
			Param  struct {
				Query      string `json:"query"`
				SearchID   string `json:"searchid"`
				SearchType int    `json:"search_type"`
			} `json:"param"`
		} `json:"req_1"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Errorf("decode data payload: %v", err)
		return
	}
	if payload.Req.Module != "music.search.SearchCgiService" ||
		payload.Req.Method != "DoSearchForQQMusicDesktop" ||
		payload.Req.Param.Query != "晴天 & hello world" ||
		len(payload.Req.Param.SearchID) != 37 ||
		payload.Req.Param.SearchType != 2 {
		t.Errorf("unexpected musicu payload: %+v", payload)
	}
}

func TestParseQQMusicuSongs(t *testing.T) {
	data := json.RawMessage(`{
		"body": {
			"song": {
				"list": [
					{
						"id": 7247793,
						"time_public": "1992-02-14",
						"mid": "000F727c1pqR7Q",
						"name": "雨中的恋人们",
						"title": "雨中的恋人们",
						"interval": 258,
						"singer": [{"name": "黄凯芹"}],
						"album": {"id": 22472, "mid": "002q7GRk0YrTLq", "name": "Stay With Me"},
						"file": {"size_128mp3": 4131326, "size_320mp3": 10327989, "size_flac": 28085239},
						"pay": {"pay_play": 1}
					},
					{
						"id": 123,
						"mid": "003free0000001",
						"name": "免费歌曲",
						"interval": 200,
						"singer": [{"name": "测试歌手"}],
						"album": {"id": 1, "mid": "003album000001", "name": "测试专辑"},
						"file": {"size_128mp3": 3200000, "size_320mp3": 8000000},
						"pay": {"pay_play": 0}
					}
				]
			}
		}
	}`)

	freeSongs, err := parseQQMusicuSongs(data, false)
	if err != nil {
		t.Fatalf("parseQQMusicuSongs(false): %v", err)
	}
	if len(freeSongs) != 1 || freeSongs[0].ID != "003free0000001" {
		t.Fatalf("non-VIP songs = %#v, want only the free song", freeSongs)
	}

	allSongs, err := parseQQMusicuSongs(data, true)
	if err != nil {
		t.Fatalf("parseQQMusicuSongs(true): %v", err)
	}
	if len(allSongs) != 2 {
		t.Fatalf("VIP songs count = %d, want 2", len(allSongs))
	}
	song := allSongs[0]
	if song.Extra["publish_time"] != "1992-02-14" {
		t.Fatalf("missing release date: %v", song.Extra)
	}
	if song.Name != "雨中的恋人们" || song.Artist != "黄凯芹" || song.Album != "Stay With Me" {
		t.Fatalf("unexpected song metadata: %+v", song)
	}
	if song.Duration != 258 || song.Size != 28085239 || song.Bitrate <= 0 || !song.IsVIP {
		t.Fatalf("unexpected song stream metadata: %+v", song)
	}
	if song.Extra["songmid"] != "000F727c1pqR7Q" || song.Extra["album_mid"] != "002q7GRk0YrTLq" {
		t.Fatalf("unexpected song extra: %#v", song.Extra)
	}
}

func TestParseQQMusicuSongsHandlesEmptyStringList(t *testing.T) {
	songs, err := parseQQMusicuSongs(json.RawMessage(`{"body":{"song":{"list":""}}}`), false)
	if err != nil {
		t.Fatalf("empty list parse: %v", err)
	}
	if len(songs) != 0 {
		t.Fatalf("empty list = %#v, want none", songs)
	}
}

func TestParseQQMusicuAlbums(t *testing.T) {
	data := json.RawMessage(`{
		"body": {
			"album": {
				"list": [
					{
						"albumID": 22472,
						"albumMID": "002q7GRk0YrTLq",
						"albumName": "Stay With Me",
						"singerName": "黄凯芹",
						"publicTime": "1992-02-14",
						"song_count": 10
					}
				]
			}
		}
	}`)

	albums, err := parseQQMusicuAlbums(data)
	if err != nil {
		t.Fatalf("parseQQMusicuAlbums: %v", err)
	}
	if len(albums) != 1 {
		t.Fatalf("albums count = %d, want 1", len(albums))
	}
	album := albums[0]
	if album.ID != "002q7GRk0YrTLq" || album.Name != "Stay With Me" ||
		album.Creator != "黄凯芹" || album.TrackCount != 10 {
		t.Fatalf("unexpected album: %+v", album)
	}
	if album.Extra["publish_time"] != "1992-02-14" {
		t.Fatalf("unexpected album extra: %#v", album.Extra)
	}
}

func TestQQMusicuSearchIntegration(t *testing.T) {
	if os.Getenv("MUSICLIB_RUN_QQ_SEARCH_INTEGRATION") != "1" {
		t.Skip("set MUSICLIB_RUN_QQ_SEARCH_INTEGRATION=1 to probe QQ search")
	}
	client := New("")
	songs, err := client.Search("2001")
	if err != nil || len(songs) == 0 {
		t.Errorf("Search(2001): got %d songs, err=%v", len(songs), err)
	}
	albums, err := client.SearchAlbum("2001")
	if err != nil || len(albums) == 0 {
		t.Errorf("SearchAlbum(2001): got %d albums, err=%v", len(albums), err)
	}
}
