package qq

import (
	"errors"
	"net/url"
	"regexp"

	"github.com/guohuiyuan/music-lib/model"
)

func Search(keyword string) ([]model.Song, error) { return defaultQQ.Search(keyword) }

func Parse(link string) (*model.Song, error) { return defaultQQ.Parse(link) }

// Search 搜索歌曲。
func (q *QQ) Search(keyword string) ([]model.Song, error) {
	return q.searchMusicuSongs(keyword)
}

// Parse 解析歌曲链接，并在可能时补充下载信息。
func (q *QQ) Parse(link string) (*model.Song, error) {
	var songMID string

	// 尝试 songDetail/xxx 格式
	re := regexp.MustCompile(`songDetail/(\w+)`)
	if matches := re.FindStringSubmatch(link); len(matches) >= 2 {
		songMID = matches[1]
	}

	// 尝试 playsong.html?songid=xxx 或 songid 查询参数
	if songMID == "" {
		if u, err := url.Parse(link); err == nil {
			if id := u.Query().Get("songid"); id != "" {
				// 纯数字 songid —— 按 ID 获取详情
				song, err := q.fetchSongDetailByID(id)
				if err != nil {
					return nil, err
				}
				if downloadURL, dlErr := q.GetDownloadURL(song); dlErr == nil {
					song.URL = downloadURL
				}
				return song, nil
			}
			if mid := u.Query().Get("songmid"); mid != "" {
				songMID = mid
			}
		}
	}

	if songMID == "" {
		return nil, errors.New("invalid qq music link")
	}

	song, err := q.fetchSongDetail(songMID)
	if err != nil {
		return nil, err
	}

	downloadURL, err := q.GetDownloadURL(song)
	if err == nil {
		song.URL = downloadURL
	}

	return song, nil
}
