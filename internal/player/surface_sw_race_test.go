//go:build darwin || windows

package player

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// 并发 publish / SetFrameCallback / Close 不应产生数据竞争或回调重入死锁。
func TestSoftwareSurfaceFrameCallbackRace(t *testing.T) {
	s := newSoftwareSurface()
	s.resize(640, 360)

	var callbacks atomic.Int64
	callback := func() {
		callbacks.Add(1)
		_ = s.Metrics()
		if pix, w, h, _, ok := s.TakeFrame(); ok {
			_ = pix[:w*h]
			s.ReleaseFrame(pix)
		}
	}
	s.SetFrameCallback(callback)

	var wg sync.WaitGroup
	stop := make(chan struct{})

	// 多路并发 publish
	for p := 0; p < 4; p++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				pix := make([]byte, 320*180*4)
				pix[0] = byte(id + i)
				s.publish(pix, 320, 180, 320*4)
			}
		}(p)
	}

	// 反复替换回调
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 300; i++ {
			select {
			case <-stop:
				return
			default:
			}
			s.SetFrameCallback(callback)
			time.Sleep(time.Microsecond)
		}
	}()

	// 周期性 Close（幂等清理回调与缓冲）再重新挂载回调
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			select {
			case <-stop:
				return
			default:
			}
			s.Close()
			s.SetFrameCallback(callback)
			time.Sleep(50 * time.Microsecond)
		}
	}()

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		close(stop)
		t.Fatal("并发 publish/SetFrameCallback/Close 超时（疑似死锁）")
	}
	close(stop)

	// 验证 Close 后不再触发回调，且 publish 本身仍安全
	s.Close()
	before := callbacks.Load()
	pix, _, _, _, _ := s.TakeFrame()
	if pix != nil {
		s.ReleaseFrame(pix)
	}
	s.publish(make([]byte, 16*16*4), 16, 16, 64)
	time.Sleep(20 * time.Millisecond)
	if got := callbacks.Load(); got != before {
		t.Fatalf("Close 后回调仍被调用: before=%d after=%d", before, got)
	}
	if m := s.Metrics(); m.RenderedFrames == 0 {
		t.Fatal("RenderedFrames 应记录已发布的帧")
	}
}
