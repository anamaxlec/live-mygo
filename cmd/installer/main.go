// 为拖拽安装窗口生成 1x / 2x 背景，图标本身由 Finder 绘制。
package main

import (
	"image/png"
	"os"
	"path/filepath"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func main() {
	output := "build/installer"
	if err := os.MkdirAll(output, 0755); err != nil {
		panic(err)
	}
	arrow := ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 44 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M3 12h36M30 3l9 9-9 9"/></svg>`))
	for _, scale := range []float32{1, 2} {
		img := ui.Render(func() {
			c := ui.Current()
			c.Root().Style(s.Background(s.Hex("#FFFFFF")))
			ui.Row().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(35), s.Height(32), s.Justify(s.Center)).Children(func() {
				ui.Text("Live MyGo").Style(s.FontSize(23), s.FontWeight(600), s.TextColor(s.Hex("#292929")))
			})
			ui.Icon(arrow).Style(s.Position(s.Absolute), s.Left(298), s.Top(178), s.Width(44), s.Height(24), s.TextColor(s.Hex("#B0B0B0")))
			ui.Row().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(310), s.Height(24), s.Justify(s.Center)).Children(func() {
				ui.Text("拖入 Applications").Style(s.FontSize(13), s.TextColor(s.Hex("#808080")))
			})
		}, 640, 380, scale)
		name := "background.png"
		if scale == 2 {
			name = "background@2x.png"
		}
		f, err := os.Create(filepath.Join(output, name))
		if err != nil {
			panic(err)
		}
		if err = png.Encode(f, img); err != nil {
			f.Close()
			panic(err)
		}
		if err = f.Close(); err != nil {
			panic(err)
		}
	}
}
