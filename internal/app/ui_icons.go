//go:build darwin || windows

package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
	appassets "live-mygo/assets"
)

func lucide(name string) *ui.SVG {
	data, err := appassets.Files.ReadFile("icons/" + name + ".svg")
	if err != nil {
		panic(err)
	}
	return ui.MustParseSVG(data)
}

func filledHeart() *ui.SVG {
	data, _ := appassets.Files.ReadFile("icons/heart.svg")
	return ui.MustParseSVG([]byte(strings.Replace(string(data), `fill="none"`, `fill="currentColor"`, 1)))
}

var (
	iconTV              = lucide("tv-minimal-play")
	iconHome            = ui.MustParseSVG([]byte(`<svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m3 10 9-7 9 7v10a1 1 0 0 1-1 1h-5v-7H9v7H4a1 1 0 0 1-1-1Z"/></svg>`))
	iconSidebar         = lucide("panel-left")
	iconMonitor         = lucide("layout-grid")
	iconImmersive       = lucide("panel-top-close")
	iconPlus            = lucide("plus")
	iconPanelRight      = lucide("panel-right")
	iconFish            = lucide("fish")
	iconHeart           = lucide("heart")
	iconHeartFilled     = filledHeart()
	iconHistory         = lucide("clock-3")
	iconSearch          = lucide("search")
	iconPerson          = lucide("user-round")
	iconChevron         = lucide("chevron-right")
	iconChevronDown     = lucide("chevron-down")
	iconBack            = lucide("chevron-left")
	iconRefresh         = lucide("rotate-cw")
	iconVolume          = lucide("volume-2")
	iconMuted           = lucide("volume-x")
	iconFullscreen      = lucide("maximize")
	iconExitFullscreen  = lucide("minimize")
	iconCompanion       = ui.MustParseSVG([]byte(`<svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="4" width="18" height="16" rx="2"/><rect x="12" y="12" width="7" height="5" rx="1" fill="currentColor" stroke="none"/></svg>`))
	iconClose           = lucide("x")
	iconLink            = lucide("link")
	iconSignal          = lucide("signal")
	iconSettings        = lucide("settings-2")
	iconTune            = ui.MustParseSVG([]byte(`<svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><line x1="4" x2="4" y1="21" y2="14"/><line x1="4" x2="4" y1="10" y2="3"/><line x1="12" x2="12" y1="21" y2="12"/><line x1="12" x2="12" y1="8" y2="3"/><line x1="20" x2="20" y1="21" y2="16"/><line x1="20" x2="20" y1="12" y2="3"/><line x1="2" x2="6" y1="14" y2="14"/><line x1="10" x2="14" y1="8" y2="8"/><line x1="18" x2="22" y1="16" y2="16"/></svg>`))
	iconChatStyle       = ui.MustParseSVG([]byte(`<svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 6h18"/><path d="M7 12h10"/><path d="M10 18h4"/></svg>`))
	iconSleep           = ui.MustParseSVG([]byte(`<svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z"/></svg>`))
	iconGrip            = ui.MustParseSVG([]byte(`<svg width="24" height="24" viewBox="0 0 24 24" fill="currentColor"><circle cx="9" cy="6" r="1.4"/><circle cx="15" cy="6" r="1.4"/><circle cx="9" cy="12" r="1.4"/><circle cx="15" cy="12" r="1.4"/><circle cx="9" cy="18" r="1.4"/><circle cx="15" cy="18" r="1.4"/></svg>`))
	iconExternal        = lucide("external-link")
	iconMore            = lucide("ellipsis")
	iconChat            = lucide("message-square")
	iconDanmaku         = lucide("captions")
	iconSwap            = ui.MustParseSVG([]byte(`<svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4 8h16m-4-4 4 4-4 4M20 16H4m4-4-4 4 4 4"/></svg>`))
	iconDanmakuOff      = lucide("captions-off")
	iconPanelRightOpen  = lucide("panel-right-open")
	iconPanelRightClose = lucide("panel-right-close")
	iconCheck           = lucide("check")
	iconPlay            = ui.MustParseSVG([]byte(`<svg width="24" height="24" viewBox="0 0 24 24"><path d="M7 4.6c0-.7.8-1.1 1.4-.7l12 7.4c.5.3.5 1.1 0 1.4l-12 7.4c-.6.4-1.4 0-1.4-.7Z" fill="currentColor"/></svg>`))
	iconPause           = ui.MustParseSVG([]byte(`<svg width="24" height="24" viewBox="0 0 24 24"><rect x="5" y="4" width="5" height="16" rx="1.2" fill="currentColor"/><rect x="14" y="4" width="5" height="16" rx="1.2" fill="currentColor"/></svg>`))
	iconStop            = ui.MustParseSVG([]byte(`<svg width="24" height="24" viewBox="0 0 24 24"><rect x="6" y="6" width="12" height="12" rx="2" fill="currentColor"/></svg>`))
)
