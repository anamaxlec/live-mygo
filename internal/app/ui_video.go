//go:build darwin || windows

package app

import (
	"image"

	"github.com/egoist/mygo/ui"
	"live-mygo/internal/player"
)

// takeVideoFrame 在 UI 线程取走最新一帧，并释放上一帧缓冲。
func (a *app) takeVideoFrame() {
	if a.surface == nil {
		return
	}
	source, ok := a.surface.(player.FrameSource)
	if !ok {
		return
	}
	pix, w, h, stride, ok := source.TakeFrame()
	if !ok {
		return
	}
	img := &image.RGBA{Pix: pix, Stride: stride, Rect: image.Rect(0, 0, w, h)}
	if a.videoBitmap == nil {
		a.videoBitmap = ui.NewBitmap(img)
	} else {
		a.videoBitmap.Update(img)
	}
	if a.videoPix != nil {
		source.ReleaseFrame(a.videoPix)
	}
	a.videoPix = pix
}

func (a *app) bindVideoFrames() {
	win, surface := a.win, a.surface
	if _, ok := surface.(player.FrameSource); !ok {
		surface.SetFrameCallback(win.Invalidate)
		return
	}
	surface.SetFrameCallback(func() {
		// 监控室多路软渲同帧并发回调时只保留一个在途主线程任务，避免主队列积压。
		if !a.videoFramePending.CompareAndSwap(false, true) {
			return
		}
		win.Update(func() {
			a.videoFramePending.Store(false)
			if a.closing || a.surface != surface {
				return
			}
			first := a.videoBitmap == nil
			a.takeVideoFrame()
			if first && a.videoBitmap != nil {
				a.refreshUI()
			}
			// videoBitmap.Update 已标记图像重绘，win.Update 已请求绘制；不再 Invalidate 触发整窗重建。
		})
	})
}
