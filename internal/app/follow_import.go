//go:build darwin || windows

package app

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"github.com/egoist/mygo/transfer"
	"golang.org/x/net/html"
	"live-mygo/internal/platforms"
)

//go:embed follow_page.js
var followPageScript string

const maxImportRooms = 1000

func followURL(p platforms.Platform) string {
	switch p {
	case platforms.Douyu:
		return "https://www.douyu.com/directory/myFollow"
	case platforms.Bilibili:
		return "https://link.bilibili.com/p/center/index#/user-center/follow/1"
	}
	return ""
}

func validFollowID(p platforms.Platform, id string) bool {
	if strings.Contains(id, ":") || id == "" || id == "0" {
		return false
	}
	switch strings.ToLower(id) {
	case "directory", "myfollow", "follow", "login", "user", "topic", "video", "category", "g", "mall", "download", "search":
		return false
	}
	source, parsed, err := platforms.ParseRoom(p, id)
	return err == nil && source == p && parsed == id && source != platforms.FLive
}

func importRoom(p platforms.Platform, id, name string) platforms.Room {
	name = strings.Join(strings.FieldsFunc(name, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if name == "" {
		name = p.Name() + " " + id
	}
	return platforms.Room{Platform: p, ID: id, Anchor: name, Title: "直播间 " + id}
}

func followPageRooms(p platforms.Platform, value any) ([]platforms.Room, error) {
	raw, _ := value.(string)
	if raw == "" {
		return nil, errors.New("登录后请打开直播关注页再读取")
	}
	var page struct {
		Platform platforms.Platform
		Rows     []struct{ ID, Anchor string }
	}
	if len(raw) > 1024*1024 || json.Unmarshal([]byte(raw), &page) != nil || page.Platform != p || followURL(p) == "" || len(page.Rows) > maxImportRooms {
		return nil, errors.New("无法识别当前关注页")
	}
	var rooms []platforms.Room
	for _, r := range page.Rows {
		if validFollowID(p, r.ID) && len(r.Anchor) <= 320 {
			rooms = append(rooms, importRoom(p, r.ID, r.Anchor))
		}
	}
	if len(rooms) == 0 {
		return nil, errors.New("未找到直播间，请确认已登录并等待关注列表加载")
	}
	return mergeSearchRooms(nil, rooms), nil
}

var roomURLPattern = regexp.MustCompile(`(?i)https?://[^\s<>"'，。；、（）【】《》“”‘’,;]+`)

func clipboardRooms(data transfer.Data) []platforms.Room {
	var rooms []platforms.Room
	seen := map[string]bool{}
	add := func(link string) {
		if len(rooms) >= maxImportRooms {
			return
		}
		if strings.HasPrefix(link, "//") {
			link = "https:" + link
		}
		u, err := url.Parse(link)
		if err != nil || u.Port() != "" {
			return
		}
		room, ok := liveRoomFromLink(link)
		if !ok || !validFollowID(room.Platform, room.ID) || seen[roomKey(room)] {
			return
		}
		if room.Platform == platforms.Douyu || room.Platform == platforms.Huya {
			host, domain := strings.ToLower(u.Hostname()), room.Platform.Domain()
			if host != domain && host != "www."+domain && host != "m."+domain {
				return
			}
		}
		seen[roomKey(room)] = true
		rooms = append(rooms, importRoom(room.Platform, room.ID, ""))
	}
	for _, item := range data.Items() {
		for _, kind := range []transfer.Format{transfer.URIList, transfer.HTML, transfer.Text} {
			raw, err := item.Read(kind)
			if err != nil || len(raw) > 4<<20 {
				continue
			}
			if kind == transfer.HTML {
				z := html.NewTokenizer(bytes.NewReader(raw))
				for len(rooms) < maxImportRooms {
					token := z.Next()
					if token == html.ErrorToken {
						break
					}
					if token != html.StartTagToken {
						continue
					}
					tag, attr := z.TagName()
					if !bytes.Equal(tag, []byte("a")) {
						continue
					}
					for attr {
						key, val, more := z.TagAttr()
						attr = more
						if string(key) == "href" {
							add(string(val))
						}
					}
				}
			} else {
				for _, link := range roomURLPattern.FindAllString(string(raw), maxImportRooms) {
					add(strings.TrimRight(link, ".!?)]}"))
				}
			}
		}
	}
	return rooms
}
