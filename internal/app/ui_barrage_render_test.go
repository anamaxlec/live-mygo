//go:build darwin || windows

package app

import (
	"context"
	"path/filepath"
	"testing"

	s "github.com/egoist/mygo/style"
	"live-mygo/internal/library"
)

// 字图栅格化必须排在主线程窗口处理器里执行，不能在调用方或后台 goroutine
// 直接调用 ui.Render：MyGo 1.0 的 ui.Render 会改动全局上下文栈，与窗口并发会崩溃。
func TestCaptionSpriteRenderScheduledOnMainThread(t *testing.T) {
	state, err := library.Load(filepath.Join(t.TempDir(), "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var posted []func()
	a := &app{ctx: ctx, captionPost: func(fn func()) { posted = append(posted, fn) }}
	sprite := a.captionSprite("测试弹幕 Aa", 160, 40, s.Hex("#ffffff"), state.Preferences)
	if sprite.bitmap.Load() != nil {
		t.Fatal("字图不应在调用方线程同步渲染")
	}
	if len(posted) != 1 {
		t.Fatalf("应只调度一次主线程渲染，实际 %d 次", len(posted))
	}
	posted[0]()
	if sprite.bitmap.Load() == nil {
		t.Fatal("主线程回调执行后字图仍未生成")
	}
	if len(posted) != 1 || a.captionScheduled {
		t.Fatalf("队列已空不应重复调度空回调: posted=%d scheduled=%v", len(posted), a.captionScheduled)
	}
}

func TestCaptionSpritePixelsAreTransparentWithInk(t *testing.T) {
	state, err := library.Load(filepath.Join(t.TempDir(), "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	img := renderCaptionImage("测试 Aa", 160, 40, s.Hex("#ffffff"), state.Preferences)
	if img == nil || img.Rect.Empty() {
		t.Fatal("字图像素为空")
	}
	if c := img.RGBAAt(img.Rect.Min.X, img.Rect.Min.Y); c.A != 0 {
		t.Fatalf("字图边角应为透明，实际 %+v", c)
	}
	ink := false
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y && !ink; y++ {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			if img.RGBAAt(x, y).A > 0 {
				ink = true
				break
			}
		}
	}
	if !ink {
		t.Fatal("字图没有绘制出文字像素")
	}
}

// 刷屏重复弹幕复用同一 sprite 与已入队任务，不重复栅格化；clearFlyingChat 清空队列与缓存且不丢后续调度。
func TestCaptionSpriteCacheAndClearFlyingChat(t *testing.T) {
	state, err := library.Load(filepath.Join(t.TempDir(), "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var posted []func()
	a := &app{ctx: ctx, captionPost: func(fn func()) { posted = append(posted, fn) }}

	s1 := a.captionSprite("666", 100, 40, s.Hex("#ffffff"), state.Preferences)
	s2 := a.captionSprite("666", 120, 44, s.Hex("#ffffff"), state.Preferences)
	s3 := a.captionSprite("666", 100, 40, s.Hex("#ff0000"), state.Preferences)
	if s1 != s2 {
		t.Fatal("同 text/color/style 的重复弹幕应复用缓存的 sprite")
	}
	if s1 == s3 {
		t.Fatal("不同 color 不应命中同一缓存")
	}
	if len(a.captionJobs) != 2 || len(posted) != 1 {
		t.Fatalf("缓存命中不应重复入队: jobs=%d posted=%d", len(a.captionJobs), len(posted))
	}

	// 切房/清空弹幕：清空未消费的任务与缓存，但保留 captionScheduled 由已在途的 drain 自然复位。
	a.clearFlyingChat()
	if len(a.captionJobs) != 0 || len(a.captionCache) != 0 {
		t.Fatal("clearFlyingChat 应清空待渲染队列与缓存")
	}
	s4 := a.captionSprite("新房间弹幕", 100, 40, s.Hex("#ffffff"), state.Preferences)
	if len(a.captionJobs) != 1 {
		t.Fatal("清空后新弹幕应能正常入队")
	}
	for len(posted) > 0 {
		fn := posted[0]
		posted = posted[1:]
		fn()
	}
	if a.captionScheduled || len(a.captionJobs) != 0 {
		t.Fatalf("drain 排空后状态未复位: scheduled=%v jobs=%d", a.captionScheduled, len(a.captionJobs))
	}
	if s4.bitmap.Load() == nil {
		t.Fatal("清空后入队的弹幕字图应已被 drain 渲染")
	}
	// 缓存仍有效时直接返回已渲染 sprite，不再入队
	if got := a.captionSprite("新房间弹幕", 100, 40, s.Hex("#ffffff"), state.Preferences); got != s4 || len(a.captionJobs) != 0 {
		t.Fatal("已渲染缓存应直接复用且不入队")
	}
	// 关闭窗口后 drain 应同时清理队列与缓存，且后续调用不再入队或调度
	a.captionSprite("关闭前弹幕", 100, 40, s.Hex("#ffffff"), state.Preferences)
	a.closing = true
	for len(posted) > 0 {
		fn := posted[0]
		posted = posted[1:]
		fn()
	}
	if a.captionScheduled || len(a.captionJobs) != 0 || len(a.captionCache) != 0 {
		t.Fatalf("closing 清理不完整: scheduled=%v jobs=%d cache=%d", a.captionScheduled, len(a.captionJobs), len(a.captionCache))
	}
	a.captionSprite("关闭后弹幕", 100, 40, s.Hex("#ffffff"), state.Preferences)
	if len(posted) != 0 || len(a.captionJobs) != 0 || len(a.captionCache) != 0 {
		t.Fatal("closing 后不应再入队、缓存或调度渲染")
	}
}
