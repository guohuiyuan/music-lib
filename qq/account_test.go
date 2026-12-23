package qq

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/guohuiyuan/music-lib/model"
)

func TestQQAccountAndQualityShareOneRequest(t *testing.T) {
	for _, tc := range []struct {
		name, cookie string
		login, vip   int
		identity     string
		wantVIP      bool
		wantErr      error
	}{
		{"anonymous", "", 1000, 0, `{"vip":0}`, false, nil},
		{"free", "uin=o00123", 0, 0, `{"vip":0}`, false, nil},
		{"vip", "uin=123", 0, 0, `{"vip":1}`, true, nil},
		{"svip", "wxuin=123", 0, 0, `{"svip":1}`, true, nil},
		{"vip with login warning", "uin=123", 1000, 0, `{"vip":1}`, true, nil},
		{"free with lossless", "uin=123", 0, 0, `{"vip":0}`, false, nil},
		{"invalid identity", "uin=123", 0, 0, `{"vip":"unknown"}`, false, errMembershipUnavailable},
		{"expired", "uin=123", 1000, 0, `{"vip":0}`, false, errLoginUnconfirmed},
		{"unavailable", "uin=123", 0, 500, `{}`, false, errMembershipUnavailable},
		{"missing identity", "uin=123", 0, 0, `{}`, false, errMembershipUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			hasLossless := tc.name == "vip" || tc.name == "free with lossless" || tc.name == "invalid identity"
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				var req struct {
					VIP, Login struct{ Method string }
					URLs       struct{ Param struct{ SongMid []string } } `json:"req_1"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}
				if tc.cookie != "" && (req.VIP.Method != "vip_login_base" || req.Login.Method != "GetLoginUserInfo") {
					t.Error("expected account modules alongside the free track")
				}
				if tc.cookie == "" && (req.VIP.Method != "" || req.Login.Method != "") {
					t.Error("anonymous lookup included account modules")
				}
				mids := req.URLs.Param.SongMid
				count := len(qqQualityCandidates)
				if tc.cookie != "" {
					count *= 2
				}
				if len(mids) != count || mids[0] != qqQualityProbeSongMID ||
					(tc.cookie != "" && mids[count-1] != qqPaidProbeSongMID) {
					t.Error("unexpected probe tracks")
				}
				extra := ""
				if hasLossless {
					extra = fmt.Sprintf(`,{"filename":"F000%s%s.flac","purl":"paid.flac"},{"filename":"O801%s%s.ogg","purl":"paid.ogg"}`, qqPaidProbeSongMID, qqPaidProbeSongMID, qqPaidProbeSongMID, qqPaidProbeSongMID)
				}
				fmt.Fprintf(w, `{"code":0,"login":{"code":%d},"vip":{"code":%d,"data":{"identity":%s}},
				"req_1":{"code":0,"data":{"midurlinfo":[{"filename":"O801%s%s.ogg","purl":"free.ogg"}%s]}}}`,
					tc.login, tc.vip, tc.identity, qqQualityProbeSongMID, qqQualityProbeSongMID, extra)
			}))
			defer srv.Close()
			old := qqMusicuEndpoint
			qqMusicuEndpoint = srv.URL
			defer func() { qqMusicuEndpoint = old }()
			client := New(tc.cookie)
			accountProbes.Delete(client.probeKey())
			t.Cleanup(func() { accountProbes.Delete(client.probeKey()) })
			var wg sync.WaitGroup
			for range 8 {
				wg.Go(func() {
					vip, err := New(tc.cookie).IsVipAccount()
					if vip != tc.wantVIP || err != tc.wantErr {
						t.Errorf("vip=%v err=%v", vip, err)
					}
					opts, err := client.AvailableQualityOptions()
					if hasLossless {
						if err != nil || len(opts) != 2 || opts[0].Value != model.AudioQualityLossless || opts[1].Value != model.AudioQualityUltra {
							t.Errorf("expected only detected tiers in priority order, got %v, err=%v", opts, err)
						}
					} else if err != nil || len(opts) != 1 || opts[0].Value != model.AudioQualityUltra {
						t.Errorf("options=%v err=%v", opts, err)
					}
					if (client.QualityWarning() != "") != (tc.wantErr != nil || tc.login == 1000 && tc.cookie != "") {
						t.Error("unexpected warning")
					}
				})
			}
			wg.Wait()
			if calls.Load() != 1 {
				t.Errorf("requests=%d, want 1", calls.Load())
			}
			if tc.name == "free" {
				next := New("uin=456")
				defer accountProbes.Delete(next.probeKey())
				_, _ = next.AvailableQualityOptions()
				if calls.Load() != 2 {
					t.Error("a new login must trigger one new probe")
				}
			}
		})
	}
}

func TestQQSearchSharesAccountProbe(t *testing.T) {
	var probes, searches, downloads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			VIP     json.RawMessage
			Request struct {
				Method string
				Param  struct{ SongMid []string }
			} `json:"req_1"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if req.Request.Method == "DoSearchForQQMusicDesktop" {
			searches.Add(1)
			fmt.Fprint(w, `{"code":0,"req_1":{"code":0,"data":{"body":{"song":{"list":[
     {"mid":"paid","name":"paid","pay":{"pay_play":1}},
     {"mid":"free","name":"free","pay":{"pay_play":0}}
   ]}}}}}`)
			return
		}
		if req.VIP != nil {
			probes.Add(1)
			fmt.Fprintf(w, `{"code":0,"login":{"code":0},"vip":{"code":0,"data":{"identity":{"vip":1}}},
   "req_1":{"code":0,"data":{"midurlinfo":[{"filename":"M500%s%s.mp3","purl":"sample.mp3"}]}}}`, qqQualityProbeSongMID, qqQualityProbeSongMID)
			return
		}
		downloads.Add(1)
		for _, mid := range req.Request.Param.SongMid {
			if mid != "paid" {
				t.Error("expected the selected track only")
			}
		}
		fmt.Fprint(w, `{"code":0,"req_1":{"code":0,"data":{"midurlinfo":[]}}}`)
	}))
	defer server.Close()
	oldSearch, oldURL := qqMusicuSearchEndpoint, qqMusicuEndpoint
	qqMusicuSearchEndpoint, qqMusicuEndpoint = server.URL, server.URL
	defer func() { qqMusicuSearchEndpoint, qqMusicuEndpoint = oldSearch, oldURL }()
	const cookie = "uin=316"
	defer accountProbes.Delete(New(cookie).probeKey())
	songs, err := New(cookie).Search("before")
	if err != nil || len(songs) != 2 || songs[0].ID != "paid" || probes.Load() != 1 || downloads.Load() != 0 {
		t.Fatalf("unexpected cold search: %v, %v", songs, err)
	}
	if _, err = New(cookie).AvailableQualityOptions(); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		songs, err = New(cookie).Search("after")
		if err != nil || len(songs) != 2 || songs[0].ID != "paid" || !songs[0].IsVIP {
			t.Fatalf("unexpected warm search: %v, %v", songs, err)
		}
	}
	if probes.Load() != 1 || searches.Load() != 4 || downloads.Load() != 0 {
		t.Fatalf("probes=%d searches=%d downloads=%d", probes.Load(), searches.Load(), downloads.Load())
	}
	if link, err := New(cookie).GetDownloadURL(&songs[0]); err == nil || link != "" || downloads.Load() != 1 {
		t.Fatal("download must check actual track access")
	}
}
