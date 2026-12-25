//go:build darwin || windows

package app

import (
	"fmt"
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func compactSelect(label string, value *string, choices []string, change func()) {
	c := ui.Current()
	p := colors(c.Theme())
	ui.Row().Style(s.Height(37), s.Padding(0, 3, 0, 3), s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.TextColor(p.text), s.Grow(1))
		selectValue(value, choices).Style(s.Width(140), s.Height(27), s.FontSize(11.5)).Label(label).OnChange(func() { change(); redraw() })
	})
}

func (a *app) barrageSettings(full ...bool) {
	c := ui.Current()
	expanded := len(full) > 0 && full[0]
	p := colors(c.Theme())
	if !expanded {
		ui.Row().Style(s.Padding(4, 3, 10, 3), s.Align(s.Center)).Children(func() {
			ui.Text("弹幕与画面").Style(s.FontSize(13), s.FontWeight(600), s.TextColor(p.text), s.Grow(1))
			a.recommendedStyleButton()
		})
	}

	if a.library == nil {
		return
	}
	prefs := a.library.Preferences
	tabInset := float32(8)
	tabHorizontalInset := float32(0)
	if expanded {
		tabInset = 0
		tabHorizontalInset = settingsTextInset - filterTabPad
	}
	ui.Row().Style(s.Gap(4), s.Padding(0, tabHorizontalInset, tabInset, tabHorizontalInset), s.Align(s.Center)).Children(func() {
		for i, label := range []string{"样式", "布局", "屏蔽"} {
			filterButton(label, a.danmakuTab == i).OnClick(func() {
				defer redraw()
				a.danmakuTab = i
			})
		}
		if expanded {
			ui.Box().Style(s.Grow(1))
			a.recommendedStyleButton()
		}
	})
	ui.Column().Key("barrage-tab-content").Style(s.Width(s.Fill), s.Overflow(s.Clip)).Children(func() {
		ui.Column().Key(a.danmakuTab).Style(s.Width(s.Fill)).Style(menuContentTransition.attributes()).Children(func() {
			if a.danmakuTab == 0 {
				ui.Box().Key("caption-style-preview").Style(s.Height(62), s.Width(s.Fill), s.Radius(10), s.Background(s.Hex("#24262c")), s.Margin(0, 0, 12, 0), s.Overflow(s.Clip)).Label("弹幕效果预览").Draw(func(p *ui.Painter, r ui.Rect) {
					w, h := spanSize(captionSpan("弹幕预览 Aa", prefs, s.Hex("#ffffff")))
					paintCaption(p, r.X+max(8, (r.W-w)/2), r.Y+(r.H-h)/2, "弹幕预览 Aa", captionColor(0xffffff, prefs.DanmakuColor), prefs)
				})
			}
			_, height := viewSize(c)
			divider := func() {
				if expanded {
					settingsDivider()
				}
			}
			content := func() {
				gap := float32(2)
				if expanded {
					gap = 0
				}
				ui.Column().Style(s.Gap(gap)).Children(func() {
					switch a.danmakuTab {
					case 0:
						font := "系统默认"
						labels, families := captionFontOptions()
						for i, family := range families {
							if family == prefs.DanmakuFont {
								font = labels[i]
							}
						}
						preferenceSelect(expanded, "字体", &font, labels, func() {
							for i, label := range labels {
								if font == label {
									next := a.library.Preferences
									next.DanmakuFont = families[i]
									a.savePreferences(next)
								}
							}
						})
						divider()
						weight := map[int]string{400: "常规", 500: "中等", 600: "加粗", 700: "粗体"}[prefs.DanmakuWeight]
						if weight == "" {
							weight = "加粗"
						}
						preferenceSelect(expanded, "字重", &weight, []string{"常规", "中等", "加粗", "粗体"}, func() {
							next := a.library.Preferences
							next.DanmakuWeight = map[string]int{"常规": 400, "中等": 500, "加粗": 600, "粗体": 700}[weight]
							a.savePreferences(next)
						})
						divider()
						preferenceSlider(expanded, "字号", prefs.DanmakuSize, 16, 48, fmt.Sprintf("%.0f", prefs.DanmakuSize), func(v float64) { next := a.library.Preferences; next.DanmakuSize = v; a.previewPreferences(next) })
						divider()
						color := prefs.DanmakuColor
						if color == "" {
							color = "平台颜色"
						}
						preferenceSelect(expanded, "文字颜色", &color, []string{"平台颜色", "白色", "暖黄", "浅蓝", "粉色"}, func() {
							next := a.library.Preferences
							next.DanmakuColor = color
							a.savePreferences(next)
						})
						divider()
						preferenceSlider(expanded, "描边", prefs.DanmakuStroke, 0, 3, fmt.Sprintf("%.1f px", prefs.DanmakuStroke), func(v float64) { next := a.library.Preferences; next.DanmakuStroke = v; a.previewPreferences(next) })
						divider()
						preferenceSlider(expanded, "不透明度", prefs.DanmakuOpacity, 20, 100, fmt.Sprintf("%.0f%%", prefs.DanmakuOpacity), func(v float64) { next := a.library.Preferences; next.DanmakuOpacity = v; a.previewPreferences(next) })
					case 1:
						fps := "流畅 · 60 fps"
						if prefs.DanmakuFPS <= 30 {
							fps = "省电 · 30 fps"
						} else if prefs.DanmakuFPS >= 120 {
							fps = "跟随屏幕"
						}
						preferenceSelect(expanded, "流畅度", &fps, []string{"省电 · 30 fps", "流畅 · 60 fps", "跟随屏幕"}, func() {
							next := a.library.Preferences
							next.DanmakuFPS = map[string]int{"省电 · 30 fps": 30, "流畅 · 60 fps": 60, "跟随屏幕": 120}[fps]
							a.savePreferences(next)
						})
						divider()
						preferenceSlider(expanded, "滚动速度", prefs.DanmakuSpeed, .5, 2, fmt.Sprintf("%.1f×", prefs.DanmakuSpeed), func(v float64) { next := a.library.Preferences; next.DanmakuSpeed = v; a.previewPreferences(next) })
						divider()
						preferenceSlider(expanded, "显示区域", prefs.DanmakuArea, .25, 1, fmt.Sprintf("%.0f%%", prefs.DanmakuArea*100), func(v float64) { next := a.library.Preferences; next.DanmakuArea = v; a.previewPreferences(next) })
						divider()
						preferenceSlider(expanded, "轨道行数", float64(prefs.DanmakuLines), 1, 16, fmt.Sprint(prefs.DanmakuLines), func(v float64) {
							next := a.library.Preferences
							next.DanmakuLines = int(math.Round(v))
							a.previewPreferences(next)
						})
						divider()
						preferenceSlider(expanded, "行距", prefs.DanmakuGap, 0, 24, fmt.Sprintf("%.0f px", prefs.DanmakuGap), func(v float64) { next := a.library.Preferences; next.DanmakuGap = v; a.previewPreferences(next) })
						divider()
						preferenceSlider(expanded, "上边距", prefs.DanmakuTop, 0, 100, fmt.Sprintf("%.0f px", prefs.DanmakuTop), func(v float64) { next := a.library.Preferences; next.DanmakuTop = v; a.previewPreferences(next) })
						divider()
						preferenceSlider(expanded, "下边距", prefs.DanmakuBottom, 0, 100, fmt.Sprintf("%.0f px", prefs.DanmakuBottom), func(v float64) { next := a.library.Preferences; next.DanmakuBottom = v; a.previewPreferences(next) })
						if expanded {
							settingsDivider()
						} else {
							ui.Box().Style(s.Height(1), s.Margin(9, 0, 9, 0), s.Background(p.line))
						}
						preferenceSwitch(expanded, "窗口跟随画面比例", prefs.FollowVideo, func(bool) { a.toggleFollowVideo() })
						divider()
						mode := a.fitMode
						if mode == "" {
							mode = "适应"
						}
						preferenceSelect(expanded, "画面比例", &mode, []string{"适应", "填满", "拉伸"}, func() {
							a.setFit(mode)
						})
					case 2:
						preferenceSwitch(expanded, "过滤画面重复弹幕", prefs.DanmakuMerge, func(v bool) { next := a.library.Preferences; next.DanmakuMerge = v; a.savePreferences(next) })
						divider()
						preferenceSwitch(expanded, "启用屏蔽规则", prefs.FilterEnabled, func(v bool) {
							next := a.library.Preferences
							next.FilterEnabled = v
							a.savePreferences(next)
							a.clearFlyingChat()
						})
						divider()
						preferenceSwitch(expanded, "过滤重复消息", prefs.FilterDuplicates, func(v bool) { next := a.library.Preferences; next.FilterDuplicates = v; a.savePreferences(next) })
						divider()
						preferenceAction(expanded, "关键词与用户屏蔽").OnClick(func() {
							defer redraw()
							a.danmakuOpen = false
							a.filterWindow()
						})
					}
				})
			}
			if expanded {
				settingsGroup("", content)
			} else {
				ui.ScrollView().Key(a.danmakuTab).Style(s.MaxHeight(max(100, min(390, height-240)))).Children(content)
				ui.Button("全部画面弹幕设置").Style(s.Width(s.Fill), s.Height(29), s.FontSize(11.5), s.Margin(8, 0, 0, 0)).OnClick(func() {
					defer redraw()
					a.danmakuOpen = false
					a.settingsWindow(settingsBarrage)
				})
			}
		})
	})
}

// recommendedStyleButton 是次要操作，跟随内容列右缘而不是占用页面标题栏。
func (a *app) recommendedStyleButton() {
	c := ui.Current()
	p := colors(c.Theme())
	b := ui.ButtonBase().Key("recommended-caption-style").Style(s.Height(settingsControlHeight), s.Padding(0, 9, 0, 9), s.Radius(7), s.Gap(6), s.Align(s.Center)).Label("推荐样式")
	buttonFeedback(b, p)
	ink := p.muted
	b.Children(func() {
		ui.Icon(iconRefresh).Style(s.Width(13), s.Height(13), s.TextColor(ink))
		ui.Text("推荐样式").Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(ink))
	})
	b.OnClick(func() {
		defer redraw()
		a.restoreCaptionStyle()
	})
}

func (a *app) restoreCaptionStyle() {
	if a.library == nil {
		return
	}
	next := a.library.Preferences
	next.DanmakuFont = ""
	next.DanmakuSize = 24
	next.DanmakuWeight = 500
	next.DanmakuOpacity = 80
	next.DanmakuStroke = 1
	next.DanmakuLines = 4
	next.DanmakuArea = .35
	next.DanmakuGap = 10
	next.DanmakuTop = 12
	next.DanmakuBottom = 24
	next.DanmakuSpeed = 1
	next.DanmakuColor = "平台颜色"
	next.DanmakuMerge = true
	a.savePreferences(next)
}
