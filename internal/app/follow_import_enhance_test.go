//go:build darwin || windows

package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dop251/goja"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"live-mygo/internal/platforms"
)

func runFollowJS(t *testing.T, setup, script string) goja.Value {
	t.Helper()
	vm := goja.New()
	if setup != "" {
		if _, err := vm.RunString(setup); err != nil {
			t.Fatal(err)
		}
	}
	v, err := vm.RunString(script)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestFollowCaptureScriptSniffsFetchAndXHR(t *testing.T) {
	// 旁路脚本在页面加载前挂上 fetch/XHR；只收关注接口的 JSON 并按房间号去重累积。
	setup := `
var location = {origin:"https://link.bilibili.com", pathname:"/p/center/index", hash:"#/user-center/follow/1"};
var document = {readyState:"complete", addEventListener:function(){}, querySelector:function(){return null;}};
function XMLHttpRequest(){ this.listeners = {}; }
XMLHttpRequest.prototype.open = function(m, u){ this.__url = u; };
XMLHttpRequest.prototype.send = function(){};
XMLHttpRequest.prototype.addEventListener = function(name, fn){ this.listeners[name] = fn; };
globalThis.fetch = function(input){
  return Promise.resolve({ clone: function(){ return { text: function(){ return Promise.resolve(JSON.stringify({
    code: 0,
    data: { list: [ {mid:1, uname:"甲", roomid:116}, {mid:2, uname:"未开播", roomid:0}, {roomid:117, uname:"丙"} ] }
  })); } }; } });
};
`
	vm := goja.New()
	if _, err := vm.RunString(setup + "\n(function(){\n" + followCaptureScript + "\n})();"); err != nil {
		t.Fatal(err)
	}
	if _, err := vm.RunString(`
window_fetch_result = fetch("https://api.bilibili.com/x/relation/followings?mid=1");
fetch("https://api.bilibili.com/x/web-interface/recommend/feed").then(function(){});
var x = new XMLHttpRequest();
x.open("GET", "https://api.live.bilibili.com/x/relation/followings?foo=1");
x.send();
x.responseText = JSON.stringify({data:{list:[{roomid:116, uname:"甲重复"},{roomid:118, uname:"丁"}]}});
x.listeners.load();
`); err != nil {
		t.Fatal(err)
	}
	// 等待 fetch 的 Promise 回调跑完。
	deadline := time.Now().Add(time.Second)
	for {
		v, err := vm.RunString("globalThis.__mygoFollowCapture.responses")
		if err != nil {
			t.Fatal(err)
		}
		if v.ToInteger() >= 2 || time.Now().After(deadline) {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	out, err := vm.RunString("JSON.stringify({keys: __mygoFollowCapture.keys, rows: __mygoFollowCapture.rows, responses: __mygoFollowCapture.responses})")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Keys      []string
		Rows      map[string]struct{ ID, Anchor string }
		Responses int
	}
	if err = json.Unmarshal([]byte(out.String()), &got); err != nil {
		t.Fatal(err, out.String())
	}
	if got.Responses != 2 || len(got.Keys) != 3 {
		t.Fatal("去重或路径过滤不正确", out.String())
	}
	for _, key := range []string{"bilibili:116", "bilibili:117", "bilibili:118"} {
		if _, ok := got.Rows[key]; !ok {
			t.Fatal("缺少旁路捕获", key, out.String())
		}
	}
	if _, ok := got.Rows["bilibili:0"]; ok {
		t.Fatal("无效房间号被捕获", out.String())
	}
}

func TestFollowCaptureDouyuHostAndFollowPageMerge(t *testing.T) {
	setup := `
var location = {origin:"https://www.douyu.com", pathname:"/directory/myFollow", hash:""};
var document = {
  readyState:"complete", addEventListener:function(){},
  querySelector:function(){return null;},
  querySelectorAll:function(s){ return []; }
};
globalThis.fetch = function(input){
  return Promise.resolve({ clone: function(){ return { text: function(){ return Promise.resolve(JSON.stringify({
    data: { list: [ {rid:123, uname:"斗鱼甲"}, {rid:456, uname:"斗鱼乙"} ] }
  })); } }; } });
};
`
	vm := goja.New()
	if _, err := vm.RunString(setup + "\n(function(){\n" + followCaptureScript + "\n})();"); err != nil {
		t.Fatal(err)
	}
	if _, err := vm.RunString(`fetch("https://www.douyu.com/wbapi/web/follow/getFollowList?page=1");`); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for {
		v, _ := vm.RunString("__mygoFollowCapture.responses")
		if v != nil && v.ToInteger() >= 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("fetch 旁路未捕获斗鱼关注接口")
		}
		time.Sleep(2 * time.Millisecond)
	}
	out, err := vm.RunString("(function(){\n" + followPageScript + "\n})()")
	if err != nil {
		t.Fatal(err)
	}
	read, err := followPageResult(platforms.Douyu, out.Export())
	if err != nil {
		t.Fatal(err)
	}
	if len(read.Rooms) != 2 || read.Rooms[0].ID != "123" || read.Rooms[0].Anchor != "斗鱼甲" || read.Rooms[1].ID != "456" || read.Captured != 2 {
		t.Fatalf("旁路捕获与页面读取未合并：%+v", read)
	}
}

func TestFollowPageGenericFallbackAndDiagnostics(t *testing.T) {
	setup := `
var location = {origin:"https://link.bilibili.com", pathname:"/p/center/index", hash:"#/user-center/follow/1"};
var document = {
  querySelector: function(){ return null; },
  querySelectorAll: function(s){
    if (s === "a[href]") return [{href:"https://live.bilibili.com/321", textContent:" 丁 主播 ", querySelector:function(){return null;}, closest:function(){return null;}}];
    return [];
  }
};
`
	v := runFollowJS(t, setup, "(function(){\n"+followPageScript+"\n})()")
	read, err := followPageResult(platforms.Bilibili, v.Export())
	if err != nil {
		t.Fatal(err)
	}
	if len(read.Rooms) != 1 || read.Rooms[0].ID != "321" || read.Rooms[0].Anchor != "丁 主播" || read.Cards != 0 || read.Captured != 0 {
		t.Fatalf("通用链接兜底未生效：%+v", read)
	}

	// 诊断计数与错误信息：页面结构变化 / 未加载完 与 有效房间全部被过滤 要能区分。
	read, err = followPageResult(platforms.Douyu, `{"platform":"douyu","rows":[{"id":"123","anchor":"甲"}],"captured":2,"cards":3,"skipped":1}`)
	if err != nil || read.Captured != 2 || read.Cards != 3 || read.Skipped != 1 {
		t.Fatalf("诊断计数丢失：%+v %v", read, err)
	}
	read, err = followPageResult(platforms.Douyu, `{"platform":"douyu","rows":[{"id":"123","anchor":"甲"},{"id":"0","anchor":"零"}],"captured":0,"cards":3,"skipped":1}`)
	if err != nil || read.Skipped != 2 {
		t.Fatalf("无效行未计入跳过：%+v %v", read, err)
	}
	if _, err = followPageResult(platforms.Douyu, `{"platform":"douyu","rows":[],"captured":0,"cards":0,"skipped":0}`); err == nil || !strings.Contains(err.Error(), "未识别到关注页内容") {
		t.Fatalf("空页面错误信息未区分：%v", err)
	}
	if _, err = followPageResult(platforms.Douyu, `{"platform":"douyu","rows":[{"id":"0","anchor":"零"}],"captured":0,"cards":1,"skipped":0}`); err == nil || !strings.Contains(err.Error(), "已跳过") {
		t.Fatalf("被过滤条目的错误信息未区分：%v", err)
	}
}

func TestFollowFileAndHTMLImport(t *testing.T) {
	readFile := func(path string) ([]byte, error) {
		if path == "follow.txt" {
			return []byte("主播丙 https://www.douyu.com/789\n混合 https://www.douyu.com/790 https://live.bilibili.com/791\n"), nil
		}
		return []byte(`<a href="/123">主播甲</a><a href="https://www.douyu.com/456">主播乙</a><a href="/directory">导航</a><a href="https://live.bilibili.com/116">丙</a>`), nil
	}
	rooms := followFileRooms([]string{"follow.html", "follow.txt"}, readFile)
	if len(rooms) != 6 {
		t.Fatalf("拖入文件解析数量不对：%+v", rooms)
	}
	want := map[string]string{"douyu:123": "主播甲", "douyu:456": "主播乙", "bilibili:116": "丙", "douyu:789": "主播丙", "douyu:790": "斗鱼 790", "bilibili:791": "哔哩哔哩 791"}
	for _, r := range rooms {
		if want[roomKey(r)] != r.Anchor {
			t.Fatalf("房间 %s 主播名 %q 期望 %q", roomKey(r), r.Anchor, want[roomKey(r)])
		}
	}

	big := filepath.Join(t.TempDir(), "big.html")
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Truncate(maxFollowHTMLBytes + 1); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()
	if _, err = readFollowHTMLFile(big); err == nil {
		t.Fatal("超大 HTML 文件未拒绝")
	}
	small := filepath.Join(t.TempDir(), "small.html")
	if err = os.WriteFile(small, []byte(`<a href="https://www.douyu.com/5">辛</a>`), 0600); err != nil {
		t.Fatal(err)
	}
	raw, err := readFollowHTMLFile(small)
	if err != nil || !strings.Contains(string(raw), "douyu.com/5") {
		t.Fatal(err)
	}
}

func findRoom(rooms []platforms.Room, platform platforms.Platform, id string) (platforms.Room, bool) {
	for _, r := range rooms {
		if r.Platform == platform && r.ID == id {
			return r, true
		}
	}
	return platforms.Room{}, false
}

func TestClipboardMixedTextAndHTMLNames(t *testing.T) {
	data := transfer.New(transfer.NewItem(
		transfer.Bytes(transfer.HTML, []byte(`<a href="//live.bilibili.com/123?foo=2&amp;bar=3">甲主播</a><a href="https://space.bilibili.com/124">UID</a>`)),
		transfer.Bytes(transfer.Text, []byte("丙主播 https://www.douyu.com/789\nhttps://www.douyu.com/123 https://live.bilibili.com/123"))))
	rooms := clipboardRooms(data)
	if len(rooms) != 3 {
		t.Fatal(rooms)
	}
	if rooms[0].Platform != platforms.Bilibili || rooms[0].ID != "123" || rooms[0].Anchor != "甲主播" {
		t.Fatalf("HTML 主播名未抽取：%+v", rooms[0])
	}
	if rooms[1].Platform != platforms.Douyu || rooms[1].ID != "789" || rooms[1].Anchor != "丙主播" {
		t.Fatalf("混杂文本主播名未抽取：%+v", rooms[1])
	}
	if rooms[2].Platform != platforms.Douyu || rooms[2].ID != "123" || rooms[2].Anchor != "斗鱼 123" {
		t.Fatalf("多链接行不应被当作主播名：%+v", rooms[2])
	}
}

func TestFollowImportCommitRefreshesAndKeepsFilters(t *testing.T) {
	a := polishApp(t)
	a.favoritesLiveOnly = true
	a.favoriteGroup = "常看"
	a.libraryPlatform = "douyu"
	refreshed := 0
	previous := followImportedRefresh
	followImportedRefresh = func(a *app) { refreshed++ }
	defer func() { followImportedRefresh = previous }()
	f := &followImport{selected: map[string]*ui.Signal[bool]{}}
	room := importRoom(platforms.Douyu, "123", "甲")
	f.add([]platforms.Room{room})
	count, err := f.commitImport(a, []platforms.Room{room})
	if err != nil || count != 1 || len(a.library.Favorites) != 1 {
		t.Fatal(count, err, a.library.Favorites)
	}
	if refreshed != 1 {
		t.Fatal("导入后没有触发关注状态刷新")
	}
	if !a.favoritesLiveOnly || a.favoriteGroup != "常看" || a.libraryPlatform != "douyu" {
		t.Fatal("导入后不应重置用户的筛选条件")
	}
}

func TestFollowImportPreviewSearchAndClear(t *testing.T) {
	a := polishApp(t)
	f := &followImport{selected: map[string]*ui.Signal[bool]{}}
	f.add([]platforms.Room{importRoom(platforms.Douyu, "123", "甲"), importRoom(platforms.Douyu, "456", "乙")})
	v := ui.NewTester(func() { f.previewView(a) }, 900, 520)
	if err := v.Focus("搜索预览直播间"); err != nil {
		t.Fatal(err)
	}
	v.Type("甲")
	v.Frame()
	if _, ok := v.Find("导入 斗鱼 456"); ok {
		t.Fatal("搜索过滤未隐藏不匹配的房间")
	}
	if _, ok := v.Find("导入 斗鱼 123"); !ok {
		t.Fatal("搜索过滤把匹配的房间也藏了")
	}
	if err := v.Click("清空已读取"); err != nil {
		t.Fatal(err)
	}
	if len(f.rooms) != 0 || len(f.selected) != 0 || f.preview {
		t.Fatal("清空已读取未清空预览状态", len(f.rooms), len(f.selected), f.preview)
	}
}

func TestFollowImportClipboardWatchStopsCleanly(t *testing.T) {
	f := &followImport{clipboardWatch: true}
	off := 0
	f.clipboardOff = func() { off++ }
	f.stopClipboardWatch()
	f.stopClipboardWatch()
	if off != 1 || f.clipboardWatch || f.clipboardOff != nil {
		t.Fatal("停止剪贴板监听未注销或重复注销", off)
	}
}

func TestFollowImportAutoScrollStopsAtBottom(t *testing.T) {
	f := &followImport{selected: map[string]*ui.Signal[bool]{}, ctx: context.Background()}
	f.scrollInterval = time.Millisecond
	var calls atomic.Int32
	finished := make(chan struct{})
	var once sync.Once
	f.eval = func(ctx context.Context, script string) (any, error) {
		if calls.Add(1) >= 2 {
			return `{"atBottom":true}`, nil
		}
		return `{"atBottom":false}`, nil
	}
	f.dispatch = func(fn func()) {
		fn()
		if !f.scrolling {
			once.Do(func() { close(finished) })
		}
	}
	f.toggleAutoScroll()
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("自动滚动未在触底后停止")
	}
	if calls.Load() != 2 {
		t.Fatalf("自动滚动步数不对：%d", calls.Load())
	}

	// 手动停止要能关闭滚动协程，且重复停止不重复关闭通道。
	f2 := &followImport{}
	stop := make(chan struct{})
	f2.scrollStop, f2.scrolling = stop, true
	f2.stopScroll()
	stopped := false
	select {
	case <-stop:
		stopped = true
	default:
	}
	if !stopped || f2.scrolling || f2.scrollStop != nil {
		t.Fatal("手动停止自动滚动失败")
	}
	f2.stopScroll()
}

func TestFollowPageSkipsRecommendedAndNavigationLinksInFallback(t *testing.T) {
	// 回归：DOM 卡片扫描已排除的斗鱼推荐位与导航/页脚链接，通用兜底不能把它们再捞回 rows。
	setup := `
var location = {origin:"https://www.douyu.com", pathname:"/directory/myFollow", hash:""};
var goodAnchor = {href:"https://www.douyu.com/1001", textContent:"关注主播甲", querySelector:function(){return null;}, closest:function(){return null;}};
var recAnchor = {href:"https://www.douyu.com/9999", textContent:"推荐主播", querySelector:function(){return null;}, closest:function(){return null;}};
var navAnchor = {href:"https://www.douyu.com/8888", textContent:"导航", querySelector:function(){return null;}, closest:function(s){ return s.indexOf("nav") === 0 ? {} : null; }};
var goodCard = {
  closest: function(){ return null; },
  matches: function(){ return false; },
  querySelectorAll: function(){ return [goodAnchor]; },
  querySelector: function(s){
    if (s.indexOf("-groupEdit") >= 0) return {textContent:""};
    return {textContent:"关注主播甲"};
  }
};
var recCard = {
  closest: function(s){ return s === ".Recommend-layoutContainer" ? {} : null; },
  matches: function(){ return false; },
  querySelectorAll: function(){ return [recAnchor]; },
  querySelector: function(){ return null; }
};
var document = {
  querySelector: function(){ return null; },
  querySelectorAll: function(s){
    if (s === ".DyCareLiveListCover, .DyCareLiveRecord") return [goodCard, recCard];
    if (s === "a[href]") return [goodAnchor, recAnchor, navAnchor];
    return [];
  }
};
`
	v := runFollowJS(t, setup, "(function(){\n"+followPageScript+"\n})()")
	read, err := followPageResult(platforms.Douyu, v.Export())
	if err != nil {
		t.Fatal(err)
	}
	if len(read.Rooms) != 1 || read.Rooms[0].ID != "1001" || read.Rooms[0].Anchor != "关注主播甲" || read.Skipped != 1 {
		t.Fatalf("推荐位或导航链接被兜底捞回：%+v", read)
	}
}

func TestFollowCaptureDouyuNeedsAnchorAndHandlesJSONXHR(t *testing.T) {
	setup := `
var location = {origin:"https://www.douyu.com", pathname:"/directory/myFollow", hash:""};
var document = {readyState:"complete", addEventListener:function(){}, querySelector:function(){return null;}, querySelectorAll:function(){return [];}};
function XMLHttpRequest(){ this.listeners = {}; }
XMLHttpRequest.prototype.open = function(m, u){ this.__url = u; };
XMLHttpRequest.prototype.send = function(){};
XMLHttpRequest.prototype.addEventListener = function(name, fn){ this.listeners[name] = fn; };
globalThis.fetch = function(){
  return Promise.resolve({ clone: function(){ return { text: function(){ return Promise.resolve(JSON.stringify({
    data: { list: [ {rid:123, uname:"斗鱼甲"}, {rid:456, uname:""}, {rid:789} ] }
  })); } }; } });
};
`
	vm := goja.New()
	if _, err := vm.RunString(setup + "\n(function(){\n" + followCaptureScript + "\n})();"); err != nil {
		t.Fatal(err)
	}
	if _, err := vm.RunString(`
fetch("https://www.douyu.com/wbapi/web/follow/getFollowList?page=1");
var x = new XMLHttpRequest();
x.open("GET", "https://www.douyu.com/wbapi/web/follow/getFollowList?page=2");
x.responseType = "json";
x.send();
x.response = { data: { list: [ { rid: 555, uname: "json甲" } ] } };
x.listeners.load();
`); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for {
		v, _ := vm.RunString("__mygoFollowCapture.responses")
		if v != nil && v.ToInteger() >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("旁路未捕获 fetch 或 JSON XHR")
		}
		time.Sleep(2 * time.Millisecond)
	}
	out, err := vm.RunString("JSON.stringify({keys: __mygoFollowCapture.keys, rows: __mygoFollowCapture.rows})")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Keys []string
		Rows map[string]struct{ ID, Anchor string }
	}
	if err = json.Unmarshal([]byte(out.String()), &got); err != nil {
		t.Fatal(err, out.String())
	}
	if len(got.Keys) != 2 {
		t.Fatalf("无主播名的斗鱼条目应被丢弃，实际：%s", out.String())
	}
	if row, ok := got.Rows["douyu:123"]; !ok || row.Anchor != "斗鱼甲" {
		t.Fatal("有效条目丢失", out.String())
	}
	if row, ok := got.Rows["douyu:555"]; !ok || row.Anchor != "json甲" {
		t.Fatal("responseType=json 的 XHR 未捕获", out.String())
	}
	if _, ok := got.Rows["douyu:456"]; ok {
		t.Fatal("空主播名条目不应入库", out.String())
	}
	if _, ok := got.Rows["douyu:789"]; ok {
		t.Fatal("无主播名的 rid 条目不应入库", out.String())
	}
}

func TestFavoriteRefreshQueuesFullRefreshDuringNotificationPoll(t *testing.T) {
	a := polishApp(t)
	a.library.Favorites = []platforms.Room{{Platform: platforms.Douyu, ID: "1"}}
	now := time.Now()
	a.libraryRefreshing = true
	a.notificationRefresh = true
	if a.canRefreshFavorites(true, false, now) {
		t.Fatal("通知轮询进行中不应启动全量刷新")
	}
	if !a.fullRefreshPending || !a.notificationRefresh {
		t.Fatal("全量刷新应排队且不得覆写通知轮询状态位")
	}
	if a.canRefreshFavorites(false, true, now) {
		t.Fatal("进行中的刷新期间不应再启动通知轮询")
	}
	if !a.notificationRefresh {
		t.Fatal("通知轮询状态位被覆写")
	}
	a.finishFavoriteRefresh(a.library.Favorites, nil, now)
	if a.notificationRefresh || !a.fullRefreshPending {
		t.Fatal("通知轮询结束后应保留排队的全量刷新")
	}
	if !a.canRefreshFavorites(true, false, now) {
		t.Fatal("通知轮询结束后应放行排队的全量刷新")
	}
}
