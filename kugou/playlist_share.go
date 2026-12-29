package kugou

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/guohuiyuan/music-lib/model"
	"github.com/guohuiyuan/music-lib/utils"
)

var (
	gcidPattern       = regexp.MustCompile(`^gcid_[a-zA-Z0-9]+$`)
	collectionPattern = regexp.MustCompile(`^collection_[0-9]+_[0-9]+_[0-9]+_[0-9]+$`)
	specialPattern    = regexp.MustCompile(`^[1-9][0-9]*$`)
	songlistPayload   = regexp.MustCompile(`(?s)window\.\$output\s*=\s*({.*?})\s*;\s*</script>`)
)

func playlistIDFromLink(link string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil {
		return "", err
	}
	// Resolve only official short links. Never send account cookies or follow
	// arbitrary redirect destinations supplied by a share.
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for hop := 0; hop <= 3; hop++ {
		if u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
			break
		}
		switch strings.ToLower(u.Host) {
		case "t1.kugou.com", "t.kugou.com":
			u.Scheme = "https"
			resp, err := client.Get(u.String())
			if err != nil {
				return "", err
			}
			_ = resp.Body.Close()
			if resp.StatusCode < 300 || resp.StatusCode >= 400 {
				return "", errors.New("invalid kugou short link response")
			}
			u, err = resp.Location()
			if err != nil {
				return "", err
			}
			continue
		case "www.kugou.com", "m.kugou.com", "kugou.com", "activity.kugou.com":
			path := strings.TrimSuffix(u.Path, "/")
			if id, ok := strings.CutPrefix(path, "/songlist/"); ok && (gcidPattern.MatchString(id) || collectionPattern.MatchString(id)) {
				return id, nil
			}
			if name, ok := strings.CutPrefix(path, "/yy/special/single/"); ok {
				if id, ok := strings.CutSuffix(name, ".html"); ok && (specialPattern.MatchString(id) || collectionPattern.MatchString(id)) {
					return id, nil
				}
			}
			q := u.Query()
			for _, key := range []string{"global_specialid", "global_collection_id"} {
				if id := q.Get(key); collectionPattern.MatchString(id) || gcidPattern.MatchString(id) {
					return id, nil
				}
			}
			if id := q.Get("specialid"); specialPattern.MatchString(id) {
				return id, nil
			}
		}
		break
	}
	return "", errors.New("invalid kugou playlist link")
}

func publicParams() map[string]string {
	return map[string]string{"appid": KugouLiteAppID, "clientver": KugouLiteVer, "clienttime": strconv.FormatInt(time.Now().Unix(), 10), "userid": "0", "mid": "-", "dfid": "-", "uuid": "-"}
}

func publicCollection(id string) (*model.Playlist, []model.Song, error) {
	pl := &model.Playlist{Source: "kugou", ID: id, Link: "https://activity.kugou.com/share/v-a00a45b0/index.html?global_specialid=" + id}
	// Collection links carry only an ID, unlike mobile songlist pages.
	body := fmt.Sprintf(`{"data":[{"global_collection_id":%q}],"userid":0,"token":""}`, id)
	endpoint := buildKugouAndroidURL("https://gateway.kugou.com/v3/get_list_info", publicParams(), body)
	b, err := utils.Post(endpoint, strings.NewReader(body), utils.WithHeader("Content-Type", "application/json"), utils.WithHeader("x-router", "pubsongs.kugou.com"))
	var info struct {
		Data []struct {
			Name    string `json:"name"`
			Creator string `json:"list_create_username"`
			Pic     string `json:"pic"`
			Intro   string `json:"intro"`
		} `json:"data"`
	}
	if err == nil && json.Unmarshal(b, &info) == nil && len(info.Data) > 0 {
		item := info.Data[0]
		pl.Name, pl.Creator, pl.Description = item.Name, item.Creator, item.Intro
		pl.Cover = strings.Replace(item.Pic, "{size}", "240", 1)
	}
	return publicTracks(pl, id)
}

func publicTracks(pl *model.Playlist, id string) (*model.Playlist, []model.Song, error) {
	return loadPlaylistPages(pl, func(page int) (playlistPage, error) {
		params := publicParams()
		if specialPattern.MatchString(id) {
			params["specialid"] = id
		} else {
			params["global_collection_id"] = id
		}
		params["type"], params["mode"], params["plat"], params["area_code"] = "1", "1", "1", "1"
		params["pagesize"] = strconv.Itoa(playlistPageSize)
		params["begin_idx"] = strconv.Itoa((page - 1) * playlistPageSize)
		endpoint := buildKugouAndroidURL("https://gateway.kugou.com/pubsongs/v2/get_other_list_file_nofilt", params, "")
		body, err := utils.Get(endpoint)
		if err != nil {
			return playlistPage{}, err
		}
		return parseCloudPage(body, "")
	})
}

// Known v3 share IDs carry base-35 owner and list numbers separated by z.
// Only accept a candidate matching the owner reported by the mobile page.
var v3Share = regexp.MustCompile(`^gcid_3z([0-9a-y]+)z([0-9a-y]+)z0[0-9a-y]{2}$`)

func collectionFromGCID(id, owner string) string {
	parts := v3Share.FindStringSubmatch(id)
	if parts == nil || !specialPattern.MatchString(owner) {
		return ""
	}
	uid, err := strconv.ParseUint(parts[1], 35, 63)
	if err != nil || strconv.FormatUint(uid, 10) != owner {
		return ""
	}
	list, err := strconv.ParseUint(parts[2], 35, 63)
	if err != nil || list == 0 {
		return ""
	}
	return fmt.Sprintf("collection_3_%d_%d_0", uid, list)
}

func (k *Kugou) fetchSonglistDetail(id string) (*model.Playlist, []model.Song, error) {
	endpoint := "https://m.kugou.com/songlist/" + id + "/"
	b, err := utils.Get(endpoint, utils.WithHeader("User-Agent", MobileUserAgent), utils.WithHeader("Referer", MobileReferer))
	if err != nil {
		return nil, nil, err
	}
	match := songlistPayload.FindSubmatch(b)
	if match == nil {
		return nil, nil, errors.New("kugou songlist payload not found")
	}
	var doc struct {
		Collection string `json:"global_collection_id"`
		Info       struct {
			List struct {
				Name       string `json:"name"`
				Pic        string `json:"pic"`
				Intro      string `json:"intro"`
				Creator    string `json:"list_create_username"`
				Owner      any    `json:"list_create_userid"`
				Count      int    `json:"count"`
				Heat       int    `json:"heat"`
				Collection string `json:"global_collection_id"`
				Special    any    `json:"specialid"`
			} `json:"listinfo"`
			Songs []cloudSong `json:"songs"`
		} `json:"info"`
	}
	if err := json.Unmarshal(match[1], &doc); err != nil {
		return nil, nil, err
	}
	info := doc.Info.List
	pl := &model.Playlist{
		Source: "kugou", ID: id, Name: info.Name, Link: endpoint,
		Cover:      strings.Replace(info.Pic, "{size}", "240", 1),
		TrackCount: info.Count, PlayCount: info.Heat,
		Creator: info.Creator, Description: info.Intro,
	}
	preview := cloudSongs(doc.Info.Songs, "")
	for _, cid := range []string{doc.Collection, info.Collection} {
		if collectionPattern.MatchString(cid) {
			return publicTracks(pl, cid)
		}
	}
	if special := formatKugouNumericString(info.Special); specialPattern.MatchString(special) {
		return publicTracks(pl, special)
	}
	if cid := collectionFromGCID(id, formatKugouNumericString(info.Owner)); cid != "" && len(preview) > 0 {
		full, songs, err := publicTracks(pl, cid)
		if err != nil {
			return nil, nil, err
		}
		ids := make(map[string]bool, len(songs))
		for _, song := range songs {
			ids[strings.ToUpper(song.ID)] = true
		}
		for _, s := range preview {
			if !ids[strings.ToUpper(s.ID)] {
				return nil, nil, errors.New("kugou playlist does not match share preview")
			}
		}
		return full, songs, nil
	}
	if info.Count > len(doc.Info.Songs) {
		return nil, nil, fmt.Errorf("incomplete kugou share preview: %d of %d", len(doc.Info.Songs), info.Count)
	}
	pl.TrackCount = max(pl.TrackCount, len(preview))
	return pl, preview, nil
}
