//go:build darwin || windows

package app

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 每个窗口独立持有页面版本。业务状态在 UI 线程提交，视频帧不参与页面重建。
type viewState struct {
	clock      func() time.Time
	revision   *ui.Signal[uint64]
	animations map[string]*tween
	reactions  map[string]*favoriteReaction
	progresses map[string]sequence
}

var mountedViews = map[*ui.Context]*viewState{}

func mountView(v *viewState, render func()) {
	c := ui.Current()
	v.clock = c.Now
	v.revision = ui.NewSignal(uint64(0))
	v.animations = make(map[string]*tween)
	v.reactions = make(map[string]*favoriteReaction)
	v.progresses = make(map[string]sequence)
	mountedViews[c] = v
	ui.OnCleanup(func() { delete(mountedViews, c); v.clock = nil; v.revision = nil; v.animations = nil })
	type windowState struct {
		Size          ui.Size
		Rev           uint64
		Bar           ui.TitleBar
		Dark, Vibrant bool
	}
	ui.DynamicOn(func() windowState {
		return windowState{c.Size().Get(), v.revision.Get(), c.TitleBar().Get(), c.Theme().Dark, c.Vibrancy().Get()}
	}, func(windowState) { ui.Untrack(func() bool { render(); return true }) })
}
func (v *viewState) now() time.Time {
	if v.clock != nil {
		return v.clock()
	}
	return time.Now()
}
func (v *viewState) refresh() {
	if v != nil && v.revision != nil {
		v.revision.Set(v.revision.Peek() + 1)
	}
}
func redraw() { mountedViews[ui.Current()].refresh() }
func (a *app) refreshUI() {
	if a.embedded && a.parent != nil {
		a.parent.mainView.refresh()
		return
	}
	a.mainView.refresh()
}
func schedule(c *ui.Context, d time.Duration) {
	v := mountedViews[c]
	if v != nil {
		ui.OnCleanup(c.After(d, v.refresh))
	}
}
func viewSize(c *ui.Context) (float32, float32) { z := c.Size().Get(); return z.Width, z.Height }

func model[T comparable](value *T) *ui.Signal[T] {
	sig := ui.NewSignal(*value)
	ui.Watch(sig.Get, func(next, prev T) { *value = next })
	return sig
}
func selectValue(value *string, options []string) ui.Element {
	sig := ui.NewSignal(*value)
	return ui.Select(sig, options).OnChange(func() { *value = sig.Peek() })
}
func switchValue(value *bool, label string) ui.Element {
	sig := ui.NewSignal(*value)
	return ui.Switch(sig, label).OnChange(func() { *value = sig.Peek() })
}
func sliderValue(value *float64, lo, hi float64) ui.Element {
	sig := ui.NewSignal(*value)
	return ui.Slider(sig, lo, hi).OnChange(func() { *value = sig.Peek() })
}
func doubleClick(el ui.Element, fn func()) {
	el.OnPointer(func(e ui.PointerEvent) {
		if e.Kind == ui.PointerPress && e.Button == 0 && e.Clicks == 2 {
			fn()
			redraw()
		}
	})
}

type roomListState struct {
	Key                   func(int) any
	KeepOffset, FollowEnd bool
	FollowAnimation       *ui.Animation
	scroll                *ui.ScrollState
	list                  interface {
		AtEnd() bool
		ScrollToEnd()
		Valid() bool
	}
}

func (l *roomListState) AtEnd() bool { return l.list == nil || !l.list.Valid() || l.list.AtEnd() }
func (l *roomListState) ScrollToEnd() {
	if l.list != nil {
		l.list.ScrollToEnd()
	}
}
func roomList(l *roomListState, count int, build func(int)) ui.Element {
	if l.scroll == nil {
		l.scroll = ui.NewScrollState()
	}
	keys := l.Key
	if keys == nil {
		keys = func(i int) any { return i }
	}
	rows := make([]int, count)
	for i := range rows {
		rows[i] = i
	}
	list := ui.List(rows, keys, func(i int, _ ui.ListRow) { build(i) }).KeepOffset(l.KeepOffset)
	if l.FollowEnd {
		list.FollowEnd()
	}
	if l.FollowAnimation != nil {
		list.FollowAnimation(*l.FollowAnimation)
	}
	l.list = list
	return list.TrackScroll(l.scroll)
}

type motionPose struct{ X, Y, Rotate, Scale, Opacity float32 }
type motionTransition struct {
	Duration     time.Duration
	Ease         ui.Easing
	Colors, Size bool
	Enter, Exit  *motionPose
}

func (m motionTransition) attributes() s.Attr {
	a := []s.Attr{ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: m.Duration, Ease: m.Ease}, Colors: m.Colors, Size: m.Size, Pose: true, Opacity: true})}
	pose := func(p *motionPose) s.Attr {
		return s.Of(s.Pose(s.Transform{X: p.X, Y: p.Y, Scale: p.Scale, Rotate: p.Rotate}), s.Opacity(p.Opacity))
	}
	if m.Enter != nil {
		a = append(a, s.Enter(pose(m.Enter)))
	}
	if m.Exit != nil {
		a = append(a, s.Exit(pose(m.Exit)))
	}
	return s.Of(a...)
}

type tween struct {
	from, to, current float32
	start             time.Time
}

func animatedValue(key string, target float32, animation ui.Animation) float32 {
	c := ui.Current()
	v := mountedViews[c]
	if v == nil || c.Preferences().ReduceMotion || animation.Duration <= time.Nanosecond {
		return target
	}
	x := v.animations[key]
	if x == nil {
		v.animations[key] = &tween{current: target, to: target, from: target}
		return target
	}
	if x.to != target {
		x.start = c.Now()
		x.from = x.current
		x.to = target
	}
	if x.current != target {
		t := min(1, float32(c.Now().Sub(x.start))/float32(animation.Duration))
		if t >= 1 {
			x.current = target
		} else {
			schedule(c, time.Second/60)
			if animation.Ease != nil {
				t = animation.Ease(t)
			}
			x.current = x.from + (target-x.from)*t
		}
	}
	return x.current
}

type sequence struct {
	run   uint64
	start time.Time
}

func playProgress(key string, frames []ui.Keyframe, run uint64) float32 {
	c := ui.Current()
	v := mountedViews[c]
	if v == nil {
		return 1
	}
	x := v.progresses[key]
	if x.run != run {
		x = sequence{run, c.Now()}
		v.progresses[key] = x
	}
	t := min(1, float32(c.Now().Sub(x.start))/float32(frames[len(frames)-1].At))
	if t < 1 {
		schedule(c, time.Second/60)
	}
	return t
}
func ticketState(label string, selected bool) *favoriteReaction {
	label = strings.TrimPrefix(label, "取消")
	v := mountedViews[ui.Current()]
	if v == nil {
		return &favoriteReaction{selected: selected}
	}
	if v.reactions[label] == nil {
		v.reactions[label] = &favoriteReaction{selected: selected}
	}
	return v.reactions[label]
}
func spanSize(span ui.Span) (float32, float32) {
	l := ui.ShapeRichText([]ui.Span{span}, s.Of(), 0)
	return l.Width, l.Height
}
func roundCorners(r []float32) s.Attr {
	if len(r) == 0 {
		return s.Radius(0)
	}
	return s.Radius(r[0], r[1:]...)
}
func iconPose(b ui.Element, hover, press s.Transform) func() s.Transform {
	reduced := ui.Current().Preferences().ReduceMotion
	over, down := ui.NewSignal(false), ui.NewSignal(false)
	b.OnHover(over.Set).OnPress(down.Set)
	return func() s.Transform {
		if !reduced {
			if down.Get() {
				return press
			}
			if over.Get() {
				return hover
			}
		}
		return s.Transform{}
	}
}
func (a *app) holdControls(el ui.Element, c *ui.Context) {
	el.OnHover(func(over bool) { a.controlsHeld = over; a.controlsUntil = c.Now().Add(watchControlsTimeout) })
}
func boundVolumeSlider(value *float64) ui.Element {
	sig := ui.NewSignal(*value)
	return ui.SliderBase(sig, 0, 100).OnChange(func() { *value = sig.Peek() })
}
