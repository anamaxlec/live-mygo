//go:build darwin || windows

package app

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dop251/goja"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"live-mygo/internal/library"
	"live-mygo/internal/platforms"
)

func TestFollowPageReadsOnlyRoomIdentities(t *testing.T) {
	const fixture = `
 function card(href,roomId,name,kind) {
 return {__vue__:{$props:{roomId,uid:98765}},
 closest(s){return s===".Recommend-layoutContainer" && kind==="recommend"},
 matches(){return false},
 querySelectorAll(){return [{href:"https://space.bilibili.com/98765"},{href}]},
 querySelector(s){
 if(s.includes("-groupEdit")) return kind!=="other";
 return {textContent:name};
 }};
 }
 const document={
 querySelector(s){return s===".FollowGuest-wrapper" && location.guest},
 querySelectorAll(s){
 if(s===".my-favourite .favourite-cards .favourite-card")
 return [card("https://space.bilibili.com/98765",116,"  甲 \n 主播 "),card("https://space.bilibili.com/99",0,"未开播用户"),card("https://live.bilibili.com/116",null,"重复")];
 if(s===".DyCareLiveListCover, .DyCareLiveRecord")
 return [card("https://www.douyu.com/99927",null,"推荐","recommend"),
 card("https://www.douyu.com/333",null,"无分组控件","other"),
 card("https://www.douyu.com/abc_1?from=follow",null,"乙"),card("https://www.douyu.com.evil.invalid/7",null,"无关链接")];
 throw Error("unexpected selector");
 }};
 `
	for _, tc := range []struct {
		p              platforms.Platform
		page, id, name string
	}{
		{platforms.Bilibili, `{origin:"https://link.bilibili.com",pathname:"/p/center/index",hash:"#/user-center/follow/1"}`, "116", "甲 主播"},
		{platforms.Douyu, `{origin:"https://www.douyu.com",pathname:"/directory/myFollow"}`, "abc_1", "乙"},
		{platforms.Douyu, `{origin:"https://www.douyu.com",pathname:"/directory/myFollow",guest:true}`, "", ""},
		{platforms.Douyu, `{origin:"https://www.douyu.com",pathname:"/directory/all"}`, "", ""},
		{platforms.Bilibili, `{origin:"https://link.bilibili.com.example.org",pathname:"/p/center/index",hash:"#/user-center/follow/1"}`, "", ""},
	} {
		v, err := goja.New().RunString(fixture + "const location=" + tc.page + ";\n(function(){\n" + followPageScript + "\n})()")
		if err != nil {
			t.Fatal(err)
		}
		rooms, err := followPageRooms(tc.p, v.Export())
		if tc.id == "" {
			if err == nil || len(rooms) > 0 {
				t.Fatal("非法页面仍可导入")
			}
			continue
		}
		if err != nil || len(rooms) != 1 || rooms[0].ID != tc.id || rooms[0].Anchor != tc.name || rooms[0].Live {
			t.Fatal(rooms, err)
		}
	}
	if _, err := followPageRooms(platforms.Bilibili, `{"platform":"douyu","rows":[{"id":"6"}]}`); err == nil {
		t.Fatal("错误平台")
	}
}

func TestClipboardRoomsAndPreview(t *testing.T) {
	data := transfer.New(transfer.NewItem(
		transfer.Bytes(transfer.HTML, []byte(`<a href="//live.bilibili.com/123?foo=2&amp;bar=3">甲</a><a href="https://space.bilibili.com/124">UID</a><script>"https://live.bilibili.com/456"</script>`)),
		transfer.Bytes(transfer.Text, []byte("房间：https://www.douyu.com/123， https://www.douyu.com/directory https://live.bilibili.com/123"))),
		transfer.NewItem(transfer.Bytes(transfer.URIList, []byte("https://www.huya.com/abc\r\n"))))
	rooms := clipboardRooms(data)
	if len(rooms) != 3 || rooms[0].Platform != platforms.Bilibili || rooms[1].Platform != platforms.Douyu || rooms[2].ID != "abc" {
		t.Fatal(rooms)
	}
	a := polishApp(t)
	a.library.Favorites = rooms[:1]
	f := &followImport{selected: map[string]*ui.Signal[bool]{}}
	f.add(rooms)
	f.add(rooms)
	v := ui.NewTester(func() { f.previewView(a) }, 780, 480)
	// 新预览默认只展示未关注的新主播：3 个链接中只有 2 个未关注
	if _, ok := v.Find("已选 2 位新主播"); !ok {
		t.Fatal("预览未只展示未关注的新主播或数量不对")
	}
	if err := v.Click("取消全选"); err != nil {
		t.Fatal(err)
	}
	if err := v.Click("导入 斗鱼 123"); err != nil {
		t.Fatal(err)
	}
	if _, ok := v.Find("已选 1 位新主播"); !ok || len(a.library.Favorites) != 1 {
		t.Fatal("预览勾选错误或提交前写入")
	}
}

func TestFavoriteImportPreservesDetailsAndRollsBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.json")
	state, _ := library.Load(path)
	old := platforms.Room{Platform: platforms.Bilibili, ID: "123", Anchor: "原名"}
	next := platforms.Room{Platform: platforms.Douyu, ID: "123"}
	if err := state.Toggle(old); err != nil {
		t.Fatal(err)
	}
	meta := library.FavoriteDetails{Pinned: true, Group: "常看", Alias: "保留"}
	if err := state.SetFavoriteDetails(old, meta); err != nil {
		t.Fatal(err)
	}
	if n, err := state.ImportFavorites([]platforms.Room{next, next, {Platform: old.Platform, ID: old.ID}}); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	saved, err := library.Load(path)
	if err != nil || len(saved.Favorites) != 2 || saved.Favorites[0] != old || saved.Details(old) != meta {
		t.Fatal(err, saved)
	}
	if _, err := saved.ImportFavorites([]platforms.Room{{Platform: platforms.Douyu, ID: "5"}, {Platform: platforms.Bilibili, ID: "abc"}}); err == nil || len(saved.Favorites) != 2 {
		t.Fatal("导入无效输入后出现部分写入")
	}
	bad := filepath.Join(t.TempDir(), "state.json")
	blocked, err := library.Load(bad)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(bad, 0700); err != nil {
		t.Fatal(err)
	}
	if n, err := blocked.ImportFavorites([]platforms.Room{next}); n != 0 || err == nil || len(blocked.Favorites) != 0 {
		t.Fatal("落盘失败未回滚")
	}
}

func TestFavoriteRefreshScopeAndLiveFilter(t *testing.T) {
	a := polishApp(t)
	a.page = "favorites"
	r := platforms.Room{Platform: platforms.Douyu, ID: "1", Live: true, Anchor: "甲", Title: "测试"}
	other := platforms.Room{Platform: platforms.Bilibili, ID: "2", Live: true}
	a.library.Favorites = []platforms.Room{r, other}
	a.libraryRooms = map[string]platforms.Room{roomKey(r): r}
	now := time.Now()
	a.libraryRefreshing = true
	a.notificationRefresh = true
	if a.canRefreshFavorites(false, false, now) || !a.fullRefreshPending {
		t.Fatal("全量刷新未排队")
	}
	a.finishFavoriteRefresh([]platforms.Room{r}, nil, now)
	if !a.canRefreshFavorites(false, false, now) || a.favoriteRooms()[0].Live || !a.favoriteRooms()[1].Live {
		t.Fatal("提醒刷新覆盖全量冷却时间或失败后残留开播状态")
	}
	a.finishFavoriteRefresh(a.library.Favorites, map[string]platforms.Room{roomKey(r): r}, now)
	if a.canRefreshFavorites(false, false, now.Add(time.Second)) {
		t.Fatal("全量刷新未冷却")
	}
	v := ui.NewTester(a.view, 1000, 580)
	if err := v.Click("只看直播"); err != nil {
		t.Fatal(err)
	}
	if _, ok := v.Find("1 个直播间"); !ok {
		t.Fatal("只看直播未过滤未知状态")
	}
	a.finishFavoriteRefresh(a.library.Favorites, nil, now)
	a.refreshUI()
	v.Frame()
	if _, ok := v.Find("当前没有确认开播的直播间"); !ok {
		t.Fatal("筛选空状态不正确")
	}
	if err := v.Click("查看全部关注"); err != nil || a.favoritesLiveOnly {
		t.Fatal(err)
	}
	if err := v.Click("导入关注"); err != nil {
		t.Fatal(err)
	}
}

func TestFollowImportNavigation(t *testing.T) {
	for _, p := range loginPlatforms {
		if !accountPageAllowed(p, p.LoginURL()) {
			t.Fatalf("登录地址被拦截 %s", p)
		}
		if target := followURL(p); target != "" && !accountPageAllowed(p, target) {
			t.Fatalf("关注页被拦截 %s", p)
		}
	}
	for _, link := range []string{"http://www.douyu.com/", "https://douyu.com.evil.invalid/", "https://notdouyu.com", "https://user@douyu.com", "https://douyu.com:8080", "https://live.bilibili.com/1", "about:blank"} {
		if accountPageAllowed(platforms.Douyu, link) {
			t.Fatalf("不应允许导航到 %q", link)
		}
	}
}

func TestFollowImportCombinesPagesWithoutReselecting(t *testing.T) {
	f := &followImport{selected: map[string]*ui.Signal[bool]{}}
	first := importRoom(platforms.Douyu, "123", "甲")
	f.add([]platforms.Room{first})
	f.selected[roomKey(first)].Set(false)
	f.add([]platforms.Room{first, importRoom(platforms.Douyu, "456", "乙")})
	if len(f.rooms) != 2 || f.selected[roomKey(first)].Peek() {
		t.Fatal("翻页重复导入或丢失之前的勾选状态")
	}
	for i := range maxImportRooms {
		f.add([]platforms.Room{importRoom(platforms.Douyu, strconv.Itoa(i+1000), "")})
	}
	if len(f.rooms) != maxImportRooms || len(f.selected) != maxImportRooms {
		t.Fatal("连续读取超过预览上限")
	}
}

func TestFollowPageRowBoundaries(t *testing.T) {
	row := func(id, anchor string) string {
		return `{"id":"` + id + `","anchor":"` + anchor + `"}`
	}
	rooms, err := followPageRooms(platforms.Douyu, `{"platform":"douyu","rows":[`+row("123", "甲")+`]}`)
	if err != nil || len(rooms) != 1 || rooms[0].Anchor != "甲" {
		t.Fatal(rooms, err)
	}
	// 无效房间号与超长昵称逐条过滤，保留其余有效行。
	rooms, err = followPageRooms(platforms.Douyu, `{"platform":"douyu","rows":[`+row("0", "零")+`,`+row("myFollow", "页")+`,`+row("123", strings.Repeat("甲", 321))+`]}`)
	if err == nil || len(rooms) > 0 {
		t.Fatal("无效行不应导入", rooms, err)
	}
	rows, err := followPageRooms(platforms.Douyu, `{"platform":"douyu","rows":[`+row("123", strings.Repeat("甲", 321))+`,`+row("456", "乙")+`]}`)
	if err != nil || len(rows) != 1 || rows[0].ID != "456" {
		t.Fatal("超长昵称应跳过而非整页失败", rows, err)
	}
	if _, err := followPageRooms(platforms.Douyu, nil); err == nil {
		t.Fatal("空结果应报错")
	}
	if _, err := followPageRooms(platforms.Huya, `{"platform":"huya","rows":[`+row("1", "甲")+`]}`); err == nil {
		t.Fatal("不支持的平台应报错")
	}
	var many strings.Builder
	many.WriteString(`{"platform":"douyu","rows":[`)
	for i := 1; i <= maxImportRooms+1; i++ {
		if i > 1 {
			many.WriteByte(',')
		}
		many.WriteString(row(strconv.Itoa(i), ""))
	}
	many.WriteString(`]}`)
	if _, err := followPageRooms(platforms.Douyu, many.String()); err == nil {
		t.Fatal("超过单次上限应报错")
	}
}

func TestImportRoomNameNormalization(t *testing.T) {
	if r := importRoom(platforms.Douyu, "7", "  甲\t\n乙  "); r.Anchor != "甲 乙" || r.Title != "直播间 7" || r.Platform != platforms.Douyu {
		t.Fatal(r)
	}
	if r := importRoom(platforms.Douyu, "7", "\x00 \t"); r.Anchor != "斗鱼 7" {
		t.Fatal(r)
	}
}

func TestClipboardRoomsRejectsBadLinksAndCaps(t *testing.T) {
	bad := transfer.New(transfer.NewItem(transfer.Bytes(transfer.Text, []byte("https://www.douyu.com:8443/9 https://user@www.douyu.com/9"))))
	if rooms := clipboardRooms(bad); len(rooms) != 0 {
		t.Fatal("带端口或用户信息的地址不应导入", rooms)
	}
	var text strings.Builder
	for i := 1; i <= maxImportRooms+5; i++ {
		text.WriteString("https://www.douyu.com/")
		text.WriteString(strconv.Itoa(500000 + i))
		text.WriteByte('\n')
	}
	data := transfer.New(transfer.NewItem(transfer.Bytes(transfer.Text, []byte(text.String()))))
	if rooms := clipboardRooms(data); len(rooms) != maxImportRooms {
		t.Fatal("剪贴板导入未限制上限", len(rooms))
	}
}
