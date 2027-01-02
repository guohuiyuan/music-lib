package kuwo

import "testing"

func TestParseKuwoSearchSongsUsesAlbumCover(t *testing.T) {
	songs, err := parseKuwoSearchSongs([]byte(`{
		"abslist": [
			{
				"MUSICRID": "MUSIC_4890172",
				"SONGNAME": "夜空中最亮的星",
				"ARTIST": "逃跑计划",
				"ALBUM": "世界",
				"DURATION": "252",
				"MINFO": "level:ff,bitrate:2000,format:flac,size:30.64Mb;level:p,bitrate:192,format:ogg,size:6.2Mb",
				"bitSwitch": 81920,
				"hts_MVPIC": "https://img3.kuwo.cn/wmvpic/324/12/8/796845778.jpg",
				"web_albumpic_short": "120/s4s89/75/1258931703.jpg"
			},
			{
				"MUSICRID": "MUSIC_2",
				"SONGNAME": "没有专辑封面的歌",
				"ARTIST": "歌手",
				"ALBUM": "专辑",
				"DURATION": "180",
				"MINFO": "level:p,bitrate:128,format:mp3,size:2.5Mb",
				"bitSwitch": 1,
				"hts_MVPIC": "https://img3.kuwo.cn/wmvpic/324/2/8/111.jpg"
			},
			{
				"MUSICRID": "MUSIC_3",
				"SONGNAME": "下架歌曲",
				"bitSwitch": 0
			}
		]
	}`))
	if err != nil {
		t.Fatalf("parse search failed: %v", err)
	}
	if len(songs) != 2 {
		t.Fatalf("songs = %#v", songs)
	}
	first := songs[0]
	if first.ID != "4890172" || first.Name != "夜空中最亮的星" ||
		first.Artist != "逃跑计划" || first.Album != "世界" ||
		first.Duration != 252 || first.Bitrate != 2000 || first.Size <= 0 {
		t.Fatalf("song = %#v", first)
	}
	const wantCover = "http://img1.kuwo.cn/star/albumcover/500/s4s89/75/1258931703.jpg"
	if first.Cover != wantCover {
		t.Fatalf("cover = %q, want %q", first.Cover, wantCover)
	}
	if songs[1].Cover != "" {
		t.Fatalf("missing album cover must stay empty, got %q", songs[1].Cover)
	}
}
