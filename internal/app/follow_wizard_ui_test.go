//go:build darwin || windows

package app

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"live-mygo/internal/accounts"
	"live-mygo/internal/platforms"
)

func wizardTester(a *app, f *followImport) *ui.Tester {
	return ui.NewTester(mountWizardView(a, f), 1120, 740)
}

func mountWizardView(a *app, f *followImport) func() {
	return func() { mountView(&f.panel, func() { a.applyTheme(); f.view(a) }) }
}

func TestFollowWizardSyncingShowsWebViewAndStatusBar(t *testing.T) {
	a := polishApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &followImport{
		source:   platforms.Bilibili,
		ctx:      ctx,
		selected: map[string]*ui.Signal[bool]{},
		testWeb:  &ui.TestWebView{},
		progress: followProgress{Phase: followPhaseSyncing, Platform: platforms.Bilibili, CurrentPage: 1, TotalPage: 4, Discovered: 12},
	}
	v := wizardTester(a, f)
	// 同步阶段：顶部一行极简状态栏 + 始终可见的 WebView，不再隐藏网页。
	for _, want := range []string{"正在同步哔哩哔哩关注…（第 1/4 页 · 已发现 12 位主播）", "先去勾选", "取消"} {
		if _, ok := v.Find(want); !ok {
			t.Fatalf("同步状态栏缺少 %q", want)
		}
	}
	for _, old := range []string{"读取本页", "保存登录", "自动滚动", "监听剪贴板", "旁路捕获", "查看网页", "收起网页"} {
		if _, ok := v.Find(old); ok {
			t.Fatalf("旧按钮或术语仍残留：%s", old)
		}
	}
	// 无结果时「先去勾选」处于禁用状态，点击不会切到预览页
	_ = v.Click("先去勾选")
	if f.progress.Phase != followPhaseSyncing || f.preview {
		t.Fatalf("尚无结果时先去勾选不应切到预览：phase=%v preview=%v", f.progress.Phase, f.preview)
	}

	// 回归：panel.refresh() 会重建 mountView 的 DynamicOn 分支，绝不能取消同步上下文。
	f.add([]platforms.Room{importRoom(platforms.Bilibili, "116", "甲")})
	f.panel.refresh()
	v.Frame()
	if ctx.Err() != nil {
		t.Fatal("刷新视图不应取消同步上下文（曾导致 about:blank 与 0 位主播）")
	}

	// 有结果后点击「先去勾选」停止后台同步并切到预览页。
	if err := v.Click("先去勾选"); err != nil {
		t.Fatal(err)
	}
	if f.progress.Phase != followPhasePreview || !f.preview || f.syncCancel != nil {
		t.Fatalf("先去勾选未停止同步并切到预览：phase=%v preview=%v", f.progress.Phase, f.preview)
	}

	// 登录态显示登录引导与「从链接 / 文件导入」次级入口
	f.progress.Phase = followPhaseLogin
	f.progress.Message = ""
	f.panel.refresh()
	v.Frame()
	if _, ok := v.Find("登录哔哩哔哩账号后将自动同步关注列表"); !ok {
		t.Fatal("登录阶段未显示引导文案")
	}
	if err := v.Click("从链接 / 文件导入"); err != nil {
		t.Fatal(err)
	}
	if f.progress.Phase != followPhaseManual {
		t.Fatal("登录页入口未切到 manual 阶段")
	}
	v.Frame()
	if u := v.Untracked(); len(u) != 0 {
		t.Fatalf("向导各阶段存在绑定外信号读取告警：%q", u)
	}
}

func TestFollowWizardPreviewDefaultsToNewOnlyAndImports(t *testing.T) {
	a := polishApp(t)
	existing := platforms.Room{Platform: platforms.Bilibili, ID: "100", Anchor: "老主播"}
	_ = a.library.Toggle(existing)
	f := &followImport{
		source:   platforms.Bilibili,
		selected: map[string]*ui.Signal[bool]{},
		progress: followProgress{Phase: followPhasePreview, Platform: platforms.Bilibili},
	}
	f.add([]platforms.Room{
		existing,
		importRoom(platforms.Bilibili, "200", "新主播甲"),
		importRoom(platforms.Bilibili, "300", "新主播乙"),
	})
	v := wizardTester(a, f)

	// 默认只看未关注的新主播：不显示已关注项的复选框，显示新主播与「显示已关注（1）」开关
	if _, ok := v.Find("导入 哔哩哔哩 100"); ok {
		t.Fatal("默认预览不应展示已关注主播复选框")
	}
	if _, ok := v.Find("导入 哔哩哔哩 200"); !ok {
		t.Fatal("默认预览应展示新主播")
	}
	if _, ok := v.Find("已选 2 位新主播"); !ok {
		t.Fatal("底部默认计数应为 2 位新主播")
	}

	// 打开「显示已关注」后可看到已关注项
	if err := v.Click("显示已关注（1）"); err != nil {
		t.Fatal(err)
	}
	f.panel.refresh()
	v.Frame()
	if _, ok := v.Find("已关注"); !ok {
		t.Fatal("开启显示已关注后未显示已关注项")
	}
	if err := v.Click("隐藏已关注（1）"); err != nil {
		t.Fatal(err)
	}

	// 取消勾选一位新主播后点击主按钮导入，只导入剩余 1 位
	f.selected["bilibili:300"].Set(false)
	v.Frame()
	if _, ok := v.Find("已选 1 位新主播"); !ok {
		t.Fatal("取消勾选后计数未更新")
	}
	refreshed := 0
	prevHook := followImportedRefresh
	followImportedRefresh = func(*app) { refreshed++ }
	defer func() { followImportedRefresh = prevHook }()

	// OnClick 末尾调用 f.win.Close()；测试无真实窗口，注入替换 OnClick 不便，直接验证 commitImport 语义 + 按钮触发（win 为 nil 时跳过关闭）。
	f.win = nil
	if err := v.Click("确认导入新主播"); err != nil {
		t.Fatal(err)
	}
	if refreshed != 1 || !a.library.Has(platforms.Room{Platform: platforms.Bilibili, ID: "200"}) || a.library.Has(platforms.Room{Platform: platforms.Bilibili, ID: "300"}) {
		t.Fatalf("导入结果不符：refreshed=%d favs=%+v", refreshed, a.library.Favorites)
	}
	if u := v.Untracked(); len(u) != 0 {
		t.Fatalf("预览阶段存在绑定外信号读取告警：%q", u)
	}
}

func TestFollowCookieFingerprintIgnoresTrackingCookies(t *testing.T) {
	base := []accounts.Cookie{
		{Name: "SESSDATA", Value: "expired-token", Domain: ".bilibili.com", Path: "/"},
	}
	withTracking := []accounts.Cookie{
		{Name: "SESSDATA", Value: "expired-token", Domain: ".bilibili.com", Path: "/"},
		{Name: "buvid3", Value: "track-1", Domain: ".bilibili.com", Path: "/"},
		{Name: "b_nut", Value: "1700000000", Domain: ".bilibili.com", Path: "/"},
	}
	fresh := []accounts.Cookie{
		{Name: "SESSDATA", Value: "fresh-token", Domain: ".bilibili.com", Path: "/"},
		{Name: "buvid3", Value: "track-1", Domain: ".bilibili.com", Path: "/"},
	}
	if followCookieFingerprint(platforms.Bilibili, base) != followCookieFingerprint(platforms.Bilibili, withTracking) {
		t.Fatal("新增追踪 Cookie 不应改变登录凭证指纹")
	}
	if followCookieFingerprint(platforms.Bilibili, base) == followCookieFingerprint(platforms.Bilibili, fresh) {
		t.Fatal("新的登录凭证 Cookie 应生成不同指纹")
	}
}

func TestFollowWizardRestartSyncCancelsPreviousRun(t *testing.T) {
	a := polishApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	tasks := make(chan func(), 64)
	var lateEvents atomic.Int32
	f := &followImport{
		source:        platforms.Bilibili,
		selected:      map[string]*ui.Signal[bool]{},
		ctx:           ctx,
		pollInterval:  2 * time.Millisecond,
		loginInterval: 2 * time.Millisecond,
		probeFn: func() (followSnapshot, error) {
			return followSnapshot{Status: "ready", CurrentPage: 1, TotalPage: 10, Platform: "bilibili", Read: followReadRooms(platforms.Bilibili, 1, "甲", 1, 0)}, nil
		},
		// 模拟生产 win.Update：投递到主线程任务队列，由测试线程串行执行，杜绝跨线程改 UI 状态。
		dispatch: func(fn func()) { tasks <- fn },
	}
	f.onProgress = func(followProgress) { lateEvents.Add(1) }
	f.startAutoSync(a, followPhaseSyncing, "")

	drainFor := func(d time.Duration) {
		deadline := time.After(d)
		for {
			select {
			case fn := <-tasks:
				fn()
			case <-deadline:
				return
			}
		}
	}
	drainFor(15 * time.Millisecond)
	if !f.autoSyncStarted || f.syncCancel == nil {
		t.Fatal("自动同步未正常启动")
	}
	// 在测试主线程触发 restartSync：先取消上一轮再开新轮
	f.restartSync(a)
	drainFor(15 * time.Millisecond)
	// 取消窗口 ctx 后，所有循环都应退出且不再产生进度写入
	cancel()
	time.Sleep(20 * time.Millisecond)
	drainFor(5 * time.Millisecond)
	before := lateEvents.Load()
	drainFor(10 * time.Millisecond)
	if lateEvents.Load() != before {
		t.Fatal("取消窗口 ctx 后同步循环未停止")
	}
	f.stopSyncRun()
	f.stopSyncRun()
}
