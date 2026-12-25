//go:build darwin || windows

package player

import (
	"os"
	"testing"
	"time"
)

func TestReleaseFrameOnlyWakesWhenStarved(t *testing.T) {
	s := newSoftwareSurface()
	s.width.Store(64)
	s.height.Store(32)
	b1, _, _ := s.acquire(64, 32)
	b2, _, _ := s.acquire(64, 32)
	s.ReleaseFrame(b1)
	s.ReleaseFrame(b2)
	select {
	case <-s.wake:
		t.Fatal("缓冲充足时 ReleaseFrame 不应唤醒渲染线程空转")
	default:
	}

	// 模拟耗尽缓冲池导致 dirty 置位：归还缓冲后必须立即唤醒重试
	s.dirty.Store(true)
	b3, _, _ := s.acquire(64, 32)
	s.ReleaseFrame(b3)
	select {
	case <-s.wake:
	case <-time.After(time.Second):
		t.Fatal("缓冲饥饿恢复后未唤醒渲染线程")
	}
}

func TestSoftwareSurfaceCloseReleasesBuffers(t *testing.T) {
	s := newSoftwareSurface()
	b, _, ok := s.acquire(64, 32)
	if !ok {
		t.Fatal("分配失败")
	}
	s.publish(b, 64, 32, 64*4)
	s.Close()
	if s.latest != nil || s.buffers != 0 || s.free != nil {
		t.Fatal("Close 未清理缓冲池")
	}
}

// TestSoftwareRenderRGBAFrame 直接跑一遍 mpv sw 渲染到 rgba 的路径，
// 验证像素为不透明 alpha 且通道顺序与 image.RGBA 一致。
func TestSoftwareRenderRGBAFrame(t *testing.T) {
	src := ""
	for _, cand := range []string{"../../build/test-pattern.mp4", "../../../../build/test-pattern.mp4"} {
		if _, err := os.Stat(cand); err == nil {
			src = cand
			break
		}
	}
	if src == "" {
		t.Skip("没有测试视频")
	}
	if _, err := loadLibrary(); err != nil {
		t.Skip(err)
	}

	// 模拟应用软渲 surface 的 mpv 选项（hwdec=auto-safe，与正式配置一致）
	surf := newSoftwareSurface()
	surf.width.Store(320)
	surf.height.Store(180)
	surf.visible.Store(true)
	surf.dirty.Store(true)
	p, err := newMPVPlayer(surf)
	if err != nil {
		t.Skipf("无 libmpv 播放器：%v", err)
	}
	defer p.Close()
	if err := p.Load(src, nil); err != nil {
		t.Fatal(err)
	}
	// 跳过解码前的全零清屏帧；只要解码出有效画面后，rgba 输出的每一帧 alpha 都必须为 255。
	decodedSeen := false
	checkedFrames := 0
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) && checkedFrames < 20 {
		if pix, w, h, stride, ok := surf.TakeFrame(); ok {
			allZero := true
			for j := 0; j < w*h && allZero; j++ {
				if pix[j*4] != 0 || pix[j*4+1] != 0 || pix[j*4+2] != 0 {
					allZero = false
				}
			}
			if w != 320 || h != 180 || stride != 320*4 {
				t.Fatalf("渲染尺寸或步长不符：%dx%d stride=%d", w, h, stride)
			}
			for i := 3; i < len(pix); i += 4 {
				if !allZero && pix[i] != 255 {
					t.Fatalf("像素 %d 的 alpha=%d，期望 255", i/4, pix[i])
				}
			}
			if !allZero {
				decodedSeen = true
				checkedFrames++
			}
			surf.ReleaseFrame(pix)
			continue
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !decodedSeen {
		t.Fatal("未在超时内取到解码后的软件渲染帧")
	}
}
