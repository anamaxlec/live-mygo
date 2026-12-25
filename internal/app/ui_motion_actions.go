//go:build darwin || windows

package app

import (
	"math"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"live-mygo/internal/platforms"
)

var actionProgress = []ui.Keyframe{{Value: 0}, {At: 960 * time.Millisecond, Value: 1, Ease: ui.Linear}}
var ticketProgress = []ui.Keyframe{{Value: 0}, {At: 760 * time.Millisecond, Value: 1, Ease: ui.Linear}}
var ticketPaper = ui.MustParseSVG([]byte(`<svg width="38" height="24" viewBox="0 0 38 24"><path d="M3 1H35Q37 1 37 3V7A5 5 0 0 0 37 17V21Q37 23 35 23H3Q1 23 1 21V17A5 5 0 0 0 1 7V3Q1 1 3 1Z" fill="currentColor"/><path d="M28 4v2m0 3v2m0 3v2m0 3v1" stroke="#ffffff" stroke-width="1.2" opacity=".7"/></svg>`))
var envelopeSeams = ui.MustParseSVG([]byte(`<svg width="68" height="40" viewBox="0 0 68 40"><rect x=".75" y=".75" width="66.5" height="38.5" rx="4" fill="none" stroke="currentColor" stroke-width="1.25"/><path d="M1 2 34 25 67 2M1 39 24 20M67 39 44 20" fill="none" stroke="currentColor" stroke-width="1.25" stroke-linejoin="round"/></svg>`))
var envelopeFlap = ui.MustParseSVG([]byte(`<svg width="68" height="26" viewBox="0 0 68 26"><path d="M1 25 31 3Q34 1 37 3L67 25Z" fill="currentColor"/></svg>`))

func motionPart(t, from, to float32) float32 { return max(0, min(1, (t-from)/(to-from))) }

// 收藏是一张应援票：出票、翻面、盖心形章，再收回按钮。取消时票根向两边分开。
func favoriteTicket(b ui.Element, selected bool, ink style.Color, label string) {
	c := ui.Current()
	s := ticketState(label, selected)
	if s.selected != selected {
		s.selected = selected
		s.run++
	}
	t := float32(1)
	if s.run > 0 && !c.Preferences().ReduceMotion {
		t = playProgress("ticket:"+label, ticketProgress, s.run)
	}
	icon := iconHeart
	if selected {
		icon = iconHeartFilled
	}
	ui.Box().Key("heart-artwork").Style(style.Width(17), style.Height(17), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		stamp := motionPart(t, .50, .68) * (1 - motionPart(t, .68, 1))
		ui.Icon(icon).Style(style.Width(17), style.Height(17), style.TextColor(ink)).Style(style.Pose(style.Transform{ScaleX: 1 + stamp*.2, ScaleY: 1 + stamp*.2}))
		if t >= 1 {
			return
		}
		if selected {
			out, back := motionPart(t, 0, .30), motionPart(t, .65, 1)
			lift := out * (1 - back)
			flip := float32(math.Abs(math.Cos(float64(motionPart(t, .12, .42)) * math.Pi)))
			scale := (.28 + .72*lift) * (1 - back*.7)
			ui.Box().Key("cheer-ticket").Style(style.Position(style.Absolute), style.Left(-10.5), style.Top(-3.5), style.Width(38), style.Height(24), style.Opacity(min(1, out*3)*(1-back))).PassThrough(true).
				Style(style.Pose(style.Transform{X: 4 * float32(math.Sin(float64(t)*math.Pi)), Y: -24 * lift, Rotate: -22*(1-out) + 8*lift - 8*back, ScaleX: scale * max(.07, flip), ScaleY: scale})).Children(func() {
				ui.Icon(ticketPaper).Style(style.Width(38), style.Height(24), style.TextColor(ink))
				ui.Icon(iconHeartFilled).Style(style.Position(style.Absolute), style.Left(11), style.Top(6), style.Width(12), style.Height(12), style.TextColor(style.Hex("#ffffff"))).
					Style(style.Pose(style.Transform{Scale: .6 + .4*motionPart(t, .4, .55), Rotate: -10}))
			})
		} else {
			for i := 0; i < 2; i++ {
				side := float32(i*2 - 1)
				ui.Box().Key(i).Style(style.Position(style.Absolute), style.Left(-2+float32(i)*11), style.Top(-1), style.Width(11), style.Height(20), style.Overflow(style.Clip), style.Opacity(1-motionPart(t, .15, .72))).PassThrough(true).
					Style(style.Pose(style.Transform{X: side * 14 * t, Y: 18 * t * t, Rotate: side * 35 * t})).Children(func() {
					ui.Icon(ticketPaper).Style(style.Position(style.Absolute), style.Left(-float32(i)*19), style.Width(38), style.Height(24), style.TextColor(ink))
				})
			}
		}
	})
}

type chatContentID uint64
type chatAreaID string

func (a *app) clearChatWithMotion() {
	a.clearChat()
	a.chatClearRun++
	a.chatClearActive = true
}

// 只清理当前列表的视觉快照；新到达的消息照常接收、显示和点击。
func (a *app) chatEnvelope(area ui.Element) {
	c := ui.Current()
	if !a.chatClearActive || c.Preferences().ReduceMotion {
		return
	}
	t := playProgress("chat-envelope", actionProgress, a.chatClearRun)
	if t >= 1 {
		return
	}
	p := colors(c.Theme())
	flight := motionPart(t, .70, 1)
	open := 1 - motionPart(t, .43, .65)
	ui.Box().Key("chat-envelope").Style(style.Position(style.Absolute), style.Left(style.Percent(60)), style.Top(style.Percent(80)), style.Width(68), style.Height(40), style.Opacity(1-flight)).PassThrough(true).
		Style(style.Pose(style.Transform{X: -34 + flight*170, Y: -20 - flight*flight*95, Rotate: -7*(1-motionPart(t, 0, .4)) + flight*24, Scale: .82 + .18*motionPart(t, 0, .2)})).Children(func() {
		ui.Icon(envelopeFlap).Style(style.Position(style.Absolute), style.Top(-24*open), style.Width(68), style.Height(26), style.TextColor(p.accent.Alpha(.24))).Style(style.Pose(style.Transform{ScaleX: 1, ScaleY: open}))
		ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Width(68), style.Height(40), style.Radius(4), style.Background(p.bg), style.BorderWidth(1), style.BorderColor(p.accent.Alpha(.6)))
		for i := 0; i < 3; i++ {
			ui.Box().Key(i).Style(style.Position(style.Absolute), style.Left(9+float32(i)*2), style.Top(-8*open+float32(i)*3), style.Width(47), style.Height(21), style.Radius(2), style.Background(p.soft), style.BorderWidth(.7), style.BorderColor(p.line)).Style(style.Pose(style.Transform{Rotate: float32(i-1) * 4, ScaleX: 1, ScaleY: open}))
		}
		ui.Box().Style(style.Position(style.Absolute), style.Top(12), style.Width(68), style.Height(28), style.Background(p.bg), style.Radius(0, 0, 4, 4))
		ui.Icon(envelopeSeams).Style(style.Position(style.Absolute), style.Width(68), style.Height(40), style.TextColor(p.accent.Alpha(.5)))
		ui.Icon(envelopeFlap).Style(style.Position(style.Absolute), style.Top(0), style.Width(68), style.Height(26), style.TextColor(p.accent.Alpha(.18))).Style(style.Pose(style.Transform{ScaleX: 1, ScaleY: -(1 - open)})).Style(style.Origin(.5, 0)).Style(style.Pose(style.Transform{X: 0, Y: 26}))
		ui.Icon(iconCheck).Style(style.Position(style.Absolute), style.Left(27), style.Top(15), style.Width(14), style.Height(14), style.TextColor(p.accent), style.Opacity(1-open)).Style(style.Pose(style.Transform{Rotate: -12}))
	})
}

type channelCardState struct {
	room, previous platforms.Room
	run            uint64
}

var channelProgress = []ui.Keyframe{{Value: 0}, {At: 520 * time.Millisecond, Value: 1, Ease: ui.Linear}}

// 封面像换台的电视：上下快门合拢，信号线掠过，再打开新频道。
func (a *app) channelCardIdentity(room platforms.Room) {
	c := ui.Current()
	p := colors(c.Theme())
	row := ui.Row().Key("channel-identity").Style(style.Width(style.Fill), style.Gap(9), style.Align(style.Center))
	s := &a.channelState
	if s.room.ID == "" {
		s.room = room
	}
	old := s.room
	if roomKey(room) != roomKey(s.room) {
		s.run++
		s.room = room
		s.previous = old
	}
	t := float32(1)
	if s.run > 0 && !c.Preferences().ReduceMotion {
		t = playProgress("channel-tune", channelProgress, s.run)
	}
	gate := motionPart(t, 0, .24) * (1 - motionPart(t, .48, 1))
	display := room
	if t < .4 && s.previous.ID != "" {
		display = s.previous
	}
	row.Children(func() {
		ui.Box().Style(style.Width(52), style.Height(30), style.NoShrink(true), style.Radius(6), style.Overflow(style.Clip), style.Background(p.soft)).Children(func() {
			a.coverImage(display.Cover, 6)
			if t < 1 {
				ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Height(15*gate), style.Background(p.text))
				ui.Box().Style(style.Position(style.Absolute), style.Bottom(0), style.Left(0), style.Right(0), style.Height(15*gate), style.Background(p.text))
				ui.Box().Style(style.Position(style.Absolute), style.Top(14.4), style.Left(4+7*float32(math.Sin(float64(t)*math.Pi))), style.Right(4), style.Height(1.2), style.Background(p.accent), style.Opacity(gate))
			}
		})
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4), style.Overflow(style.Clip)).Children(func() {
			ui.Text(a.displayRoomName(display)).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.text), style.SingleLine(true), style.Opacity(1-gate*.75)).Style(style.Pose(style.Transform{X: 0, Y: gate * 6}))
			ui.Text(display.Title).Style(style.FontSize(10.5), style.TextColor(p.muted), style.SingleLine(true), style.Opacity(1-gate)).Style(style.Pose(style.Transform{X: 0, Y: gate * 10}))
		})
	})
}
