package qq

import (
	"bytes"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/guohuiyuan/music-lib/model"
	"github.com/guohuiyuan/music-lib/utils"
)

const (
	qqMusicuSearchUA      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36"
	qqMusicuSearchRetries = 2
	qqMusicuSearchDelay   = 250 * time.Millisecond
)

var qqMusicuSearchEndpoint = "https://u.y.qq.com/cgi-bin/musics.fcg"

// qqSearchSign 按 musics.fcg 的 zzc 规则对实际发送的 JSON 字节签名。
func qqSearchSign(body []byte) string {
	digest := sha1.Sum(body)
	hash := hex.EncodeToString(digest[:])
	pick := func(indices ...int) string {
		var part strings.Builder
		for _, i := range indices {
			part.WriteByte(hash[i])
		}
		return part.String()
	}

	mask := [sha1.Size]byte{89, 39, 179, 150, 218, 82, 58, 252, 177, 52, 186, 123, 120, 64, 242, 133, 143, 161, 121, 179}
	for i, b := range mask {
		digest[i] ^= b
	}
	middle := base64.RawStdEncoding.EncodeToString(digest[:])
	middle = strings.NewReplacer("+", "", "/", "").Replace(middle)
	return "zzc" + pick(23, 14, 6, 36, 16, 7, 19) + strings.ToLower(middle) + pick(16, 1, 32, 12, 19, 27, 8, 5)
}

type qqMusicuSearchSong struct {
	qqReleaseFields
	ID       int64  `json:"id"`
	MID      string `json:"mid"`
	Name     string `json:"name"`
	Title    string `json:"title"`
	Interval int    `json:"interval"`
	Singer   []struct {
		Name string `json:"name"`
	} `json:"singer"`
	Album struct {
		ID         int64  `json:"id"`
		MID        string `json:"mid"`
		Name       string `json:"name"`
		TimePublic string `json:"time_public"`
	} `json:"album"`
	File struct {
		Size128MP3 int64 `json:"size_128mp3"`
		Size320MP3 int64 `json:"size_320mp3"`
		SizeFlac   int64 `json:"size_flac"`
	} `json:"file"`
	Pay struct {
		PayPlay int `json:"pay_play"`
	} `json:"pay"`
}

type qqMusicuSearchAlbum struct {
	AlbumID    int64  `json:"albumID"`
	AlbumMID   string `json:"albumMID"`
	AlbumName  string `json:"albumName"`
	SingerName string `json:"singerName"`
	PublicTime string `json:"publicTime"`
	SongCount  int    `json:"song_count"`
}

func (q *QQ) searchMusicuSongs(keyword string) ([]model.Song, error) {
	isVip, _ := q.IsVipAccount()
	var lastErr error
	for attempt := 0; attempt < qqMusicuSearchRetries; attempt++ {
		if attempt > 0 {
			time.Sleep(qqMusicuSearchDelay)
		}
		data, err := q.requestMusicuSearch(keyword, 0)
		if err != nil {
			lastErr = err
			continue
		}
		songs, err := parseQQMusicuSongs(data, isVip)
		if err != nil {
			lastErr = err
			continue
		}
		if len(songs) > 0 {
			return songs, nil
		}
		lastErr = errors.New("no qq songs found")
	}
	if lastErr != nil && !strings.Contains(lastErr.Error(), "no qq songs found") {
		return nil, lastErr
	}
	return nil, nil
}

func (q *QQ) searchMusicuAlbums(keyword string) ([]model.Playlist, error) {
	var lastErr error
	for attempt := 0; attempt < qqMusicuSearchRetries; attempt++ {
		if attempt > 0 {
			time.Sleep(qqMusicuSearchDelay)
		}
		data, err := q.requestMusicuSearch(keyword, 2)
		if err != nil {
			lastErr = err
			continue
		}
		albums, err := parseQQMusicuAlbums(data)
		if err != nil {
			lastErr = err
			continue
		}
		if len(albums) > 0 {
			return albums, nil
		}
		lastErr = errors.New("no albums found")
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, errors.New("no albums found")
}

func (q *QQ) requestMusicuSearch(keyword string, searchType int) (json.RawMessage, error) {
	// 桌面端的搜索 ID 由 32 位十六进制串和 5 位数字组成，每次重试也要重新签名。
	searchID := strings.ToUpper(strings.ReplaceAll(qqUUID(), "-", "")) + fmt.Sprintf("%05d", time.Now().UnixMilli()%100000)
	payload := map[string]interface{}{
		"comm": map[string]interface{}{
			"ct":  "19",
			"cv":  "1859",
			"uin": "0",
		},
		"req_1": map[string]interface{}{
			"module": "music.search.SearchCgiService",
			"method": "DoSearchForQQMusicDesktop",
			"param": map[string]interface{}{
				"grp":          1,
				"num_per_page": 20,
				"page_num":     1,
				"query":        keyword,
				"remoteplace":  "txt.newclient.top",
				"searchid":     searchID,
				"search_type":  searchType,
			},
		},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	// 未签名的 musicu.fcg 搜索可能返回 2001，歌曲和专辑统一使用签名请求。
	apiURL := qqMusicuSearchEndpoint + "?sign=" + qqSearchSign(raw)
	body, err := utils.Post(apiURL, bytes.NewReader(raw),
		utils.WithHeader("Content-Type", "application/json"),
		utils.WithHeader("User-Agent", qqMusicuSearchUA),
		utils.WithHeader("Referer", "https://y.qq.com/"),
		utils.WithHeader("Accept", "application/json, text/plain, */*"),
		utils.WithHeader("Cookie", q.cookie),
	)
	if err != nil {
		return nil, fmt.Errorf("qq musicu search request failed: %w", err)
	}

	var envelope struct {
		Code   int             `json:"code"`
		Req1   json.RawMessage `json:"req_1"`
		Req    json.RawMessage `json:"req"`
		Module json.RawMessage `json:"music.search.SearchCgiService"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, fmt.Errorf("qq musicu search json parse error: %w", err)
	}
	if envelope.Code != 0 {
		return nil, fmt.Errorf("qq musicu search error code: %d", envelope.Code)
	}

	moduleRaw := firstRawMessage(envelope.Req1, envelope.Req, envelope.Module)
	if len(moduleRaw) == 0 {
		return nil, errors.New("qq musicu search response missing request data")
	}
	var module struct {
		Code int             `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(moduleRaw, &module); err != nil {
		return nil, fmt.Errorf("qq musicu search response parse error: %w", err)
	}
	if module.Code != 0 {
		return nil, fmt.Errorf("qq musicu search API error code: %d", module.Code)
	}
	if len(module.Data) == 0 {
		return nil, errors.New("qq musicu search response missing data")
	}
	return module.Data, nil
}

func parseQQMusicuSongs(data json.RawMessage, isVip bool) ([]model.Song, error) {
	var resp struct {
		Body struct {
			Song struct {
				List json.RawMessage `json:"list"`
			} `json:"song"`
		} `json:"body"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("qq musicu song list parse error: %w", err)
	}
	items, err := decodeQQMusicuList[qqMusicuSearchSong](resp.Body.Song.List)
	if err != nil {
		return nil, err
	}

	songs := make([]model.Song, 0, len(items))
	for _, item := range items {
		mid := strings.TrimSpace(item.MID)
		if mid == "" || (!isVip && item.Pay.PayPlay == 1) {
			continue
		}
		name := strings.TrimSpace(item.Name)
		if name == "" {
			name = strings.TrimSpace(item.Title)
		}
		if name == "" {
			continue
		}

		artistNames := make([]string, 0, len(item.Singer))
		for _, singer := range item.Singer {
			if value := strings.TrimSpace(singer.Name); value != "" {
				artistNames = append(artistNames, value)
			}
		}

		fileSize := item.File.Size128MP3
		bitrate := 128
		if item.File.SizeFlac > 0 {
			fileSize = item.File.SizeFlac
			if item.Interval > 0 {
				bitrate = int(fileSize * 8 / 1000 / int64(item.Interval))
			} else {
				bitrate = 800
			}
		} else if item.File.Size320MP3 > 0 {
			fileSize = item.File.Size320MP3
			bitrate = 320
		}

		albumMID := strings.TrimSpace(item.Album.MID)
		var coverURL string
		if albumMID != "" {
			coverURL = fmt.Sprintf("https://y.gtimg.cn/music/photo_new/T002R300x300M000%s.jpg", albumMID)
		}
		extra := map[string]string{
			"songmid": mid,
			"song_id": strconv.FormatInt(item.ID, 10),
		}
		if date := item.date(item.Album.TimePublic); date != "" {
			extra["publish_time"] = date
		}
		if albumMID != "" {
			extra["album_mid"] = albumMID
		}

		songs = append(songs, model.Song{
			Source:   "qq",
			ID:       mid,
			Name:     name,
			Artist:   strings.Join(artistNames, "、"),
			Album:    strings.TrimSpace(item.Album.Name),
			AlbumID:  albumMID,
			Duration: item.Interval,
			Size:     fileSize,
			Bitrate:  bitrate,
			Cover:    coverURL,
			Link:     fmt.Sprintf("https://y.qq.com/n/ryqq/songDetail/%s", mid),
			IsVIP:    item.Pay.PayPlay == 1,
			Extra:    extra,
		})
	}
	return songs, nil
}

func parseQQMusicuAlbums(data json.RawMessage) ([]model.Playlist, error) {
	var resp struct {
		Body struct {
			Album struct {
				List json.RawMessage `json:"list"`
			} `json:"album"`
		} `json:"body"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("qq musicu album list parse error: %w", err)
	}
	items, err := decodeQQMusicuList[qqMusicuSearchAlbum](resp.Body.Album.List)
	if err != nil {
		return nil, err
	}

	albums := make([]model.Playlist, 0, len(items))
	for _, item := range items {
		mid := strings.TrimSpace(item.AlbumMID)
		name := strings.TrimSpace(item.AlbumName)
		if mid == "" || name == "" {
			continue
		}
		albums = append(albums, model.Playlist{
			Source:     "qq",
			ID:         mid,
			Name:       name,
			Cover:      fmt.Sprintf("https://y.gtimg.cn/music/photo_new/T002R300x300M000%s.jpg", mid),
			TrackCount: item.SongCount,
			Creator:    strings.TrimSpace(item.SingerName),
			Link:       fmt.Sprintf("https://y.qq.com/n/ryqq/albumDetail/%s", mid),
			Extra: map[string]string{
				"type":         "album",
				"album_id":     strconv.FormatInt(item.AlbumID, 10),
				"album_mid":    mid,
				"publish_time": strings.TrimSpace(item.PublicTime),
			},
		})
	}
	return albums, nil
}

func decodeQQMusicuList[T any](raw json.RawMessage) ([]T, error) {
	text := strings.TrimSpace(string(raw))
	if text == "" || text == "null" || strings.HasPrefix(text, `"`) {
		return nil, nil
	}
	var items []T
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("qq musicu list parse error: %w", err)
	}
	return items, nil
}

func firstRawMessage(values ...json.RawMessage) json.RawMessage {
	for _, value := range values {
		text := strings.TrimSpace(string(value))
		if text != "" && text != "null" {
			return value
		}
	}
	return nil
}
