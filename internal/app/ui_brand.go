//go:build darwin || windows

package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	appassets "live-mygo/assets"
	"live-mygo/internal/platforms"
)

func sourceSVG(name string) *ui.SVG {
	data, err := appassets.Files.ReadFile("platforms/" + name + ".svg")
	if err != nil {
		panic(err)
	}
	return ui.MustParseSVG(data)
}

var (
	logoBilibili = sourceSVG("bilibili")
	logoDouyu    = sourceSVG("douyu")
	logoHuya     = sourceSVG("huya")
	logoDouyin   = sourceSVG("douyin")
	logoQie      = sourceSVG("qie")
	logoFLive    = sourceSVG("flive")
)

func platformLogo(source platforms.Platform) *ui.SVG {
	switch source {
	case platforms.FLive:
		return logoFLive
	case platforms.Douyin:
		return logoDouyin
	case platforms.Qie:
		return logoQie
	case platforms.Bilibili:
		return logoBilibili
	case platforms.Douyu:
		return logoDouyu
	case platforms.Huya:
		return logoHuya
	default:
		return iconTV
	}
}

func sourceBadge(source platforms.Platform, compact bool) {
	c := ui.Current()
	p := colors(c.Theme())
	size, inset, logo := float32(30), float32(8), float32(23)
	if compact {
		size, inset, logo = 20, 4, 16
	}
	ui.Box().Key("source-badge").Style(s.Position(s.Absolute), s.Top(inset), s.Left(inset), s.Width(size), s.Height(size), s.Radius(size*.27), s.Align(s.Center), s.Justify(s.Center), s.Background(p.bg), s.BorderWidth(.5), s.BorderColor(p.line)).Label("来源：" + source.Name()).Tooltip(source.Name()).Children(func() {
		ui.Icon(platformLogo(source)).Style(s.Width(logo), s.Height(logo), s.TextColor(p.muted))
	})
}
