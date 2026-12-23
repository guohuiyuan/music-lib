package qq

import (
	"os"
	"strings"
	"testing"

	"github.com/guohuiyuan/music-lib/model"
)

func TestQQQualityOptionsIntegration(t *testing.T) {
	if os.Getenv("MUSICLIB_RUN_QUALITY_INTEGRATION") != "1" {
		t.Skip("set MUSICLIB_RUN_QUALITY_INTEGRATION=1 to probe QQ")
	}

	cookie := strings.TrimSpace(os.Getenv("MUSICLIB_QQ_COOKIE"))
	if cookie == "" {
		cookie = strings.Trim(qqTestCookie(), "\"'")
	}
	for _, test := range []struct{ name, cookie string }{{"anonymous", ""}, {"configured", cookie}} {
		t.Run(test.name, func(t *testing.T) {
			if test.name == "configured" && test.cookie == "" {
				t.Skip("no QQ cookie")
			}
			client := New(test.cookie)
			options, err := client.AvailableQualityOptions()
			if err != nil {
				t.Fatal(err)
			}
			vip, accountErr := client.IsVipAccount()
			t.Logf("VIP=%t warning=%v options=%d", vip, accountErr, len(options))
			standard := false
			for _, option := range options {
				if option.Value == model.AudioQualityStandard {
					standard = true
				}
			}
			if !standard {
				t.Fatal("standard quality unavailable")
			}
			song := &model.Song{ID: qqQualityProbeSongMID, Source: "qq"}
			link, err := client.GetDownloadURLWithQuality(song, string(model.AudioQualityStandard))
			if err != nil || !strings.HasPrefix(link, "https://ws.stream.qqmusic.qq.com/") {
				t.Fatal("cannot resolve free track at standard quality")
			}
		})
	}
}
