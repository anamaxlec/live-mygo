//go:build darwin || windows

package app

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dop251/goja"
	"github.com/egoist/mygo/ui"
	"live-mygo/internal/accounts"
	"live-mygo/internal/platforms"
)

// goja 测试用的公共桩：可控时钟、最小 DOM 与 XHR。
const followSyncTestPrelude = `
var __clock = 1000;
globalThis.__mygoFollowNow = function(){ return __clock; };
function XMLHttpRequest(){ this.listeners = {}; }
XMLHttpRequest.prototype.open = function(m, u){ this.__url = u; };
XMLHttpRequest.prototype.send = function(){};
XMLHttpRequest.prototype.addEventListener = function(name, fn){ this.listeners[name] = fn; };
`

func testGojaFollowSync(t *testing.T, vm *goja.Runtime, clock int) map[string]any {
	t.Helper()
	out, err := vm.RunString("__clock = " + strconv.Itoa(clock) + "; " + followProbeScript())
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err = json.Unmarshal([]byte(out.String()), &got); err != nil {
		t.Fatal(err, out.String())
	}
	return got
}

func TestFollowSyncBilibiliAutoPagesAPI(t *testing.T) {
	setup := followSyncTestPrelude + `
var location = {origin:"https://link.bilibili.com", hostname:"link.bilibili.com", pathname:"/p/center/index", hash:"#/user-center/follow/1"};
var document = {readyState:"complete", addEventListener:function(){}, querySelector:function(){return null;}, querySelectorAll:function(){return [];}};
var __pages = {
  "1": {code:0, data:{list:[{roomid:101, uname:"甲"}], page:1, ps:1, total:3}},
  "2": {code:0, data:{list:[{roomid:102, uname:"乙"}], page:2, ps:1, total:3}},
  "3": {code:0, data:{list:[{roomid:103, uname:"丙"}], page:3, ps:1, total:3}}
};
globalThis.fetch = function(input){
  var url = typeof input === "string" ? input : input.url;
  var m = url.match(/[?&]pn=(\d+)/);
  var page = m ? parseInt(m[1], 10) : 1;
  var text = JSON.stringify(__pages[String(page)] || {code:0, data:{list:[], page:page, ps:1, total:3}});
  return Promise.resolve({ok:true, text:function(){ return Promise.resolve(text); }, clone:function(){ return {text:function(){ return Promise.resolve(text); }}; }});
};
`
	vm := goja.New()
	if _, err := vm.RunString(setup + "\n(function(){\n" + followCaptureScript + "\n})();"); err != nil {
		t.Fatal(err)
	}
	if _, err := vm.RunString(`fetch("https://api.bilibili.com/x/relation/followings?vmid=1&pn=1&ps=1");`); err != nil {
		t.Fatal(err)
	}
	waitFor := func(cond string) {
		deadline := time.Now().Add(2 * time.Second)
		for {
			v, err := vm.RunString(cond)
			if err != nil {
				t.Fatal(err)
			}
			if v.ToBoolean() {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("等待条件超时：%s", cond)
			}
			time.Sleep(2 * time.Millisecond)
		}
	}
	waitFor("__mygoFollowCapture.responses >= 1 && __mygoFollowCapture.meta && __mygoFollowCapture.meta.totalPage === 3")
	meta, err := vm.RunString("JSON.stringify(__mygoFollowCapture.meta)")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(meta.String(), `"page":1`) || !strings.Contains(meta.String(), `"total":3`) || !strings.Contains(meta.String(), `"ps":1`) {
		t.Fatalf("分页元信息捕获不完整：%s", meta.String())
	}

	// 每次调用使用推进后的时钟，模拟 Go 侧轮询。
	clock := 1000
	var last map[string]any
	for i := 0; i < 12; i++ {
		clock += 500
		last = testGojaFollowSync(t, vm, clock)
		if done, _ := last["done"].(bool); done {
			break
		}
	}
	if done, _ := last["done"].(bool); !done || last["reason"] != "complete" {
		t.Fatalf("B站自动翻页未收敛：%+v", last)
	}
	if total, _ := last["totalPage"].(float64); int(total) != 3 {
		t.Fatalf("总页数不对：%+v", last)
	}
	keys, err := vm.RunString("JSON.stringify(__mygoFollowCapture.keys)")
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"bilibili:101", "bilibili:102", "bilibili:103"} {
		if !strings.Contains(keys.String(), key) {
			t.Fatalf("缺少自动翻页捕获的房间 %s：%s", key, keys.String())
		}
	}
}

func TestFollowSyncBilibiliFallsBackToPager(t *testing.T) {
	// 没有可复用的分页接口元信息时，通过点击页面底部分页器「下一页」并比较页面指纹收敛。
	setup := followSyncTestPrelude + `
var __page = 1;
var location = {origin:"https://link.bilibili.com", hostname:"link.bilibili.com", pathname:"/p/center/index", hash:"#/user-center/follow/1"};
var __btn = {disabled:false, className:"", getAttribute:function(){return null;}, click:function(){ __page++; if (__page >= 3) __btn.disabled = true; }};
var document = {
  readyState:"complete", addEventListener:function(){},
  querySelector:function(s){
    if (s === ".vui_pagenation--btn-next") return __btn;
    return null;
  },
  querySelectorAll:function(s){
    if (s === ".my-favourite .favourite-cards .favourite-card") return [{href:"https://live.bilibili.com/" + (100 + __page), closest:function(){return null;}, matches:function(){return false;}, querySelector:function(){return {textContent:"主播"};}, querySelectorAll:function(){return [];}}];
    if (s === ".my-favourite .favourite-cards .favourite-card a[href]") return [{href:"https://live.bilibili.com/" + (100 + __page)}];
    return [];
  }
};
`
	vm := goja.New()
	if _, err := vm.RunString(setup + "\n(function(){\n" + followCaptureScript + "\n})();"); err != nil {
		t.Fatal(err)
	}
	clock := 1000
	var last map[string]any
	for i := 0; i < 8; i++ {
		clock += 700
		last = testGojaFollowSync(t, vm, clock)
		if done, _ := last["done"].(bool); done {
			break
		}
	}
	if done, _ := last["done"].(bool); !done {
		t.Fatalf("分页器点击模式未收敛：%+v", last)
	}
	page, err := vm.RunString("__page")
	if err != nil {
		t.Fatal(err)
	}
	if page.ToInteger() != 3 {
		t.Fatalf("分页器应翻到第 3 页，实际 %d", page.ToInteger())
	}
	if last["reason"] != "complete" {
		t.Fatalf("末页应因下一页按钮禁用而完成：%+v", last)
	}
}

func TestFollowSyncDouyuScrollConverges(t *testing.T) {
	setup := followSyncTestPrelude + `
var location = {origin:"https://www.douyu.com", hostname:"www.douyu.com", pathname:"/directory/myFollow", hash:""};
var __scrolls = 0;
var window = {innerHeight:600, scrollY:0, scrollBy:function(dx, dy){ __scrolls++; window.scrollY += dy; }};
var document = {
  readyState:"complete", addEventListener:function(){},
  documentElement:{scrollHeight:1200}, body:{scrollHeight:1200},
  querySelector:function(){return null;},
  querySelectorAll:function(s){
    if (s === ".DyCareLiveListCover, .DyCareLiveRecord") return [{href:"https://www.douyu.com/1001", closest:function(){return null;}, matches:function(){return false;}, querySelector:function(){return {textContent:""};}, querySelectorAll:function(){return [{href:"https://www.douyu.com/1001"}];}}];
    if (s === ".DyCareLiveListCover a[href], .DyCareLiveRecord a[href]") return [{href:"https://www.douyu.com/1001"}];
    if (s === "button, a, li") return [];
    return [];
  }
};
`
	vm := goja.New()
	if _, err := vm.RunString(setup + "\n(function(){\n" + followCaptureScript + "\n})();"); err != nil {
		t.Fatal(err)
	}
	clock := 1000
	var last map[string]any
	for i := 0; i < 10; i++ {
		clock += 600
		last = testGojaFollowSync(t, vm, clock)
		if done, _ := last["done"].(bool); done {
			break
		}
	}
	if done, _ := last["done"].(bool); !done || last["reason"] != "stale" {
		t.Fatalf("斗鱼滚底未收敛：%+v", last)
	}
	scrolls, err := vm.RunString("__scrolls")
	if err != nil {
		t.Fatal(err)
	}
	if scrolls.ToInteger() < 3 {
		t.Fatalf("斗鱼应滚动多轮后收敛，实际 %d 次", scrolls.ToInteger())
	}
}

func TestFollowAutoSyncSavesLoginAndAdvances(t *testing.T) {
	a := polishApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &followImport{
		source:        platforms.Bilibili,
		ctx:           ctx,
		selected:      map[string]*ui.Signal[bool]{},
		pollInterval:  time.Millisecond,
		loginInterval: time.Millisecond,
		dispatch:      func(fn func()) { fn() },
	}
	var cookieCalls atomic.Int32
	f.cookiesFn = func() ([]accounts.Cookie, error) {
		if cookieCalls.Add(1) == 1 {
			return nil, nil
		}
		return []accounts.Cookie{{Name: "SESSDATA", Value: "fresh", Domain: ".bilibili.com", Path: "/", Secure: true}}, nil
	}
	var saved []accounts.Cookie
	saveCalls := 0
	f.saveLoginFn = func(p platforms.Platform, cookies []accounts.Cookie) error {
		saved = append([]accounts.Cookie(nil), cookies...)
		saveCalls++
		return nil
	}
	var navs []string
	f.navigateFn = func(u string) { navs = append(navs, u) }
	var probeCalls atomic.Int32
	f.probeFn = func() (followSnapshot, error) {
		n := probeCalls.Add(1)
		if n == 1 {
			return followSnapshot{Status: "ready", CurrentPage: 1, TotalPage: 2, Captured: 1, Platform: "bilibili", Read: followReadRooms(platforms.Bilibili, 1, "甲", 1, 0)}, nil
		}
		return followSnapshot{Status: "ready", CurrentPage: 2, TotalPage: 2, Captured: 2, Done: true, Reason: "complete", Platform: "bilibili", Read: followReadRooms(platforms.Bilibili, 2, "乙", 2, 0)}, nil
	}
	events := make(chan followProgress, 32)
	f.onProgress = func(p followProgress) { events <- p }
	f.startAutoSync(a, followPhaseLogin, "")
	deadline := time.After(3 * time.Second)
	var last followProgress
	for done := false; !done; {
		select {
		case last = <-events:
			done = last.Phase == followPhasePreview
		case <-deadline:
			t.Fatalf("自动同步未完成，最后进度：%+v", last)
		}
	}
	if saveCalls != 1 || len(saved) != 1 || saved[0].Name != "SESSDATA" || saved[0].Value != "fresh" {
		t.Fatalf("登录 Cookie 未自动保存：calls=%d saved=%+v", saveCalls, saved)
	}
	if len(navs) != 1 || navs[0] != followURL(platforms.Bilibili) {
		t.Fatalf("登录后应跳转关注页：%v", navs)
	}
	if len(f.rooms) != 2 || f.rooms[0].ID != "1" || f.rooms[1].ID != "2" || !f.preview {
		t.Fatalf("自动同步未收集全部页房间：%+v preview=%v", f.rooms, f.preview)
	}
	if last.Discovered != 2 || last.Captured != 2 || last.CurrentPage != 2 || !last.LoggedIn {
		t.Fatalf("进度快照字段不对：%+v", last)
	}
}

// followReadRooms 构造一次同步结果的测试辅助。
func followReadRooms(p platforms.Platform, id int, anchor string, captured, skipped int) followRead {
	idStr := strconv.Itoa(id)
	return followReadRows(p, []followPageRow{{ID: idStr, Anchor: anchor}}, captured, 1, skipped)
}

func TestFollowAutoSyncExpiredLoginFallsBack(t *testing.T) {
	a := polishApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &followImport{
		source:        platforms.Douyu,
		ctx:           ctx,
		selected:      map[string]*ui.Signal[bool]{},
		pollInterval:  time.Millisecond,
		loginInterval: time.Millisecond,
		dispatch:      func(fn func()) { fn() },
	}
	var cookieValue atomic.Value
	cookieValue.Store("stale")
	f.cookiesFn = func() ([]accounts.Cookie, error) {
		return []accounts.Cookie{{Name: "acf_auth", Value: cookieValue.Load().(string), Domain: ".douyu.com", Path: "/", Secure: true}}, nil
	}
	var saved []accounts.Cookie
	saveCalls := 0
	f.saveLoginFn = func(p platforms.Platform, cookies []accounts.Cookie) error {
		saved = append([]accounts.Cookie(nil), cookies...)
		saveCalls++
		return nil
	}
	var navs []string
	f.navigateFn = func(u string) { navs = append(navs, u) }
	var loggedIn atomic.Bool
	f.probeFn = func() (followSnapshot, error) {
		if !loggedIn.Load() {
			return followSnapshot{Status: "login", Reason: "need-login", Platform: "douyu"}, nil
		}
		return followSnapshot{Status: "ready", Done: true, Reason: "complete", CurrentPage: 1, TotalPage: 1, Captured: 1, Platform: "douyu", Read: followReadRooms(platforms.Douyu, 1001, "甲", 1, 0)}, nil
	}
	events := make(chan followProgress, 32)
	f.onProgress = func(p followProgress) { events <- p }
	f.startAutoSync(a, followPhaseSyncing, "")
	deadline := time.After(3 * time.Second)
	sawLogin := false
	for {
		select {
		case ev := <-events:
			if ev.Phase == followPhaseLogin {
				if sawLogin {
					t.Fatal("旧 Cookie 未更新前不应反复尝试同步")
				}
				sawLogin = true
				// 用户尚未重新登录：短暂等待后确认没有自动再触发保存。
				time.Sleep(20 * time.Millisecond)
				if saveCalls != 0 {
					t.Fatal("旧登录 Cookie 不应被当作新登录保存")
				}
				cookieValue.Store("renewed")
				loggedIn.Store(true)
				continue
			}
			if ev.Phase == followPhasePreview {
				if saveCalls != 1 || len(saved) != 1 || saved[0].Value != "renewed" {
					t.Fatalf("重新登录后未保存新 Cookie：calls=%d saved=%+v", saveCalls, saved)
				}
				if len(navs) != 2 || navs[0] != platforms.Douyu.LoginURL() || navs[1] != followURL(platforms.Douyu) {
					t.Fatalf("登录失效回落或恢复跳转不对：%v", navs)
				}
				if len(f.rooms) != 1 || f.rooms[0].ID != "1001" {
					t.Fatalf("恢复后未同步到房间：%+v", f.rooms)
				}
				if !sawLogin {
					t.Fatal("未经过登录阶段")
				}
				return
			}
		case <-deadline:
			t.Fatalf("登录失效回落未完成，sawLogin=%v navs=%v", sawLogin, navs)
		}
	}
}

func TestFollowAutoSyncStopsOnCancel(t *testing.T) {
	a := polishApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	f := &followImport{
		source:       platforms.Bilibili,
		ctx:          ctx,
		selected:     map[string]*ui.Signal[bool]{},
		pollInterval: time.Millisecond,
		dispatch:     func(fn func()) { fn() },
	}
	var probes atomic.Int32
	f.probeFn = func() (followSnapshot, error) {
		probes.Add(1)
		return followSnapshot{Status: "ready", Platform: "bilibili"}, nil
	}
	events := make(chan followProgress, 64)
	f.onProgress = func(p followProgress) { events <- p }
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.runAutoSync(a, ctx, followPhaseSyncing, "")
	}()
	select {
	case <-events:
	case <-time.After(2 * time.Second):
		t.Fatal("自动同步未运行")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("取消后自动同步协程未退出")
	}
	stopped := probes.Load()
	time.Sleep(15 * time.Millisecond)
	if probes.Load() != stopped {
		t.Fatal("取消后仍在轮询页面")
	}
}

func TestParseFollowSnapshotMergesRows(t *testing.T) {
	raw := `{"status":"ready","done":true,"reason":"complete","loggedIn":true,"currentPage":2,"totalPage":2,"captured":2,"platform":"douyu","cards":2,"skipped":0,"rows":[{"id":"123","anchor":" 甲 "},{"id":"456","anchor":""}]}`
	snap, err := parseFollowSnapshot(platforms.Douyu, raw)
	if err != nil {
		t.Fatal(err)
	}
	if !snap.Done || snap.Reason != "complete" || len(snap.Read.Rooms) != 2 || snap.Read.Rooms[0].Anchor != "甲" || snap.Read.Rooms[1].Anchor != "斗鱼 456" {
		t.Fatalf("快照解析不对：%+v", snap)
	}
	if _, err = parseFollowSnapshot(platforms.Douyu, "not json"); err == nil {
		t.Fatal("非法快照应报错")
	}
}
