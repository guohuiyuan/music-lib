package qq

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/guohuiyuan/music-lib/model"
)

const (
	qqQualityProbeSongMID = "003hKob536i6FA" // 《起风了》免费版本
	qqPaidProbeSongMID    = "0039MnYb0qxYhV" // 《晴天》付费版本
)

type qualityCandidate struct {
	prefix  string
	ext     string
	quality model.AudioQualityOption
}

// 这里的顺序同时也是自动选择优先级：音质从高到低。
var qqQualityCandidates = []qualityCandidate{
	{
		prefix: "AI00",
		ext:    "flac",
		quality: model.AudioQualityOption{
			Value: model.AudioQualityMaster, Label: "臻品母带", Format: "flac", VIP: true,
		},
	},
	{
		prefix: "Q001",
		ext:    "flac",
		quality: model.AudioQualityOption{
			Value: model.AudioQualityAtmos51, Label: "全景声 5.1", Format: "flac", VIP: true,
		},
	},
	{
		prefix: "Q000",
		ext:    "flac",
		quality: model.AudioQualityOption{
			Value: model.AudioQualityAtmos, Label: "全景声 2.0", Format: "flac", VIP: true,
		},
	},
	{
		prefix: "F000",
		ext:    "flac",
		quality: model.AudioQualityOption{
			Value: model.AudioQualityLossless, Label: "无损音质", Format: "flac", VIP: true,
		},
	},
	{
		prefix: "O801",
		ext:    "ogg",
		quality: model.AudioQualityOption{
			Value: model.AudioQualityUltra, Label: "超高品质", Format: "ogg", Bitrate: 640,
		},
	},
	{
		prefix: "M800",
		ext:    "mp3",
		quality: model.AudioQualityOption{
			Value: model.AudioQualityHigh, Label: "高品质", Format: "mp3", Bitrate: 320,
		},
	},
	{
		prefix: "M500",
		ext:    "mp3",
		quality: model.AudioQualityOption{
			Value: model.AudioQualityStandard, Label: "标准音质", Format: "mp3", Bitrate: 128,
		},
	},
}

// ListQualityOptions 返回 QQ 音乐支持的全部音质档位。
func ListQualityOptions() []model.AudioQualityOption {
	options := make([]model.AudioQualityOption, 0, len(qqQualityCandidates))
	for _, candidate := range qqQualityCandidates {
		options = append(options, candidate.quality)
	}
	return options
}

// AvailableQualityOptions 返回可选的偏好档位，具体歌曲仍需单独查询播放地址。
func (q *QQ) AvailableQualityOptions() ([]model.AudioQualityOption, error) {
	p := q.probeAccount()
	return append([]model.AudioQualityOption(nil), p.options...), p.qualityErr
}

func availableQualityOptionsFromPurls(songMIDs []string, purls map[string]string) []model.AudioQualityOption {
	options := make([]model.AudioQualityOption, 0, len(qqQualityCandidates))
	for _, candidate := range qqQualityCandidates {
		for _, mid := range songMIDs {
			if purls[qualityFilename(mid, candidate)] != "" {
				options = append(options, candidate.quality)
				break
			}
		}
	}
	return options
}

func qualityCandidateFor(value string) (qualityCandidate, bool) {
	quality, ok := model.NormalizeAudioQuality(value)
	if !ok || quality == model.AudioQualityAuto {
		return qualityCandidate{}, false
	}
	for _, candidate := range qqQualityCandidates {
		if candidate.quality.Value == quality {
			return candidate, true
		}
	}
	return qualityCandidate{}, false
}

func qualityFilename(songMID string, candidate qualityCandidate) string {
	return fmt.Sprintf("%s%s%s.%s", candidate.prefix, songMID, songMID, candidate.ext)
}

var qqMusicuEndpoint = "https://u.y.qq.com/cgi-bin/musicu.fcg"

type qualityResponse struct {
	accountResponse
	Code *int
	Req1 qualityBatch `json:"req_1"`
}

type qualityBatch struct {
	Code *int
	Data struct {
		MidURLInfo []struct {
			Filename, Purl string
			Result         int
		}
	}
}

func (q *QQ) fetchQuality(songMIDs []string, candidates []qualityCandidate, checkAccount bool) (*qualityResponse, error) {
	uin, _ := strconv.ParseUint(normalizeQQUIN(q.cookie), 10, 64)
	r := rand.New(rand.NewSource(time.Now().UnixNano()))
	guid := fmt.Sprintf("%d", r.Int63n(9000000000)+1000000000)

	count := len(songMIDs) * len(candidates)
	filenames := make([]string, 0, count)
	songmids := make([]string, 0, count)
	for _, mid := range songMIDs {
		for _, candidate := range candidates {
			filenames = append(filenames, qualityFilename(mid, candidate))
			songmids = append(songmids, mid)
		}
	}

	reqData := map[string]interface{}{
		"comm": map[string]interface{}{
			"cv":          4747474,
			"ct":          24,
			"format":      "json",
			"inCharset":   "utf-8",
			"outCharset":  "utf-8",
			"notice":      0,
			"platform":    "yqq.json",
			"needNewCode": 1,
			"uin":         uin,
		},
		"req_1": map[string]interface{}{
			"module": "music.vkey.GetVkey",
			"method": "UrlGetVkey",
			"param": map[string]interface{}{
				"guid":      guid,
				"songmid":   songmids,
				"songtype":  make([]int, count),
				"uin":       strconv.FormatUint(uin, 10),
				"loginflag": 1,
				"platform":  "20",
				"filename":  filenames,
			},
		},
	}

	if checkAccount {
		reqData["vip"] = map[string]any{"module": "VipLogin.VipLoginInter", "method": "vip_login_base", "param": struct{}{}}
		reqData["login"] = map[string]any{"module": "music.UserInfo.userInfoServer", "method": "GetLoginUserInfo", "param": struct{}{}}
	}
	jsonData, err := json.Marshal(reqData)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodPost, qqMusicuEndpoint, bytes.NewReader(jsonData))
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Referer", DownloadReferer)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", q.cookie)
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("qq geturl http status: %d", resp.StatusCode)
	}
	var result qualityResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("qq geturl json parse error: %w", err)
	}
	if result.Code == nil || *result.Code != 0 {
		return nil, errors.New("qq geturl request failed")
	}
	return &result, nil
}

func (result *qualityResponse) urls() (map[string]string, error) {
	batch := result.Req1
	purls := make(map[string]string, len(batch.Data.MidURLInfo))
	if batch.Code == nil {
		return nil, errors.New("qq geturl missing response")
	}
	if *batch.Code != 0 {
		return nil, fmt.Errorf("qq geturl api error code: %d", *batch.Code)
	}
	for _, info := range batch.Data.MidURLInfo {
		if info.Result == 0 && info.Filename != "" && strings.TrimSpace(info.Purl) != "" {
			purls[info.Filename] = info.Purl
		}
	}
	return purls, nil
}

// GetDownloadURLWithQuality 返回指定音质档位的地址。音质为空或为 auto 时
// 走兼容逻辑，选择当前账号能拿到的最佳地址。
func (q *QQ) GetDownloadURLWithQuality(s *model.Song, quality string) (string, error) {
	if s == nil {
		return "", errors.New("song is nil")
	}
	if s.Source != "qq" {
		return "", errors.New("source mismatch")
	}

	songMID := s.ID
	if s.Extra != nil && strings.TrimSpace(s.Extra["songmid"]) != "" {
		songMID = s.Extra["songmid"]
	}
	if strings.TrimSpace(songMID) == "" {
		return "", errors.New("qq song id is empty")
	}

	normalized, ok := model.NormalizeAudioQuality(quality)
	if !ok {
		return "", fmt.Errorf("unsupported qq audio quality: %s", quality)
	}

	candidates := qqQualityCandidates
	if normalized != model.AudioQualityAuto {
		candidate, exists := qualityCandidateFor(string(normalized))
		if !exists {
			return "", fmt.Errorf("unsupported qq audio quality: %s", quality)
		}
		candidates = []qualityCandidate{candidate}
	}

	resp, err := q.fetchQuality([]string{songMID}, candidates, false)
	if err != nil {
		return "", err
	}
	purls, err := resp.urls()
	if err != nil {
		return "", err
	}
	for _, candidate := range candidates {
		if purl := purls[qualityFilename(songMID, candidate)]; purl != "" {
			return "https://ws.stream.qqmusic.qq.com/" + purl, nil
		}
	}
	if normalized == model.AudioQualityAuto {
		return "", errors.New("no valid download url found or vip required")
	}
	return "", fmt.Errorf("qq audio quality %s is unavailable for this song or account", normalized)
}
