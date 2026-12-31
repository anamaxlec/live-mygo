//go:build darwin || windows

package app

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dop251/goja"
	"github.com/egoist/mygo/ui"
	"live-mygo/internal/platforms"
)

// 回归：B 站自动翻页接口返回业务错误（如 -412 风控/未登录）时，不能把分页元信息覆盖掉
// 并误判为 complete，导致只同步到第一页却显示完成。
func TestFollowSyncBiliAPIErrorDoesNotMarkComplete(t *testing.T) {
	setup := followSyncTestPrelude + `
var location = {origin:"https://link.bilibili.com", hostname:"link.bilibili.com", pathname:"/p/center/index", hash:"#/user-center/follow/1"};
var document = {readyState:"complete", addEventListener:function(){}, querySelector:function(){return null;}, querySelectorAll:function(){return [];}};
globalThis.fetch = function(input){
  var url = typeof input === "string" ? input : input.url;
  var m = url.match(/[?&]pn=(\d+)/);
  var page = m ? parseInt(m[1], 10) : 1;
  var body = page === 1
    ? {code:0, data:{list:[{roomid:101, uname:"甲"}], page:1, ps:1, total:3}}
    : {code:-412, message:"请求被拦截"};
  var text = JSON.stringify(body);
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
	clock := 1000
	var last map[string]any
	for i := 0; i < 16; i++ {
		clock += 500
		last = testGojaFollowSync(t, vm, clock)
		if done, _ := last["done"].(bool); done {
			break
		}
	}
	keys, err := vm.RunString("JSON.stringify(__mygoFollowCapture.keys)")
	if err != nil {
		t.Fatal(err)
	}
	if done, _ := last["done"].(bool); done && last["reason"] == "complete" {
		if !strings.Contains(keys.String(), "bilibili:102") || !strings.Contains(keys.String(), "bilibili:103") {
			t.Fatalf("接口出错却标记 complete 且缺少后续页数据：keys=%s snapshot=%+v", keys.String(), last)
		}
	}
}

// 回归：点「先去勾选」取消同步后，旧循环已排队的进度回调不能把界面改回 syncing。
func TestFollowAutoSyncStaleProgressIgnoredAfterStop(t *testing.T) {
	a := polishApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tasks := make(chan func(), 64)
	var probes atomic.Int32
	f := &followImport{
		source:        platforms.Bilibili,
		selected:      map[string]*ui.Signal[bool]{},
		ctx:           ctx,
		pollInterval:  time.Hour,
		loginInterval: time.Hour,
		probeFn: func() (followSnapshot, error) {
			probes.Add(1)
			return followSnapshot{Status: "ready", CurrentPage: 1, TotalPage: 5, Platform: "bilibili", Read: followReadRooms(platforms.Bilibili, 1, "甲", 1, 0)}, nil
		},
		dispatch: func(fn func()) { tasks <- fn },
	}
	f.startAutoSync(a, followPhaseSyncing, "")
	var queued func()
	deadline := time.After(2 * time.Second)
	for queued == nil {
		select {
		case queued = <-tasks:
		case <-deadline:
			t.Fatal("未等到 updateProgress 投递")
		}
	}
	// 模拟点击「先去勾选」：取消同步并切到预览
	f.stopSyncRun()
	f.progress.Phase = followPhasePreview
	f.progress.Message = ""
	f.preview = true
	queued()
	if f.progress.Phase != followPhasePreview {
		t.Fatalf("点击「先去勾选」后被旧进度回调改回 %q", f.progress.Phase)
	}
}
