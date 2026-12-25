//go:build darwin || windows

package app

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"live-mygo/internal/platforms"
)

func TestPopoverFadesInOutAndCanReverseWithoutJump(t *testing.T) {
	open := ui.NewSignal(false)
	tester := ui.NewTester(func() {
		c := ui.Current()
		c.Root().Style(s.Background(s.Hex("#ffffff")))
		anchor := ui.Button("锚点").Style(s.Width(80), s.Height(30))
		popoverSignal(anchor, open, false, func(panel ui.Element) {
			panel.Style(s.Width(180), s.Height(100), s.Background(s.Hex("#000000"))).Label("测试浮层")
		})
	}, 400, 300)
	open.Set(true)
	tester.Frame()
	tester.Advance(80 * time.Millisecond)
	r, ok := tester.Find("测试浮层")
	if !ok {
		t.Fatal("打开时未保留浮层")
	}
	x, y := int(r.X+r.W/2), int(r.Y+r.H/2)
	half := tester.Image().RGBAAt(x, y).R
	if half == 0 || half == 255 {
		t.Fatal("打开直接跳到终态，没有淡入", half)
	}
	tester.Advance(200 * time.Millisecond)
	if tester.Image().RGBAAt(x, y).R != 0 {
		t.Fatal("浮层没有完成淡入")
	}
	open.Set(false)
	tester.Frame()
	tester.Advance(60 * time.Millisecond)
	// Advance 的最后一帧可能早于时钟终点；在同一时刻比较反向前后。
	tester.Frame()
	fading := tester.Image().RGBAAt(x, y).R
	if fading == 0 || fading == 255 {
		t.Fatal("关闭没有保留中间帧", fading)
	}
	open.Set(true)
	tester.Frame()
	if now := tester.Image().RGBAAt(x, y).R; now != fading {
		t.Fatalf("反向打断时透明度跳变：%d -> %d", fading, now)
	}
	tester.Advance(200 * time.Millisecond)
	open.Set(false)
	tester.Frame()
	tester.Advance(250 * time.Millisecond)
	if _, ok := tester.Find("测试浮层"); ok || tester.FrameRequested() {
		t.Fatal("浮层退出后仍占位或仍要求动画帧")
	}
}

func TestQuickSearchAnimatesAndReleasesFocusAfterExit(t *testing.T) {
	a := polishApp(t)
	a.page, a.focusMode, a.shown = "player", true, true
	a.targetRoom = platforms.Room{Platform: platforms.Bilibili, ID: "6"}
	a.stream = &platforms.Stream{Room: a.targetRoom}
	a.stats.Paused = true
	tester := ui.NewTester(func() { c := ui.Current(); a.view(); c.Root().Style(s.Background(s.Hex("#000000"))) }, 1180, 780)
	tester.Click("直播画面，双击切换全屏")
	tester.Key(ui.Cmd, ui.KeyL)
	tester.Advance(80 * time.Millisecond)
	if _, ok := tester.Find("快捷搜索内容"); !ok {
		t.Fatal("搜索打开过渡丢失输入框")
	}
	tester.Advance(200 * time.Millisecond)
	r, _ := tester.Find("快捷搜索直播")
	x, y := int(r.X+r.W/2), int(r.Y+14)

	tester.Type("当前草稿")
	tester.Key(0, ui.KeyEscape)
	tester.Advance(60 * time.Millisecond)
	if fade := tester.Image().RGBAAt(x, y).R; fade == 0 || fade == 255 {
		t.Fatal("搜索关闭没有退出过渡", fade)
	}
	tester.Advance(250 * time.Millisecond)
	if _, ok := tester.Find("快捷搜索直播"); ok || !tester.Focused("直播画面，双击切换全屏") || !a.stats.Paused {
		t.Fatal("退出后未还原焦点或改变了播放状态")
	}
}

func TestConnectionInformationOnlyAppearsInsidePanel(t *testing.T) {
	a := polishApp(t)
	a.page, a.focusMode = "player", true
	a.targetRoom = platforms.Room{Platform: platforms.Douyu, ID: "1"}
	a.status = "房间未开播"
	a.chatStatus = "等待直播间连接"
	tester := ui.NewTester(a.view, 1180, 780)
	if _, ok := tester.Find("等待直播间连接"); ok {
		t.Fatal("底部或空状态仍重复显示连接提示")
	}
	if _, ok := tester.Find("解析房间：房间未开播"); !ok {
		t.Fatal("连接面板未保留失败原因")
	}
	a.shown = true
	a.chatRoomKey = roomKey(a.targetRoom)
	a.chatStatus = "弹幕连接失败"
	a.refreshUI()
	tester.Frame()
	if _, ok := tester.Find("连接弹幕：弹幕连接失败"); !ok {
		t.Fatal("视频已播放后，弹幕连接失败没有留在面板中")
	}
	if _, ok := tester.Find("重新连接弹幕"); !ok {
		t.Fatal("弹幕连接失败缺少面板内重试")
	}
	a.chatStatus = "已连接"
	a.refreshUI()
	tester.Frame()
	tester.Advance(250 * time.Millisecond)
	if _, ok := tester.Find("直播间连接状态"); ok {
		t.Fatal("全部连接完成后没有收起面板")
	}
}

func TestReducedMotionDoesNotKeepClosingPopover(t *testing.T) {
	open := ui.NewSignal(false)
	tester := ui.NewTester(func() {
		anchor := ui.Button("锚点")
		popoverSignal(anchor, open, false, func(panel ui.Element) {
			panel.Style(s.Width(100), s.Height(60)).Label("测试浮层")
		})
	}, 300, 240)
	tester.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 1})
	open.Set(true)
	tester.Frame()
	open.Set(false)
	tester.Frame()
	if _, ok := tester.Find("测试浮层"); ok {
		t.Fatal("减少动态效果设置仍等待浮层移动")
	}
}

func TestCookieDisclosureMovesFooterWithForm(t *testing.T) {
	a := polishApp(t)
	a.settings.tab = settingsAccounts
	view := ui.NewTester(a.settingsView, 820, 960)
	const footer = "Cookie 加密保存在此设备。"
	start, found := view.Find(footer)
	if !found {
		t.Fatal("未找到账号页说明")
	}
	if err := view.Click("导入已有 Cookie"); err != nil {
		t.Fatal(err)
	}
	view.Advance(80 * time.Millisecond)
	mid, _ := view.Find(footer)
	view.Advance(160 * time.Millisecond)
	end, _ := view.Find(footer)
	if !(start.Y < mid.Y && mid.Y < end.Y) {
		t.Fatalf("说明没有随表单高度一起移动：%.1f -> %.1f -> %.1f", start.Y, mid.Y, end.Y)
	}
	if err := view.Click("导入已有 Cookie"); err != nil {
		t.Fatal(err)
	}
	view.Advance(230 * time.Millisecond)
	closed, _ := view.Find(footer)
	if _, ok := view.Find("手动导入 Cookie"); ok || closed.Y != start.Y {
		t.Fatal("收起后仍保留表单或额外占位")
	}
}
