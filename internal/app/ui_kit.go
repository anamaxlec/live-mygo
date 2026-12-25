//go:build darwin || windows

package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const sidebarWidth float32 = 232
const contentInset float32 = 26

const offlineCoverOpacity float32 = .52

var liveBadge = s.Hex("#287d5e")

var menuContentTransition = motionTransition{
	Duration: 140 * time.Millisecond, Ease: ui.EaseOut, Colors: true,
	Enter: &motionPose{Y: 4}, Exit: &motionPose{Y: -3},
}

type palette struct{ bg, sidebar, text, muted, faint, line, hover, selected, soft, accent, danger s.Color }

func floatingPanel(panel ui.Element, p palette) ui.Element {
	return panel.Style(s.Padding(14), s.Radius(12), s.Background(p.bg), s.BorderWidth(1), s.BorderColor(p.line), s.Shadow(s.BoxShadow{Y: 6, Blur: 24, Color: s.RGBA(0, 0, 0, .18)}))
}

// 打开状态与浮层生命周期分开，反向时沿用上一帧的透明度。
func animatedPopover(anchor ui.Element, open *bool, above bool, content func(ui.Element)) {

	popoverSignal(anchor, model(open), above, content)
}
func popoverSignal(anchor ui.Element, open *ui.Signal[bool], above bool, content func(ui.Element)) {
	side := ui.SideBottom
	if above {
		side = ui.SideTop
	}
	visible := ui.NewSignal(open.Peek())
	alpha := ui.NewAnimated(0, ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseInOut})
	ui.Watch(open.Get, func(on, old bool) {
		if on {
			visible.Set(true)
		}
		if ui.Current().Preferences().ReduceMotion {
			visible.Set(on)
			if on {
				alpha.Jump(1)
			} else {
				alpha.Jump(0)
			}
			return
		}
		if !on && !old {
			return
		}
		alpha.Stop()
		ui.OnFrame(func(ui.Frame) bool {
			if on {
				alpha.Set(1)
			} else {
				alpha.Set(0)
			}
			return false
		})
	})
	ui.Watch(alpha.Get, func(x, prev float32) {
		if x == 0 && !open.Peek() {
			visible.Set(false)
		}
	})
	ui.Watch(visible.Get, func(shown, was bool) {
		if !shown && was {
			open.Set(false)
		}
	})
	ui.PopoverBase(anchor, visible, func(panel ui.Element) {
		content(panel)
		origin, offset := float32(0), float32(-5)
		if above {
			origin, offset = 1, 5
		}
		panel.Style(s.Origin(1, origin), ui.LiveOpacity(alpha.Get), s.Pose(func() s.Transform {
			t := 1 - alpha.Get()
			return s.Transform{Y: offset * t, Scale: 1 - .04*t, Rotate: -.7 * t}
		}))
	}, ui.Placement{Side: side, Align: s.End, Offset: 8})
}

func buttonFeedback(b ui.Element, p palette) {
	b.Style(s.Hover(s.Background(p.hover)), s.FocusVisible(s.Background(p.hover)), s.Pressed(s.Background(p.selected)), ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 90 * time.Millisecond}})).FocusRing(true)
}

func colors(t *ui.Theme) palette {
	p := palette{bg: s.Hex("#ffffff"), sidebar: s.Hex("#f4f4f6"), text: s.Hex("#242426"), muted: s.Hex("#737379"), faint: s.Hex("#8d8d95"), line: s.RGBA(0, 0, 0, 0.065), hover: s.RGBA(0, 0, 0, 0.035), selected: s.RGBA(0, 0, 0, 0.07), soft: s.Hex("#f3f3f5"), accent: t.Accent, danger: s.Hex("#d64949")}
	if t.Dark {
		p.bg = s.Hex("#171719")
		p.sidebar = s.Hex("#202023")
		p.text = s.Hex("#ededf0")
		p.muted = s.Hex("#9a9aa2")
		p.faint = s.Hex("#696972")
		p.line = s.RGBA(255, 255, 255, 0.075)
		p.hover = s.RGBA(255, 255, 255, 0.05)
		p.selected = s.RGBA(255, 255, 255, 0.09)
		p.soft = s.Hex("#252528")
		p.danger = s.Hex("#f17676")
	}
	return p
}

func iconButton(icon *ui.SVG, label string, active ...bool) ui.Element {
	c := ui.Current()
	return paletteIconButton(colors(c.Theme()), icon, label, active...)
}

func paletteIconButton(p palette, icon *ui.SVG, label string, active ...bool) ui.Element {
	b := ui.ButtonBase().Style(s.Width(30), s.Height(30), s.Radius(7), s.Align(s.Center), s.Justify(s.Center)).Label(label).Tooltip(label)
	buttonFeedback(b, p)
	ink := p.muted
	if len(active) > 0 && active[0] {
		ink = p.accent
		b.Style(s.Background(p.accent.Alpha(.08)))
	}
	if icon == iconHeartFilled {
		ink = p.accent
	}
	b.Children(func() { playfulIcon(b, icon, ink, label) })
	return b
}

func emptyState(icon *ui.SVG, title, detail string, action func()) {
	emptyStateAction(icon, title, detail, "重新加载", action)
}
func emptyStateAction(icon *ui.SVG, title, detail, actionLabel string, action func()) {
	c := ui.Current()
	p := colors(c.Theme())
	ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(24), s.Gap(10)).Children(func() {
		ui.Box().Style(s.Width(58), s.Height(58), s.Radius(18), s.Background(p.soft), s.Align(s.Center), s.Justify(s.Center), s.Margin(0, 0, 7, 0)).Children(func() {
			ui.Icon(icon).Style(s.Width(27), s.Height(27), s.TextColor(p.faint))
		})
		ui.Text(title).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(p.text))
		if detail != "" {
			ui.Text(detail).Style(s.MaxWidth(420), s.MaxLines(3), s.FontSize(12.5), s.TextColor(p.muted))
		}
		if action != nil {
			ui.Button(actionLabel).Style(s.Height(31), s.FontSize(12), s.Margin(4, 0, 0, 0)).OnClick(func() {
				defer redraw()
				action()
			})
		}
	})
}
