//go:build darwin || windows

package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 趣味反馈只由操作触发，结束后不再请求动画帧。
var playfulSpring = ui.Animation{Spring: ui.SpringOptions{Duration: 360 * time.Millisecond, Bounce: .22}}
var navigationSpring = ui.Animation{Spring: ui.SpringOptions{Duration: 300 * time.Millisecond, Bounce: .12}}

type navigationSelectionID string

// 同一块选中底色在条目之间移动，文字和点击区域始终留在原位。
func navigationSelection(group string, selected bool, p palette) {
	if selected {
		ui.Box().Key("selection").Style(s.Position(s.Absolute), s.Width(s.Fill), s.Height(s.Fill), s.Radius(8), s.Background(p.selected), ui.Animate(&ui.Transition{Animation: navigationSpring, Position: true, Size: true, Match: navigationSelectionID(group)}))
	}
}

func playfulIcon(button ui.Element, icon *ui.SVG, ink s.Color, label string) {
	if icon == iconHeart || icon == iconHeartFilled {
		favoriteArtwork(button, icon == iconHeartFilled, ink, label)
		return
	}
	pose := iconPose(button, s.Transform{Scale: 1.1}, s.Transform{Scale: .84})
	ui.Icon(icon).Style(s.Width(17), s.Height(17), s.TextColor(ink)).Style(s.Pose(pose), ui.Animate(&ui.Transition{Animation: playfulSpring}))
}

type favoriteReaction struct {
	selected bool
	run      uint64
}

func favoriteArtwork(button ui.Element, selected bool, ink s.Color, label string) {
	favoriteTicket(button, selected, ink, label)
}

func coverPlayCue(button ui.Element) {
	c := ui.Current()
	shown := ui.NewSignal(false)
	button.OnHover(shown.Set)
	opacity := func() float32 {
		if shown.Get() {
			return 1
		}
		return 0
	}
	pose := func() s.Transform {
		if shown.Get() || c.Preferences().ReduceMotion {
			return s.Transform{}
		}
		return s.Transform{Y: 10, Scale: .70, Rotate: -12}
	}
	ui.Column().Key("play-cue").Style(s.Position(s.Absolute), s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Radius(9), s.Background(s.RGBA(0, 0, 0, .10)), s.Opacity(opacity)).Children(func() {
		ui.Box().Style(s.Width(36), s.Height(36), s.Radius(18), s.Background(s.RGBA(0, 0, 0, .48)), s.Align(s.Center), s.Justify(s.Center)).
			Style(s.Pose(pose), ui.Animate(&ui.Transition{Animation: playfulSpring})).Children(func() {
			ui.Icon(iconPlay).Style(s.Width(17), s.Height(17), s.TextColor(s.Hex("#ffffff")))
		})
	})
}

// SVG 在打包时栅格化一次，动效帧只合成纹理，不反复细分角色路径。
var mascotBody = bitmapAsset("mascot/body.png")

type mascotReaction struct {
	hovered   bool
	hop, wave uint64
}

var mascotHop = []ui.Keyframe{
	{Value: 0},
	{At: 90 * time.Millisecond, Value: 2, Ease: ui.EaseOut},
	{At: 230 * time.Millisecond, Value: -9, Ease: ui.EaseOut},
	{At: 390 * time.Millisecond, Value: 1.5, Ease: ui.EaseIn},
	{At: 490 * time.Millisecond, Value: -2, Ease: ui.EaseOut},
	{At: 650 * time.Millisecond, Value: 0, Ease: ui.EaseOut},
}
var mascotSquash = []ui.Keyframe{
	{Value: 0},
	{At: 90 * time.Millisecond, Value: .10, Ease: ui.EaseOut},
	{At: 230 * time.Millisecond, Value: -.06, Ease: ui.EaseOut},
	{At: 390 * time.Millisecond, Value: .07, Ease: ui.EaseIn},
	{At: 650 * time.Millisecond, Value: 0, Ease: ui.EaseOut},
}
var mascotWave = []ui.Keyframe{
	{Value: 0},
	{At: 130 * time.Millisecond, Value: -18, Ease: ui.EaseOut},
	{At: 260 * time.Millisecond, Value: 12, Ease: ui.EaseInOut},
	{At: 390 * time.Millisecond, Value: -14, Ease: ui.EaseInOut},
	{At: 560 * time.Millisecond, Value: 0, Ease: ui.EaseOut},
}

// 底板固定，角色短暂蹦跳和左右应援；动作完成后恢复安静。
func playfulMascot() {
	c := ui.Current()
	p := colors(c.Theme())
	b := ui.ButtonBase().Key("mascot").Style(s.Width(82), s.Height(82), s.Radius(20), s.Background(p.soft), s.BorderWidth(.75), s.BorderColor(p.line), s.Align(s.Center), s.Justify(s.Center)).Label("和高松灯打个招呼").Tooltip("一起打 call").FocusRing(true)
	hop, squash, wave := ui.NewAnimated(0, playfulSpring), ui.NewAnimated(0, playfulSpring), ui.NewAnimated(0, playfulSpring)
	b.OnHover(func(in bool) {
		if in && !c.Preferences().ReduceMotion {
			wave.Play(mascotWave)
		}
	})
	b.OnClick(func() {
		if !c.Preferences().ReduceMotion {
			hop.Play(mascotHop)
			squash.Play(mascotSquash)
			wave.Play(mascotWave)
		}
	})
	b.Children(func() {
		ui.Image(mascotBody).Style(s.Width(82), s.Height(82), s.Origin(.5, .8), s.Pose(func() s.Transform {
			return s.Transform{ScaleX: 1 + squash.Get(), ScaleY: 1 - squash.Get(), Rotate: wave.Get() * .22, Y: hop.Get()}
		}))
	})
}
