//go:build darwin || windows

package app

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/transfer"
	"golang.org/x/net/html"
	"live-mygo/internal/platforms"
)

//go:embed follow_page.js
var followPageScript string

//go:embed follow_capture.js
var followCaptureScript string

const maxImportRooms = 1000
const maxFollowHTMLBytes = 16 << 20
const followScrollScript = `(function(){
  const el = document.scrollingElement || document.documentElement || document.body;
  window.scrollBy(0, Math.max(320, Math.round(window.innerHeight * 0.85)));
  const bottom = window.innerHeight + window.scrollY >= (el ? el.scrollHeight : 0) - 4;
  return JSON.stringify({atBottom: bottom});
})()`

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
	case "directory", "myfollow", "follow", "login", "user", "topic", "video", "category", "g", "mall", "download", "search",
		"rank", "recommend", "center", "activity", "subscribe", "home", "room", "match", "program":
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

func placeholderAnchor(r platforms.Room) bool {
	return r.Anchor == "" || r.Anchor == r.Platform.Name()+" "+r.ID
}

func cleanLinkName(name string) string {
	name = strings.Join(strings.FieldsFunc(name, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if utf8.RuneCountInString(name) > 80 {
		runes := []rune(name)
		name = string(runes[:80])
	}
	return name
}

// followRead 是一次「读取本页」的结果与诊断计数。
type followRead struct {
	Rooms    []platforms.Room
	Captured int
	Cards    int
	Skipped  int
}

type followPageRow struct {
	ID, Anchor string
}

// followReadRows 把页面脚本返回的原始行清洗成可导入房间，同时保留诊断计数；允许空结果。
func followReadRows(p platforms.Platform, rows []followPageRow, captured, cards, skipped int) followRead {
	if skipped < 0 {
		skipped = 0
	}
	if captured < 0 {
		captured = 0
	}
	if cards < 0 {
		cards = 0
	}
	totalSkipped := skipped
	var rooms []platforms.Room
	for _, r := range rows {
		if validFollowID(p, r.ID) && len(r.Anchor) <= 320 {
			rooms = append(rooms, importRoom(p, r.ID, r.Anchor))
		} else {
			totalSkipped++
		}
	}
	out := followRead{Captured: min(captured, maxImportRooms), Cards: min(cards, maxImportRooms), Skipped: totalSkipped}
	if len(rooms) > 0 {
		out.Rooms = mergeSearchRooms(nil, rooms)
	}
	return out
}

func followPageResult(p platforms.Platform, value any) (followRead, error) {
	raw, _ := value.(string)
	if raw == "" {
		return followRead{}, errors.New("登录后请打开直播关注页再读取")
	}
	var page struct {
		Platform platforms.Platform
		Rows     []followPageRow
		Captured int
		Cards    int
		Skipped  int
	}
	if len(raw) > 1024*1024 || json.Unmarshal([]byte(raw), &page) != nil || page.Platform != p || followURL(p) == "" || len(page.Rows) > maxImportRooms {
		return followRead{}, errors.New("无法识别当前关注页")
	}
	if page.Captured < 0 {
		page.Captured = 0
	}
	if page.Cards < 0 {
		page.Cards = 0
	}
	if page.Skipped < 0 {
		page.Skipped = 0
	}
	out := followReadRows(p, page.Rows, page.Captured, page.Cards, page.Skipped)
	if len(out.Rooms) == 0 {
		if out.Skipped > 0 {
			return out, errors.New("当前页面没有可导入的直播间，已跳过无法识别的条目")
		}
		if out.Captured == 0 && out.Cards == 0 {
			return out, errors.New("未识别到关注页内容，请确认已登录并等待页面加载完成")
		}
		return out, errors.New("未找到直播间，请确认已登录并等待关注列表加载")
	}
	return out, nil
}

func followPageRooms(p platforms.Platform, value any) ([]platforms.Room, error) {
	read, err := followPageResult(p, value)
	return read.Rooms, err
}

var roomURLPattern = regexp.MustCompile(`(?i)https?://[^\s<>"'，。；、（）【】《》“”‘’,;]+`)

// followCollector 汇总所有来源（剪贴板、HTML、拖入文件）的房间，按平台+房间号去重并补全占位名。
type followCollector struct {
	rooms []platforms.Room
	index map[string]int
}

func newFollowCollector() *followCollector {
	return &followCollector{index: map[string]int{}}
}

func (c *followCollector) addLink(link, name string) {
	if len(c.rooms) >= maxImportRooms {
		return
	}
	link = strings.TrimRight(strings.TrimSpace(link), ".!?)]}")
	if strings.HasPrefix(link, "//") {
		link = "https:" + link
	}
	u, err := url.Parse(link)
	if err != nil || u.Port() != "" || u.User != nil {
		return
	}
	room, ok := liveRoomFromLink(link)
	if !ok || !validFollowID(room.Platform, room.ID) {
		return
	}
	if room.Platform == platforms.Douyu || room.Platform == platforms.Huya {
		host, domain := strings.ToLower(u.Hostname()), room.Platform.Domain()
		if host != domain && host != "www."+domain && host != "m."+domain {
			return
		}
	}
	name = cleanLinkName(name)
	key := roomKey(room)
	if i, exists := c.index[key]; exists {
		if placeholderAnchor(c.rooms[i]) && name != "" {
			c.rooms[i].Anchor = name
		}
		return
	}
	c.index[key] = len(c.rooms)
	c.rooms = append(c.rooms, importRoom(room.Platform, room.ID, name))
}

var htmlFollowBases = []*url.URL{
	{Scheme: "https", Host: "www.douyu.com", Path: "/directory/myFollow"},
	{Scheme: "https", Host: "link.bilibili.com", Path: "/p/center/index"},
}

// htmlAnchorRooms 解析保存下来的整页 HTML（或富文本 HTML），提取 <a> 的 href 与紧邻文本里的主播名。
// 相对链接依次按斗鱼、B站关注页地址补全，最终只接受能被直播间解析规则认可的链接。
func htmlAnchorRooms(raw []byte, c *followCollector) {
	z := html.NewTokenizer(bytes.NewReader(raw))
	var href, text strings.Builder
	inAnchor, hasHref := false, false
	flush := func() {
		if !hasHref || len(c.rooms) >= maxImportRooms {
			return
		}
		link := strings.TrimSpace(href.String())
		name := text.String()
		if link == "" {
			return
		}
		if !strings.HasPrefix(link, "http://") && !strings.HasPrefix(link, "https://") && !strings.HasPrefix(link, "//") {
			for _, base := range htmlFollowBases {
				ref, err := url.Parse(link)
				if err != nil {
					continue
				}
				resolved := base.ResolveReference(ref).String()
				if _, ok := liveRoomFromLink(resolved); ok {
					c.addLink(resolved, name)
					return
				}
			}
			return
		}
		c.addLink(link, name)
	}
	for len(c.rooms) < maxImportRooms {
		token := z.Next()
		if token == html.ErrorToken {
			break
		}
		switch token {
		case html.StartTagToken:
			tag, more := z.TagName()
			if !bytes.Equal(tag, []byte("a")) {
				continue
			}
			href.Reset()
			text.Reset()
			inAnchor, hasHref = true, false
			for more {
				key, val, next := z.TagAttr()
				more = next
				if bytes.EqualFold(key, []byte("href")) {
					href.Write(val)
					hasHref = true
				}
			}
		case html.TextToken:
			if inAnchor {
				text.Write(z.Text())
			}
		case html.EndTagToken:
			tag, _ := z.TagName()
			if inAnchor && bytes.Equal(tag, []byte("a")) {
				inAnchor = false
				flush()
			}
		}
	}
}

func isNameCandidate(name string) bool {
	if name == "" || strings.Contains(name, "://") || strings.Contains(strings.ToLower(name), "http") {
		return false
	}
	count := utf8.RuneCountInString(name)
	return count >= 1 && count <= 40
}

// textLinkRooms 从混杂文本里提取直播间链接；一行只有一个链接时把该行其余文字当作主播名候选。
func textLinkRooms(raw string, c *followCollector) {
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		links := roomURLPattern.FindAllString(trimmed, maxImportRooms)
		if len(links) == 1 {
			name := strings.TrimSpace(strings.Replace(trimmed, links[0], "", 1))
			name = strings.Trim(name, " \t-:：|/·,，。;；()（）[]【】")
			if !isNameCandidate(name) {
				name = ""
			}
			c.addLink(links[0], name)
			continue
		}
		for _, link := range links {
			c.addLink(link, "")
		}
	}
}

// collectTransferRooms 读取剪贴板/拖入数据里的链接（URIList/HTML/Text）。
func collectTransferRooms(data transfer.Data, c *followCollector) {
	for _, item := range data.Items() {
		for _, kind := range []transfer.Format{transfer.URIList, transfer.HTML, transfer.Text} {
			raw, err := item.Read(kind)
			if err != nil || len(raw) > 4<<20 {
				continue
			}
			if kind == transfer.HTML {
				htmlAnchorRooms(raw, c)
			} else {
				textLinkRooms(string(raw), c)
			}
		}
	}
}

func clipboardRooms(data transfer.Data) []platforms.Room {
	c := newFollowCollector()
	collectTransferRooms(data, c)
	return c.rooms
}

// readFollowHTMLFile 读取用户拖入的 .html/.htm 文件，限制体积避免超大整页卡死界面。
func readFollowHTMLFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.IsDir() || info.Size() <= 0 || info.Size() > maxFollowHTMLBytes {
		return nil, errors.New("关注页文件过大或不可读取")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxFollowHTMLBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxFollowHTMLBytes {
		return nil, errors.New("关注页文件过大")
	}
	return raw, nil
}

// followFileRooms 解析拖入窗口的整页 HTML/TXT 文件，限制体积避免超大整页卡死界面。
func followFileRooms(paths []string, readFile func(string) ([]byte, error)) []platforms.Room {
	if readFile == nil {
		readFile = readFollowHTMLFile
	}
	c := newFollowCollector()
	for _, path := range paths {
		if len(c.rooms) >= maxImportRooms {
			break
		}
		ext := strings.ToLower(filepath.Ext(path))
		if ext != ".html" && ext != ".htm" && ext != ".txt" {
			continue
		}
		raw, err := readFile(path)
		if err != nil {
			continue
		}
		if ext == ".txt" {
			textLinkRooms(string(raw), c)
		} else {
			htmlAnchorRooms(raw, c)
		}
	}
	return c.rooms
}

// droppedFollowRooms 解析拖入窗口的富文本/文本里的直播间链接。
func droppedFollowRooms(data transfer.Data) []platforms.Room {
	c := newFollowCollector()
	collectTransferRooms(data, c)
	return c.rooms
}
