package kugou

import (
	"fmt"
	"slices"

	"github.com/guohuiyuan/music-lib/model"
)

const playlistPageSize = 300

type playlistPage struct {
	songs      []model.Song
	raw, total int
}

// Count API rows before filtering unusable entries. Keep playlist order and
// repeated tracks, but don't loop indefinitely if the server ignores pagination.
func loadPlaylistPages(pl *model.Playlist, fetch func(int) (playlistPage, error)) (*model.Playlist, []model.Song, error) {
	var songs, previous []model.Song
	var seen, total int
	for page := 1; page <= 1000; page++ {
		batch, err := fetch(page)
		if err != nil {
			return nil, nil, fmt.Errorf("kugou playlist page %d: %w", page, err)
		}
		if batch.total > 0 {
			total = batch.total
		}
		if batch.raw == 0 && seen < total {
			return nil, nil, fmt.Errorf("kugou playlist ended at %d of %d", seen, total)
		}
		if len(batch.songs) > 0 && slices.EqualFunc(previous, batch.songs, func(a, b model.Song) bool { return a.ID == b.ID }) {
			return nil, nil, fmt.Errorf("kugou playlist repeated page %d", page)
		}
		previous = batch.songs
		songs = append(songs, batch.songs...)
		seen += batch.raw
		if (total > 0 && seen >= total) || (total == 0 && batch.raw < playlistPageSize) {
			pl.TrackCount = max(total, seen)
			return pl, songs, nil
		}
	}
	return nil, nil, fmt.Errorf("kugou playlist exceeded page limit")
}
