package qq

import (
	"errors"
	"regexp"

	"github.com/guohuiyuan/music-lib/model"
)

func SearchAlbum(keyword string) ([]model.Playlist, error) {
	return defaultQQ.SearchAlbum(keyword)
}

func GetAlbumSongs(id string) ([]model.Song, error) {
	_, songs, err := defaultQQ.fetchAlbumDetail(id)
	return songs, err
}

func ParseAlbum(link string) (*model.Playlist, []model.Song, error) {
	return defaultQQ.ParseAlbum(link)
}

// SearchAlbum 搜索专辑。
func (q *QQ) SearchAlbum(keyword string) ([]model.Playlist, error) {
	return q.searchMusicuAlbums(keyword)
}

func (q *QQ) GetAlbumSongs(id string) ([]model.Song, error) {
	_, songs, err := q.fetchAlbumDetail(id)
	return songs, err
}

func (q *QQ) ParseAlbum(link string) (*model.Playlist, []model.Song, error) {
	patterns := []*regexp.Regexp{
		regexp.MustCompile(`albumDetail/([A-Za-z0-9]+)`),
		regexp.MustCompile(`album/([A-Za-z0-9]+)`),
		regexp.MustCompile(`albummid=([A-Za-z0-9]+)`),
	}

	for _, pattern := range patterns {
		matches := pattern.FindStringSubmatch(link)
		if len(matches) >= 2 {
			return q.fetchAlbumDetail(matches[1])
		}
	}

	return nil, nil, errors.New("invalid qq album link")
}
