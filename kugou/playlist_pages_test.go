package kugou

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/guohuiyuan/music-lib/model"
)

type playlistTransport func(*http.Request) (*http.Response, error)

func (fn playlistTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func mockPlaylistHTTP(t *testing.T, fn playlistTransport) {
	t.Helper()
	original := http.DefaultTransport
	http.DefaultTransport = fn
	t.Cleanup(func() { http.DefaultTransport = original })
}

func playlistResponse(body string) *http.Response {
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func TestCloudlistPages(t *testing.T) {
	for _, count := range []int{0, 1, 300, 547, 600, 601} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			calls := 0
			mockPlaylistHTTP(t, func(r *http.Request) (*http.Response, error) {
				calls++
				var q struct {
					Page, PageSize int
					ListID         string
				}
				if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
					return nil, err
				}
				if r.URL.Path != "/v4/get_list_all_file" || q.Page != calls || q.PageSize != 300 || q.ListID != "42" {
					t.Fatalf("unexpected request %s %+v", r.URL.Path, q)
				}
				var rows []string
				for n := (q.Page - 1) * 300; n < min(q.Page*300, count); n++ {
					rows = append(rows, fmt.Sprintf(`{"hash":"track-%d"}`, n))
				}
				return playlistResponse(fmt.Sprintf(`{"status":1,"data":{"count":"%d","info":[%s]}}`, count, strings.Join(rows, ","))), nil
			})
			pl, songs, err := New("userid=1; token=test; KUGOU_API_MID=test").GetPlaylistDetail("cloudlist:42")
			if err != nil || len(songs) != count || pl.TrackCount != count || calls != max(1, (count+299)/300) {
				t.Fatalf("calls=%d got=%d err=%v", calls, len(songs), err)
			}
			for i, s := range songs {
				if s.ID != fmt.Sprintf("track-%d", i) || s.Extra["cloud_listid"] != "42" {
					t.Fatalf("song %d = %+v", i, s)
				}
			}
		})
	}
}

func TestPlaylistPageFailures(t *testing.T) {
	for _, reason := range []string{"repeat", "empty", "error"} {
		t.Run(reason, func(t *testing.T) {
			_, songs, err := loadPlaylistPages(&model.Playlist{}, func(page int) (playlistPage, error) {
				if page > 2 {
					t.Fatal("unexpected extra request")
				}
				if page == 2 {
					switch reason {
					case "empty":
						return playlistPage{}, nil
					case "error":
						return playlistPage{}, errors.New("failed page")
					}
				}
				return playlistPage{total: 600, raw: 300, songs: []model.Song{{ID: "one"}}}, nil
			})
			if err == nil || len(songs) > 0 {
				t.Fatalf("expected failure without partial result: %v", err)
			}
		})
	}
}

func TestPublicPlaylistPages(t *testing.T) {
	for _, link := range []string{"https://t1.kugou.com/abc", "https://m.kugou.com/songlist/gcid_3z10z2z00a/?uid=1", "https://www.kugou.com/yy/special/single/123.html"} {
		t.Run(link, func(t *testing.T) {
			var offsets []string
			mockPlaylistHTTP(t, func(r *http.Request) (*http.Response, error) {
				if r.Header.Get("Cookie") != "" {
					t.Fatal("public request has account credentials")
				}
				switch r.URL.Path {
				case "/abc":
					res := playlistResponse("")
					res.StatusCode = 302
					res.Header.Set("Location", "https://activity.kugou.com/share/index.html?global_specialid=collection_3_35_2_0&specialid=0")
					return res, nil
				case "/v3/get_list_info":
					return playlistResponse(`{"data":[{"name":"Example"}]}`), nil
				case "/songlist/gcid_3z10z2z00a/":
					return playlistResponse(`<script>window.$output={"info":{"listinfo":{"list_create_userid":35,"count":301},"songs":[{"hash":"first","privilege":10}]}};</script>`), nil
				case "/pubsongs/v2/get_other_list_file_nofilt":
					q := r.URL.Query()
					if strings.Contains(link, "single") {
						if q.Get("specialid") != "123" {
							t.Fatal("missing numeric id")
						}
					} else if q.Get("global_collection_id") != "collection_3_35_2_0" {
						t.Fatal("wrong collection id")
					}
					offset := q.Get("begin_idx")
					offsets = append(offsets, offset)
					var rows string
					switch offset {
					case "0":
						rows = `{"hash":"first","privilege":10},` + strings.Repeat(`{"hash":"repeat"},`, 298) + `{"shield":1,"fileid":4}`
					case "300":
						rows = `{"hash":"last"}`
					default:
						t.Fatalf("unexpected offset %s", offset)
					}
					return playlistResponse(`{"status":1,"data":{"count":301,"songs":[` + rows + `]}}`), nil
				}
				return nil, fmt.Errorf("unexpected path %q", r.URL.Path)
			})
			pl, songs, err := New("token=private").ParsePlaylist(link)
			if err != nil {
				t.Fatal(err)
			}
			if pl.TrackCount != 301 || len(songs) != 300 || songs[0].ID != "first" || songs[299].ID != "last" || !reflect.DeepEqual(offsets, []string{"0", "300"}) {
				t.Fatalf("total=%d rows=%d offsets=%v", pl.TrackCount, len(songs), offsets)
			}
		})
	}
}

func TestPlaylistRedirectAndIdentity(t *testing.T) {
	mockPlaylistHTTP(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "t.kugou.com" {
			t.Fatalf("followed foreign redirect: %s", r.URL.Host)
		}
		res := playlistResponse("")
		res.StatusCode = 302
		res.Header.Set("Location", "https://unrelated.example/songlist/gcid_abc/")
		return res, nil
	})
	for _, s := range []string{"https://t.kugou.com/abc", "https://t1.kugou.com.example/abc", "https://m.kugou.com/songlist/gcid_abc/foo", "https://t.kugou.com:443/abc"} {
		if _, err := playlistIDFromLink(s); err == nil {
			t.Fatalf("accepted %s", s)
		}
	}
	if collectionFromGCID("gcid_3z10z2z00a", "36") != "" {
		t.Fatal("owner mismatch accepted")
	}
}
