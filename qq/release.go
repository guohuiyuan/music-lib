package qq

import (
	"strconv"
	"strings"
	"time"

	"github.com/guohuiyuan/music-lib/model"
)

// Newer endpoints use an ISO date, older playlists use Unix seconds.
type qqReleaseFields struct {
	TimePublic string `json:"time_public"`
	PubTime    any    `json:"pubtime"`
}

func releaseDate(value string) string {
	value = strings.TrimSpace(value)
	for _, layout := range []string{"2006-01-02", "2006"} {
		if d, err := time.Parse(layout, value); err == nil && d.Year() >= 1000 {
			return value
		}
	}
	return ""
}

func (f qqReleaseFields) date(fallback string) string {
	if date := releaseDate(f.TimePublic); date != "" {
		return date
	}
	var seconds int64
	switch value := f.PubTime.(type) {
	case float64:
		seconds = int64(value)
	case string:
		value = strings.TrimSpace(value)
		if date := releaseDate(value); date != "" {
			return date
		}
		seconds, _ = strconv.ParseInt(value, 10, 64)
	}
	if seconds > 0 {
		if seconds >= 1e12 {
			seconds /= 1000
		}
		if date := releaseDate(time.Unix(seconds, 0).In(time.FixedZone("CST", 8*3600)).Format("2006-01-02")); date != "" {
			return date
		}
	}
	return releaseDate(fallback)
}

// GetSongMetadata only fetches catalog information, without resolving playback.
func (q *QQ) GetSongMetadata(id string) (*model.Song, error) {
	if _, err := strconv.ParseUint(id, 10, 64); err == nil {
		return q.fetchSongDetailByID(id)
	}
	return q.fetchSongDetail(id)
}
