package platforms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

const douyinUA = "Mozilla/5.0 (Windows NT 10.0; WOW64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/116.0.5845.97 Safari/537.36 Core/1.116.567.400 QQBrowser/19.7.6764.400"

type douyinImage struct {
	URLs []string `json:"url_list"`
}

func (v douyinImage) first() string {
	if len(v.URLs) > 0 {
		return v.URLs[0]
	}
	return ""
}

type douyinRoom struct {
	ID     string      `json:"id_str"`
	Title  string      `json:"title"`
	Status int         `json:"status"`
	Cover  douyinImage `json:"cover"`
	Owner  struct {
		Nick  string `json:"nickname"`
		WebID string `json:"web_rid"`
	} `json:"owner"`
	Stream struct {
		FLV  map[string]string `json:"flv_pull_url"`
		HLS  map[string]string `json:"hls_pull_url_map"`
		Core struct {
			Pull struct {
				Data    string `json:"stream_data"`
				Options struct {
					Qualities []struct {
						Name  string `json:"name"`
						Key   string `json:"sdk_key"`
						Level int    `json:"level"`
					} `json:"qualities"`
				} `json:"options"`
			} `json:"pull_data"`
		} `json:"live_core_sdk_data"`
	} `json:"stream_url"`
}
type douyinPageState struct {
	RoomStore struct {
		Info struct {
			Room   douyinRoom `json:"room"`
			ID     string     `json:"roomId"`
			WebID  string     `json:"web_rid"`
			Anchor struct {
				Nick string `json:"nickname"`
			} `json:"anchor"`
		} `json:"roomInfo"`
	} `json:"roomStore"`
	UserStore struct {
		Odin struct {
			ID string `json:"user_unique_id"`
		} `json:"odin"`
		User struct {
			ID string `json:"user_unique_id"`
		} `json:"user"`
	} `json:"userStore"`
}

func (r douyinRoom) room(id string) Room {
	return Room{Platform: Douyin, ID: id, Title: r.Title, Anchor: r.Owner.Nick, Cover: r.Cover.first(), Live: r.Status == 2}
}

func (c *Client) douyinCookie(ctx context.Context) (string, error) {
	saved := ""
	if c.Cookies != nil {
		var err error
		saved, err = c.Cookies.Header(Douyin, "https://live.douyin.com/")
		if err != nil {
			return "", err
		}
		if strings.Contains(saved, "ttwid=") {
			return saved, nil
		}
	}
	c.visitorMu.Lock()
	defer c.visitorMu.Unlock()
	if c.douyinVisitor == "" {
		body := `{"region":"cn","aid":1768,"needFid":false,"service":"www.ixigua.com","migrate_info":{"ticket":"","source":"node"},"cbUrlProtocol":"https","union":true}`
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://ttwid.bytedance.com/ttwid/union/register/", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", douyinUA)
		resp, err := c.HTTP.Do(req)
		if err != nil {
			return "", err
		}
		for _, cookie := range resp.Cookies() {
			if cookie.Name == "ttwid" {
				c.douyinVisitor = cookie.Name + "=" + cookie.Value
			}
		}
		resp.Body.Close()
		if c.douyinVisitor == "" {
			return "", errors.New("抖音匿名会话初始化失败")
		}
	}
	if saved != "" {
		return saved + "; " + c.douyinVisitor, nil
	}
	return c.douyinVisitor, nil
}
func isDouyinRateLimit(err error) bool {
	return err != nil && strings.Contains(err.Error(), "HTTP 444")
}

func (c *Client) douyinEnter(ctx context.Context, id, cookie string) (douyinPageState, error) {
	var state douyinPageState
	q := url.Values{
		"aid":              {"6383"},
		"app_name":         {"douyin_web"},
		"live_id":          {"1"},
		"device_platform":  {"web"},
		"language":         {"zh-CN"},
		"enter_from":       {"web_live"},
		"cookie_enabled":   {"true"},
		"screen_width":     {"1920"},
		"screen_height":    {"1080"},
		"browser_language": {"zh-CN"},
		"browser_platform": {"Win32"},
		"browser_name":     {"Chrome"},
		"browser_version":  {"125.0.0.0"},
		"web_rid":          {id},
	}
	data, err := c.page(ctx, "https://live.douyin.com/webcast/room/web/enter/?"+q.Encode(), "https://live.douyin.com/"+url.PathEscape(id), douyinUA, cookie)
	if err != nil {
		if isDouyinRateLimit(err) {
			return state, errors.New("抖音访问受限（HTTP 444），请稍后重试或在账号设置中登录")
		}
		return state, err
	}
	var resp struct {
		Code int `json:"status_code"`
		Data struct {
			EnterRoomID string       `json:"enter_room_id"`
			Rooms       []douyinRoom `json:"data"`
			User        struct {
				Nick string `json:"nickname"`
			} `json:"user"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &resp) != nil {
		return state, errors.New("抖音房间接口返回了不可解析的数据")
	}
	if resp.Code == 444 {
		return state, errors.New("抖音访问受限（code 444），请稍后重试或在账号设置中登录")
	}
	if resp.Code != 0 {
		return state, fmt.Errorf("抖音房间接口访问受限（code %d），请稍后重试", resp.Code)
	}
	if len(resp.Data.Rooms) == 0 {
		return state, errors.New("未找到抖音直播间")
	}
	room := resp.Data.Rooms[0]
	roomID := room.ID
	if roomID == "" {
		roomID = resp.Data.EnterRoomID
	}
	if roomID == "" {
		return state, errors.New("未找到抖音直播间")
	}
	if room.Owner.Nick == "" {
		room.Owner.Nick = resp.Data.User.Nick
	}
	state.RoomStore.Info.ID = roomID
	state.RoomStore.Info.WebID = id
	state.RoomStore.Info.Room = room
	state.RoomStore.Info.Anchor.Nick = resp.Data.User.Nick
	return state, nil
}

func (c *Client) douyinPage(ctx context.Context, id string) (douyinPageState, string, error) {
	var state douyinPageState
	cookie, err := c.douyinCookie(ctx)
	if err != nil {
		return state, "", err
	}
	html, err := c.page(ctx, "https://live.douyin.com/"+url.PathEscape(id), "https://live.douyin.com/", douyinUA, cookie)
	if err != nil {
		if isDouyinRateLimit(err) {
			return state, "", errors.New("抖音访问受限（HTTP 444），请稍后重试或在账号设置中登录")
		}
		if fallback, ferr := c.douyinEnter(ctx, id, cookie); ferr == nil {
			return fallback, cookie, nil
		}
		return state, "", err
	}
	if err = flightValue(html, "state", &state); err != nil || state.RoomStore.Info.ID == "" {
		if fallback, ferr := c.douyinEnter(ctx, id, cookie); ferr == nil {
			return fallback, cookie, nil
		}
		if err != nil {
			return state, "", fmt.Errorf("抖音房间资料不可用，请稍后重试")
		}
		return state, "", fmt.Errorf("未找到抖音直播间")
	}
	if state.RoomStore.Info.Room.Owner.Nick == "" {
		state.RoomStore.Info.Room.Owner.Nick = state.RoomStore.Info.Anchor.Nick
	}
	return state, cookie, nil
}
func (c *Client) douyin(ctx context.Context, id string, quality int, route ...string) (*Stream, error) {
	state, _, err := c.douyinPage(ctx, id)
	if err != nil {
		return nil, err
	}
	r := state.RoomStore.Info.Room
	if r.Status != 2 {
		return nil, errors.New("直播间未开播")
	}
	s := &Stream{Room: r.room(id)}
	type entry struct {
		Quality
		FLV, HLS             string
		BackupFLV, BackupHLS string
	}
	var entries []entry
	var core struct {
		Data map[string]struct {
			Main struct {
				FLV string `json:"flv"`
				HLS string `json:"hls"`
			} `json:"main"`
			Backup struct {
				FLV string `json:"flv"`
				HLS string `json:"hls"`
			} `json:"backup"`
		} `json:"data"`
	}
	if json.Unmarshal([]byte(r.Stream.Core.Pull.Data), &core) == nil {
		for _, q := range r.Stream.Core.Pull.Options.Qualities {
			line := core.Data[q.Key]
			flv, hls := line.Main.FLV, line.Main.HLS
			backupFLV, backupHLS := line.Backup.FLV, line.Backup.HLS
			if flv == "" {
				flv, backupFLV = backupFLV, ""
			}
			if hls == "" {
				hls, backupHLS = backupHLS, ""
			}
			if flv != "" || hls != "" {
				entries = append(entries, entry{Quality: Quality{q.Level, q.Name}, FLV: flv, HLS: hls, BackupFLV: backupFLV, BackupHLS: backupHLS})
			}
		}
	}
	if len(entries) == 0 {
		for i, key := range []string{"SD2", "SD1", "HD1", "FULL_HD1"} {
			if r.Stream.FLV[key] != "" || r.Stream.HLS[key] != "" {
				entries = append(entries, entry{Quality: Quality{i + 1, []string{"标清", "高清", "超清", "原画"}[i]}, FLV: r.Stream.FLV[key], HLS: r.Stream.HLS[key]})
			}
		}
	}
	if len(entries) == 0 {
		return nil, errors.New("抖音未返回可播放画面")
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].ID > entries[j].ID })
	selected := entries[0]
	for _, entry := range entries {
		s.Qualities = append(s.Qualities, entry.Quality)
		if entry.ID == quality {
			selected = entry
		}
	}
	s.QualityID = selected.ID
	headers := map[string]string{"User-Agent": douyinUA, "Referer": "https://live.douyin.com/"}
	seenURLs := map[string]bool{}
	for _, line := range []struct{ ID, Name, URL, Format string }{
		{"flv", "FLV", selected.FLV, "FLV"},
		{"hls", "HLS", selected.HLS, "HLS"},
		{"flv-backup", "FLV 备用", selected.BackupFLV, "FLV"},
		{"hls-backup", "HLS 备用", selected.BackupHLS, "HLS"},
	} {
		if line.URL != "" && !seenURLs[line.URL] {
			seenURLs[line.URL] = true
			s.Sources = append(s.Sources, Source{ID: line.ID, Name: line.Name, Format: line.Format, URL: line.URL, Headers: headers})
		}
	}
	if len(route) == 0 || !s.SelectSource(route[0]) {
		s.SelectSource(s.Sources[0].ID)
	}
	return s, nil
}
func (c *Client) douyinCatalog(ctx context.Context, page int) (Catalog, error) {
	cookie, err := c.douyinCookie(ctx)
	if err != nil {
		return Catalog{}, err
	}
	q := url.Values{"aid": {"6383"}, "app_name": {"douyin_web"}, "need_map": {"1"}, "is_draw": {"1"}, "inner_from_drawer": {"0"}, "enter_source": {"web_homepage_hot_web_live_card"}, "source_key": {"web_homepage_hot_web_live_card"}}
	data, err := c.page(ctx, "https://live.douyin.com/webcast/feed/?"+q.Encode(), "https://live.douyin.com/", douyinUA, cookie)
	if err != nil {
		if isDouyinRateLimit(err) {
			return Catalog{}, errors.New("抖音访问受限（HTTP 444），请稍后重试或在账号设置中登录")
		}
		return Catalog{}, err
	}
	var response struct {
		Extra struct {
			HasMore bool `json:"has_more"`
		} `json:"extra"`
		Data []struct {
			WebID string     `json:"web_rid"`
			Room  douyinRoom `json:"data"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &response) != nil {
		return Catalog{}, errors.New("抖音推荐暂时不可用")
	}
	out := Catalog{}
	for _, item := range response.Data {
		id := item.WebID
		if id == "" {
			id = item.Room.Owner.WebID
		}
		if id != "" && (item.Room.Status == 0 || item.Room.Status == 2) {
			// 推荐接口的在播房间 status 可能为 0，房间页才返回 2。
			r := item.Room.room(id)
			r.Live = true
			out.Rooms = append(out.Rooms, r)
		}
	}
	out.HasMore = response.Extra.HasMore && len(out.Rooms) > 0
	return out, nil
}
