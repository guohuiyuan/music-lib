package qq

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestCompleteQQMusicLogin(t *testing.T) {
	var authorizeForm url.Values
	var loginPayload map[string]interface{}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/check":
			http.SetCookie(w, &http.Cookie{Name: "p_skey", Value: "test-pskey"})
			http.Redirect(w, r, "/login_jump", http.StatusFound)
		case "/login_jump":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<script>window.parent.postMessage('ok','https://graph.qq.com')</script>"))
		case "/authorize":
			if r.Method != http.MethodPost {
				t.Errorf("authorize method = %s, want POST", r.Method)
			}
			if err := r.ParseForm(); err != nil {
				t.Errorf("parse authorize form: %v", err)
			}
			authorizeForm = r.PostForm
			http.Redirect(w, r, "/callback?code=oauth-code&state=state", http.StatusFound)
		case "/callback":
			http.SetCookie(w, &http.Cookie{Name: "login_type", Value: "1"})
			_, _ = w.Write([]byte("ok"))
		case "/musicu":
			if err := json.NewDecoder(r.Body).Decode(&loginPayload); err != nil {
				t.Errorf("decode login payload: %v", err)
			}
			http.SetCookie(w, &http.Cookie{Name: "uin", Value: "o12345"})
			http.SetCookie(w, &http.Cookie{Name: "qm_keyst", Value: "music-key"})
			http.SetCookie(w, &http.Cookie{Name: "qqmusic_key", Value: "music-key"})
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":0,"req":{"code":0,"data":{}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{
		Jar: jar,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	cookies, err := completeQQMusicLogin(
		client,
		jar,
		server.URL+"/check",
		server.URL+"/authorize",
		server.URL+"/musicu",
	)
	if err != nil {
		t.Fatal(err)
	}
	if cookies["uin"] != "o12345" {
		t.Fatalf("uin = %q, want o12345", cookies["uin"])
	}
	if cookies["qm_keyst"] != "music-key" || cookies["qqmusic_key"] != "music-key" {
		t.Fatalf("music keys = %q / %q, want music-key", cookies["qm_keyst"], cookies["qqmusic_key"])
	}

	if authorizeForm.Get("client_id") != qqOAuthClientID {
		t.Fatalf("client_id = %q, want %q", authorizeForm.Get("client_id"), qqOAuthClientID)
	}
	if authorizeForm.Get("redirect_uri") == "" {
		t.Fatal("authorize redirect_uri is empty")
	}
	if authorizeForm.Get("g_tk") == "" {
		t.Fatal("authorize g_tk is empty")
	}
	if authorizeForm.Get("ui") == "" {
		t.Fatal("authorize ui is empty")
	}

	req, ok := loginPayload["req"].(map[string]interface{})
	if !ok {
		t.Fatalf("login payload req = %#v", loginPayload["req"])
	}
	if req["module"] != "QQConnectLogin.LoginServer" || req["method"] != "QQLogin" {
		t.Fatalf("unexpected login request: %#v", req)
	}
	param, ok := req["param"].(map[string]interface{})
	if !ok || param["code"] != "oauth-code" {
		t.Fatalf("unexpected login params: %#v", req["param"])
	}
}

func TestNormalizeQQMusicCookiesPrefersMusicKey(t *testing.T) {
	got := normalizeQQMusicCookies(map[string]string{
		"uin":         "o123",
		"qm_keyst":    "W_X_test_key",
		"p_skey":      "",
		"qqmusic_key": "",
	})
	if got["qm_keyst"] != "W_X_test_key" {
		t.Fatalf("qm_keyst = %q", got["qm_keyst"])
	}
	if got["qqmusic_key"] != "W_X_test_key" {
		t.Fatalf("qqmusic_key = %q", got["qqmusic_key"])
	}
	if got["uin"] != "o123" {
		t.Fatalf("uin = %q", got["uin"])
	}
}

func TestMergeNonEmptyCookiesDoesNotEraseValues(t *testing.T) {
	target := map[string]string{"p_skey": "valid"}
	mergeNonEmptyCookies(target, map[string]string{"p_skey": "", "uin": "123"})
	if target["p_skey"] != "valid" {
		t.Fatalf("p_skey = %q, want valid", target["p_skey"])
	}
	if target["uin"] != "123" {
		t.Fatalf("uin = %q, want 123", target["uin"])
	}
}

func TestQQCookieStateRoundTrip(t *testing.T) {
	want := map[string]string{"qrsig": "qr-value", "pt_login_sig": "sig-value", "empty": ""}
	encoded := encodeQQCookieState(want)
	if !strings.HasPrefix(encoded, "qrsig=") && !strings.Contains(encoded, "qrsig%3D") {
		// 原始 URL 的 base64 通常以编码后的 ASCII 字节开头，但具体前缀并不属于
		// 约定的一部分，真正重要的是能正确解码。
		t.Logf("encoded state: %s", encoded)
	}
	got := decodeQQCookieState(encoded)
	if got["qrsig"] != "qr-value" {
		t.Fatalf("qrsig = %q, want qr-value", got["qrsig"])
	}
	if got["pt_login_sig"] != "sig-value" {
		t.Fatalf("pt_login_sig = %q, want sig-value", got["pt_login_sig"])
	}
	if _, exists := got["empty"]; exists {
		t.Fatal("empty cookie should not be persisted")
	}
}

func TestQQWXLoginDataCookiesPreserves64BitMusicID(t *testing.T) {
	// 1152921504800000123 超过 IEEE-754 float64 53 位尾数精度，float64 会舍入为 1152921504800000128。
	raw := `{"musicid":1152921504800000123,"musickey":"W_X_demo_key","refresh_token":"1_demo_rt","openid":"op_demo","unionid":"un_demo"}`
	var data map[string]interface{}
	decoder := json.NewDecoder(bytes.NewReader([]byte(raw)))
	decoder.UseNumber()
	if err := decoder.Decode(&data); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}

	got := qqWXLoginDataCookies(data)
	if got["musicid"] != "1152921504800000123" {
		t.Fatalf("musicid = %q, want 1152921504800000123", got["musicid"])
	}
	if got["wxrefresh_token"] != "1_demo_rt" || got["refresh_token"] != "1_demo_rt" {
		t.Fatalf("refresh tokens = %q / %q, want 1_demo_rt", got["refresh_token"], got["wxrefresh_token"])
	}
}

func TestNormalizeQQMusicCookiesFixesWeChatFloat64Rounding(t *testing.T) {
	got := normalizeQQMusicCookies(map[string]string{
		"musicid":      "1152921504800000128",
		"uin":          "1152921504800000128",
		"wxuin":        "1152921504800000123",
		"tmeLoginType": "1",
		"musickey":     "W_X_demo_key",
	})
	if got["musicid"] != "1152921504800000123" || got["uin"] != "1152921504800000123" {
		t.Fatalf("expected wxuin to repair rounded musicid/uin, got musicid=%q uin=%q", got["musicid"], got["uin"])
	}
	if got["qm_keyst"] != "W_X_demo_key" || got["qqmusic_key"] != "W_X_demo_key" {
		t.Fatalf("unexpected music keys: qm_keyst=%q qqmusic_key=%q", got["qm_keyst"], got["qqmusic_key"])
	}
}

func TestRefreshQQMusicCookieWeChat(t *testing.T) {
	var seenComm map[string]interface{}
	var seenModule, seenMethod string
	var seenParam map[string]interface{}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		var body struct {
			Comm map[string]interface{} `json:"comm"`
			Req0 struct {
				Module string                 `json:"module"`
				Method string                 `json:"method"`
				Param  map[string]interface{} `json:"param"`
			} `json:"req_0"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode refresh payload: %v", err)
		}
		seenComm = body.Comm
		seenModule = body.Req0.Module
		seenMethod = body.Req0.Method
		seenParam = body.Req0.Param

		// 模拟 QQ 返回清空旧 QQ 字段的空 Set-Cookie，不应污染结果。
		http.SetCookie(w, &http.Cookie{Name: "psrf_qqopenid", Value: ""})
		http.SetCookie(w, &http.Cookie{Name: "qm_keyst", Value: "W_X_refreshed_key"})
		http.SetCookie(w, &http.Cookie{Name: "euin", Value: "euin_refreshed"})

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"code": 0,
			"req_0": {
				"code": 0,
				"data": {
					"openid": "op_demo",
					"unionid": "un_demo",
					"refresh_token": "1_new_refresh_token",
					"access_token": "1_new_access_token",
					"str_musicid": "1152921504800000123",
					"musicid": 1152921504800000123,
					"musickey": "W_X_refreshed_key",
					"musickeyCreateTime": 1796277346,
					"keyExpiresIn": 259200,
					"loginType": 1
				}
			}
		}`))
	}))
	defer server.Close()

	// 故意传入旧版被 float64 舍入的 musicid/uin，验证会自动用 wxuin 修正。
	staleCookie := "euin=euin_old; musicid=1152921504800000128; musickey=W_X_old_key; openid=op_demo; qm_keyst=W_X_old_key; qqmusic_key=W_X_old_key; refresh_token=1_old_refresh_token; tmeLoginType=1; uin=1152921504800000128; unionid=un_demo; wxrefresh_token=1_old_refresh_token; wxuin=1152921504800000123"
	client := New(staleCookie)
	isVip := false
	client.isVipCache = &isVip
	result, err := client.refreshCookieWith(server.Client(), []string{server.URL})
	if err != nil {
		t.Fatalf("refreshCookieWith failed: %v", err)
	}
	if client.cookie != result.Cookie {
		t.Fatalf("client.cookie was not updated")
	}
	if client.isVipCache != nil {
		t.Fatalf("client.isVipCache should be invalidated after refresh")
	}

	if seenModule != "music.login.LoginServer" || seenMethod != "Login" {
		t.Fatalf("unexpected rpc target: %s.%s", seenModule, seenMethod)
	}
	if seenComm["tmeLoginType"] != "1" || seenComm["uin"] != "1152921504800000123" {
		t.Fatalf("unexpected comm: %#v", seenComm)
	}
	if seenParam["str_musicid"] != "1152921504800000123" || seenParam["loginMode"] != float64(2) {
		t.Fatalf("unexpected param: %#v", seenParam)
	}

	if result.KeyExpiresIn != 259200 || result.MusickeyCreateTime != 1796277346 || result.ExpiresAt != 1796277346+259200 {
		t.Fatalf("unexpected expiry metadata: %+v", result)
	}
	if result.LoginType != 1 {
		t.Fatalf("LoginType = %d, want 1", result.LoginType)
	}
	if result.Cookies["musickey"] != "W_X_refreshed_key" || result.Cookies["qm_keyst"] != "W_X_refreshed_key" || result.Cookies["qqmusic_key"] != "W_X_refreshed_key" {
		t.Fatalf("musickey not synced: %#v", result.Cookies)
	}
	if result.Cookies["musicid"] != "1152921504800000123" || result.Cookies["uin"] != "1152921504800000123" || result.Cookies["wxuin"] != "1152921504800000123" {
		t.Fatalf("exact id not preserved: %#v", result.Cookies)
	}
	if result.Cookies["refresh_token"] != "1_new_refresh_token" || result.Cookies["wxrefresh_token"] != "1_new_refresh_token" {
		t.Fatalf("refresh_token not updated: %#v", result.Cookies)
	}
	if _, exists := result.Cookies["psrf_qqopenid"]; exists {
		t.Fatal("empty Set-Cookie header should not be stored")
	}
}

func TestRefreshQQMusicCookieQQLoginType(t *testing.T) {
	var seenComm map[string]interface{}
	var seenParam map[string]interface{}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Comm map[string]interface{} `json:"comm"`
			Req0 struct {
				Param map[string]interface{} `json:"param"`
			} `json:"req_0"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode refresh payload: %v", err)
		}
		seenComm = body.Comm
		seenParam = body.Req0.Param

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"code": 0,
			"req_0": {
				"code": 0,
				"data": {
					"musicid": 12345678,
					"str_musicid": "12345678",
					"musickey": "Q_H_L_new_key",
					"refresh_key": "rk_new",
					"refresh_token": "rt_new",
					"musickeyCreateTime": 1796277346,
					"keyExpiresIn": 259200,
					"loginType": 2
				}
			}
		}`))
	}))
	defer server.Close()

	qqCookie := "musicid=12345678; uin=12345678; musickey=Q_H_L_old_key; refresh_key=rk_old; refresh_token=rt_old; openid=qq_op; access_token=qq_at; tmeLoginType=2"
	result, err := refreshQQMusicCookie(server.Client(), qqCookie, []string{server.URL})
	if err != nil {
		t.Fatalf("refreshQQMusicCookie failed: %v", err)
	}
	if seenComm["tmeLoginType"] != "2" {
		t.Fatalf("tmeLoginType = %#v, want 2", seenComm["tmeLoginType"])
	}
	if seenParam["musicid"] != float64(12345678) || seenParam["refresh_key"] != "rk_old" || seenParam["access_token"] != "qq_at" {
		t.Fatalf("unexpected QQ refresh param: %#v", seenParam)
	}
	if result.Cookies["musickey"] != "Q_H_L_new_key" || result.Cookies["refresh_key"] != "rk_new" {
		t.Fatalf("unexpected QQ refreshed cookies: %#v", result.Cookies)
	}
}

func TestRefreshQQMusicCookieAuthRejectedDoesNotRetryMirrors(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"req_0":{"code":104400,"data":{}}}`))
	}))
	defer server.Close()

	cookie := "tmeLoginType=1; wxuin=1152921504800000123; musickey=W_X_expired; wxrefresh_token=1_expired"
	_, err := refreshQQMusicCookie(server.Client(), cookie, []string{server.URL + "/1", server.URL + "/2"})
	if err == nil || !strings.Contains(err.Error(), "104400") {
		t.Fatalf("expected 104400 error, got %v", err)
	}
	if calls != 1 {
		t.Fatalf("expected auth rejection not to retry mirrors, got %d calls", calls)
	}
}
