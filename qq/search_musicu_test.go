package qq

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRequestMusicuSearchShapeAndHeaders(t *testing.T) {
	var captured *http.Request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = r.Clone(r.Context())
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"req_1":{"code":0,"data":{"body":{}}}}`))
	}))
	defer server.Close()

	oldEndpoint := qqMusicuSearchEndpoint
	qqMusicuSearchEndpoint = server.URL
	t.Cleanup(func() { qqMusicuSearchEndpoint = oldEndpoint })

	data, err := New("").requestMusicuSearch("hello world", 0)
	if err != nil {
		t.Fatalf("requestMusicuSearch: %v", err)
	}
	if len(data) == 0 || captured == nil {
		t.Fatal("request was not captured")
	}
	if got := captured.Header.Get("X-Forwarded-For"); got != "" {
		t.Fatalf("musicu search must not send X-Forwarded-For: %q", got)
	}
	if !strings.Contains(captured.URL.RawQuery, "hello+world") {
		t.Fatalf("query spaces must be form-encoded as +, raw query=%q", captured.URL.RawQuery)
	}

	var payload struct {
		Req struct {
			Module string `json:"module"`
			Method string `json:"method"`
			Param  struct {
				Query      string `json:"query"`
				SearchType int    `json:"search_type"`
			} `json:"param"`
		} `json:"req_1"`
	}
	rawData := captured.URL.Query().Get("data")
	if err := json.Unmarshal([]byte(rawData), &payload); err != nil {
		t.Fatalf("decode data payload: %v", err)
	}
	if payload.Req.Module != "music.search.SearchCgiService" ||
		payload.Req.Method != "DoSearchForQQMusicDesktop" ||
		payload.Req.Param.Query != "hello world" ||
		payload.Req.Param.SearchType != 0 {
		t.Fatalf("unexpected musicu payload: %+v", payload)
	}
}

func TestParseQQMusicuSongs(t *testing.T) {
	data := json.RawMessage(`{
		"body": {
			"song": {
				"list": [
					{
						"id": 7247793,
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
