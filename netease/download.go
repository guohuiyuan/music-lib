package netease

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/guohuiyuan/music-lib/model"
	"github.com/guohuiyuan/music-lib/utils"
)

func GetDownloadURL(s *model.Song) (string, error) { return defaultNetease.GetDownloadURL(s) }

// GetDownloadURL 返回下载地址。
func (n *Netease) GetDownloadURL(s *model.Song) (string, error) {
	return n.getDownloadURL(s, preferredDownloadLevels(s), true)
}

// GetDownloadURLWithQuality 解析指定的音质档位。选择器不会静默降级会员档位，
// 只有 auto 才会选择更低档位。
func (n *Netease) GetDownloadURLWithQuality(s *model.Song, quality string) (string, error) {
	normalized, ok := model.NormalizeAudioQuality(quality)
	if !ok {
		return "", fmt.Errorf("unsupported netease audio quality: %s", quality)
	}
	if normalized == model.AudioQualityAuto {
		levels := preferredDownloadLevels(s)
		return n.getDownloadURL(s, levels, true)
	}
	levels, ok := neteaseLevelsForQuality(string(normalized))
	if !ok {
		return "", fmt.Errorf("unsupported netease audio quality: %s", quality)
	}
	return n.getDownloadURL(s, levels, false)
}

func (n *Netease) getDownloadURL(s *model.Song, levels []string, allowFallback bool) (string, error) {
	if s == nil {
		return "", errors.New("song is nil")
	}
	if s.Source != "netease" {
		return "", errors.New("source mismatch")
	}

	songID := s.ID
	if s.Extra != nil && s.Extra["song_id"] != "" {
		songID = s.Extra["song_id"]
	}

	if cached, ok := n.getCachedDownloadURL(songID, strings.Join(levels, ",")); ok {
		if cached.ext != "" {
			s.Ext = cached.ext
		}
		return cached.url, nil
	}

	for _, level := range levels {
		// The unencrypted public endpoint has been more stable for ordinary
		// tracks; keep EAPI as the fallback for qualities it resolves better.
		resolvers := []func(string, string) (string, string, int, string, error){
			n.getPublicDownloadURL,
			n.getEAPIDownloadURL,
		}
		for _, resolve := range resolvers {
			url, ext, bitrate, actualLevel, err := resolve(songID, level)
			if err != nil || url == "" {
				continue
			}
			requestedLevel, ok := neteaseQualityForLevel(level)
			if !ok {
				continue
			}
			actualLevelQuality := neteaseAudioQuality(bitrate, ext, actualLevel)
			if !neteaseQualityAtLeast(actualLevelQuality, requestedLevel) {
				continue
			}
			s.Ext = ext
			n.setCachedDownloadURL(songID, strings.Join(levels, ","), url, s.Ext)
			return url, nil
		}
	}
	if !allowFallback {
		return "", neteaseQualityError(strings.Join(levels, ","))
	}

	br := 320000
	expectedBr := 0
	if len(levels) == 1 {
		switch levels[0] {
		case "standard":
			br = 128000
			expectedBr = br
		case "higher":
			br = 192000
			expectedBr = br
		case "exhigh":
			br = 320000
			expectedBr = br
		default:
			if !allowFallback {
				return "", neteaseQualityError(levels[0])
			}
		}
	}

	// 回退到原来的 weapi 接口。
	reqData := map[string]interface{}{
		"ids": []string{songID},
		"br":  br,
	}
	reqJSON, _ := json.Marshal(reqData)
	params, encSecKey := EncryptWeApi(string(reqJSON))
	form := url.Values{}
	form.Set("params", params)
	form.Set("encSecKey", encSecKey)

	headers := []utils.RequestOption{
		utils.WithHeader("Referer", Referer),
		utils.WithHeader("Content-Type", "application/x-www-form-urlencoded"),
		utils.WithHeader("Cookie", n.cookie),
		utils.WithRandomIPHeader(),
	}

	body, err := utils.Post(DownloadAPI, strings.NewReader(form.Encode()), headers...)
	if err != nil {
		return "", err
	}

	var resp struct {
		Data []struct {
			URL  string `json:"url"`
			Code int    `json:"code"`
			Br   int    `json:"br"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", fmt.Errorf("json parse error: %w", err)
	}
	if len(resp.Data) == 0 || resp.Data[0].URL == "" {
		return "", errors.New("download url not found (might be vip or copyright restricted)")
	}
	if expectedBr > 0 && resp.Data[0].Br > 0 && resp.Data[0].Br != expectedBr {
		return "", fmt.Errorf(
			"netease returned %d bps instead of requested %d bps",
			resp.Data[0].Br,
			expectedBr,
		)
	}
	n.setCachedDownloadURL(songID, strings.Join(levels, ","), resp.Data[0].URL, s.Ext)
	return resp.Data[0].URL, nil
}

// getPublicDownloadURL uses the unencrypted player/url/v1 endpoint.  It is
// tried before EAPI because it is stable for ordinary tracks even when EAPI
// returns an empty URL; EAPI remains the fallback for higher client-gated
// qualities.  The result still goes through the same quality validation.
func (n *Netease) getPublicDownloadURL(songID string, quality string) (string, string, int, string, error) {
	params := url.Values{}
	params.Set("ids", "["+songID+"]")
	params.Set("level", quality)
	params.Set("encodeType", neteasePublicEncodeType(quality))

	body, err := utils.Get(neteasePublicDownloadURL+"?"+params.Encode(),
		utils.WithHeader("Referer", Referer),
		utils.WithHeader("Cookie", n.cookie),
		utils.WithHeader("User-Agent", "Mozilla/5.0"),
	)
	if err != nil {
		return "", "", 0, "", err
	}

	var resp struct {
		Data []struct {
			URL        string `json:"url"`
			Code       int    `json:"code"`
			Type       string `json:"type"`
			Bitrate    int    `json:"br"`
			Level      string `json:"level"`
			EncodeType string `json:"encodeType"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", "", 0, "", fmt.Errorf("public download json parse error: %w", err)
	}
	if len(resp.Data) == 0 || resp.Data[0].URL == "" {
		return "", "", 0, "", errors.New("public download url not found")
	}

	item := resp.Data[0]
	actualLevel := strings.ToLower(strings.TrimSpace(item.Level))
	if actualLevel == "" {
		actualLevel = strings.ToLower(strings.TrimSpace(quality))
	}
	ext := normalizeNeteaseAudioType(
		firstNeteaseNonEmpty(item.Type, item.EncodeType),
		actualLevel,
	)
	return item.URL, ext, item.Bitrate, actualLevel, nil
}

func neteasePublicEncodeType(level string) string {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "lossless", "hires", "dolby", "sky", "jymaster", "jyeffect":
		return "flac"
	default:
		return "mp3"
	}
}
