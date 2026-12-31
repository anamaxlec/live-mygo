//go:build darwin || windows

package app

import (
	"image"
	"math"
	"strings"
	"sync/atomic"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"live-mygo/internal/library"
	"live-mygo/internal/platforms"
)

type flyingCaption struct {
	ID            uint64
	Text          string
	Color         uint32
	Lane          int
	Width, Height float32
	Started       time.Time
	Sprite        *captionSprite
	NextSprite    *captionSprite
}

// 只比较影响字图的实际样式，轨道与速度变化不触发文字栅格化。
type captionStyle struct {
	font, color           string
	size, stroke, opacity float64
	weight                int
}

func spriteStyle(p library.Preferences) captionStyle {
	return captionStyle{p.DanmakuFont, p.DanmakuColor, p.DanmakuSize, p.DanmakuStroke, p.DanmakuOpacity, p.DanmakuWeight}
}

// 每条弹幕复用当前样式的 2× 字图，正常动画帧仅移动一张纹理。
// 字体栅格化由主线程分批完成（见 drainCaptionJobs），避免后台 goroutine 并发调用 ui.Render。
type captionSprite struct {
	bitmap        atomic.Pointer[ui.Bitmap]
	width, height float32
	style         captionStyle
}

func renderCaptionSprite(text string, w, h float32, color s.Color, prefs library.Preferences) *ui.Bitmap {
	return ui.NewBitmap(renderCaptionImage(text, w, h, color, prefs))
}

// renderCaptionImage 离屏栅格化弹幕字图。MyGo 1.0 的 ui.Render 会建视图并改动
// 全局上下文栈，文档要求只能在窗口所在的主线程调用；因此字图渲染必须由主线程
// 处理器分批执行（见 drainCaptionJobs），不能在后台 goroutine 里并发调用。
func renderCaptionImage(text string, w, h float32, color s.Color, prefs library.Preferences) *image.RGBA {
	const pad float32 = 4
	return ui.Render(func() {
		c := ui.Current()
		c.Root().Style(s.Background(s.Transparent))
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Draw(func(p *ui.Painter, r ui.Rect) { paintCaption(p, r.X+pad, r.Y+pad, text, color, prefs) })
	}, int(math.Ceil(float64(w+pad*2))), int(math.Ceil(float64(h+pad*2))), 2)
}

type spriteJob struct {
	sprite *captionSprite
	text   string
	w, h   float32
	color  s.Color
	prefs  library.Preferences
}

const captionQueueSize = 128

type captionCacheKey struct {
	text  string
	color s.Color
	style captionStyle
}

func newCaptionSprite(w, h float32, style captionStyle) *captionSprite {
	return &captionSprite{width: float32(math.Ceil(float64(w + 8))), height: float32(math.Ceil(float64(h + 8))), style: style}
}

// captionSprite 把字图栅格化排给主线程窗口处理器分批完成。
// 重复弹幕复用有界缓存中的字图；队列有界，积压满时直接丢弃新字图任务，画面回退为即时绘制文字。
func (a *app) captionSprite(text string, w, h float32, color s.Color, prefs library.Preferences) *captionSprite {
	style := spriteStyle(prefs)
	if a.closing {
		return newCaptionSprite(w, h, style)
	}
	if a.ctx == nil || a.win == nil && a.captionPost == nil {
		sprite := newCaptionSprite(w, h, style)
		sprite.bitmap.Store(renderCaptionSprite(text, w, h, color, prefs))
		return sprite
	}
	key := captionCacheKey{text: text, color: color, style: style}
	a.captionMu.Lock()
	if cached, ok := a.captionCache[key]; ok {
		a.captionMu.Unlock()
		return cached
	}
	sprite := newCaptionSprite(w, h, style)
	if len(a.captionJobs) >= captionQueueSize {
		a.captionMu.Unlock()
		return sprite
	}
	if len(a.captionCache) >= captionQueueSize {
		clear(a.captionCache)
	}
	if a.captionCache == nil {
		a.captionCache = make(map[captionCacheKey]*captionSprite, captionQueueSize)
	}
	a.captionCache[key] = sprite
	a.captionJobs = append(a.captionJobs, spriteJob{sprite: sprite, text: text, w: w, h: h, color: color, prefs: prefs})
	schedule := !a.captionScheduled
	a.captionScheduled = true
	a.captionMu.Unlock()
	if schedule {
		a.scheduleCaptionDrain()
	}
	return sprite
}

func (a *app) scheduleCaptionDrain() {
	post := a.captionPost
	if post == nil && a.win != nil {
		post = a.win.Update
	}
	if post == nil {
		a.drainCaptionJobs()
		return
	}
	post(a.drainCaptionJobs)
}

// drainCaptionJobs 在主线程分批渲染字图；每批最多占用约 2.5 ms，余下的让出后再来，
// 避免直播高峰一次性卡住界面。
func (a *app) drainCaptionJobs() {
	if a.closing {
		a.captionMu.Lock()
		clear(a.captionJobs)
		a.captionJobs = nil
		clear(a.captionCache)
		a.captionCache = nil
		a.captionScheduled = false
		a.captionMu.Unlock()
		return
	}
	deadline := time.Now().Add(2500 * time.Microsecond)
	for {
		a.captionMu.Lock()
		if len(a.captionJobs) == 0 {
			a.captionJobs = nil
			a.captionScheduled = false
			a.captionMu.Unlock()
			return
		}
		job := a.captionJobs[0]
		a.captionJobs[0] = spriteJob{}
		a.captionJobs = a.captionJobs[1:]
		more := len(a.captionJobs) > 0
		if !more {
			a.captionJobs = nil
			a.captionScheduled = false
		}
		a.captionMu.Unlock()
		job.sprite.bitmap.Store(renderCaptionSprite(job.text, job.w, job.h, job.color, job.prefs))
		if !more {
			return
		}
		if time.Now().After(deadline) {
			a.scheduleCaptionDrain()
			return
		}
	}
}

func videoContentRect(width, height, aspect float32, mode string) ui.Rect {
	r := ui.Rect{W: width, H: height}
	if aspect <= 0 {
		aspect = 16.0 / 9
	}
	if mode == "填满" || mode == "拉伸" {
		return r
	}
	if width/height > aspect {
		r.W = height * aspect
		r.X = (width - r.W) / 2
	} else {
		r.H = width / aspect
		r.Y = (height - r.H) / 2
	}
	return r
}
func captionX(item flyingCaption, now time.Time, width, speed float32) float32 {
	return width - float32(now.Sub(item.Started).Seconds())*160*(width/1280)*speed
}
func captionColor(value uint32, choice string) s.Color {
	switch choice {
	case "白色":
		return s.Hex("#ffffff")
	case "暖黄":
		return s.Hex("#ffe38a")
	case "浅蓝":
		return s.Hex("#a9d5ff")
	case "粉色":
		return s.Hex("#ffbbd3")
	}
	if value == 0 {
		value = 0xffffff
	}
	return s.RGB(uint8(value>>16), uint8(value>>8), uint8(value))
}
func captionSpan(text string, prefs library.Preferences, color s.Color) ui.Span {
	return ui.Span{Text: text, Style: s.Of(s.Font(prefs.DanmakuFont), s.FontSize(float32(prefs.DanmakuSize)), s.FontWeight(s.Weight(prefs.DanmakuWeight)), s.TextColor(color))}
}

var captionOutlineOffsets = [8][2]float32{{-1, 0}, {1, 0}, {0, -1}, {0, 1}, {-.7, -.7}, {.7, -.7}, {-.7, .7}, {.7, .7}}

func paintCaption(p *ui.Painter, x, y float32, text string, color s.Color, prefs library.Preferences) {
	opacity := float32(prefs.DanmakuOpacity / 100)
	stroke := float32(prefs.DanmakuStroke)
	if stroke > 0 {
		ink := s.RGBA(8, 8, 12, .9*opacity)
		outline := captionSpan(text, prefs, ink)
		for _, offset := range captionOutlineOffsets {
			p.RichText(x+offset[0]*stroke, y+offset[1]*stroke, 0, outline)
		}
	}
	p.RichText(x, y, 0, captionSpan(text, prefs, color.Alpha(opacity)))
}

// 弹幕由 MyGo 的独立绘制层驱动，不再每帧更新 mpv 字幕或重绘直播画面。
func (a *app) barrageView(width, height float32) {
	if a.snap {
		a.renderBarrage(width, height)
		return
	}
	rev := ui.NewSignal(uint64(0))
	a.captionRevision = rev
	ui.OnCleanup(func() {
		if a.captionRevision == rev {
			a.captionRevision = nil
		}
	})
	ui.DynamicOn(rev.Get, func(uint64) { a.renderBarrage(width, height) })
}
func (a *app) renderBarrage(width, height float32) {
	c := ui.Current()
	if a.library == nil || !a.barrageVisible() || !a.shown || a.minimized {
		return
	}
	prefs := a.library.Preferences
	aspect := float32(16.0 / 9)
	if a.stats.Width > 0 && a.stats.Height > 0 {
		aspect = float32(a.stats.Width) / float32(a.stats.Height)
	}
	area := videoContentRect(width, height, aspect, a.fitMode)
	now := c.Now()
	speed := float32(prefs.DanmakuSpeed)
	if speed <= 0 {
		speed = 1
	}
	style := spriteStyle(prefs)
	active := a.captions[:0]
	for _, item := range a.captions {
		if captionX(item, now, area.W, speed)+item.Width >= 0 {
			if item.Sprite == nil || item.Sprite.style != style {
				item.Width, item.Height = spanSize(captionSpan(item.Text, prefs, s.Hex("#ffffff")))
				if item.NextSprite != nil && item.NextSprite.style == style && item.NextSprite.bitmap.Load() != nil {
					item.Sprite, item.NextSprite = item.NextSprite, nil
				} else if a.preferencesDeadline.IsZero() && (item.NextSprite == nil || item.NextSprite.style != style) {
					// 拖动滑块时即时绘字，停下后才生成最终字图，不积压每一帧的栅格化任务。
					item.NextSprite = a.captionSprite(item.Text, item.Width, item.Height, captionColor(item.Color, prefs.DanmakuColor), prefs)
				}
			}
			active = append(active, item)
		}
	}
	clear(a.captions[len(active):])
	a.captions = active
	top, bottom, gap := float32(prefs.DanmakuTop), float32(prefs.DanmakuBottom), float32(prefs.DanmakuGap)
	_, lineHeight := spanSize(captionSpan("字Ag", prefs, s.Hex("#ffffff")))
	lanes := max(1, min(max(1, prefs.DanmakuLines), int((area.H*float32(prefs.DanmakuArea)-top-bottom)/(lineHeight+gap))))
	var activeText []string
	if prefs.DanmakuMerge && len(a.pendingCaptions) > 0 {
		activeText = make([]string, len(a.captions))
		for i, item := range a.captions {
			activeText[i] = strings.TrimSpace(item.Text)
		}
	}
	for _, msg := range a.pendingCaptions {
		if len(a.captions) >= 64 {
			break
		}
		runes := []rune(msg.Text)
		if len(runes) > 80 {
			runes = append(runes[:80], '…')
		}
		text := strings.ReplaceAll(string(runes), "\n", " ")
		if prefs.DanmakuMerge {
			trimmed := strings.TrimSpace(text)
			duplicate := false
			for _, existing := range activeText {
				if strings.EqualFold(existing, trimmed) {
					duplicate = true
					break
				}
			}
			if duplicate {
				continue
			}
		}
		w, h := spanSize(captionSpan(text, prefs, s.Hex("#ffffff")))
		lane := -1
		for i := 0; i < lanes; i++ {
			free := true
			for _, item := range a.captions {
				if item.Lane == i && captionX(item, now, area.W, speed)+item.Width+36 > area.W {
					free = false
					break
				}
			}
			if free {
				lane = i
				break
			}
		}
		if lane >= 0 {
			a.captions = append(a.captions, flyingCaption{ID: msg.ID, Text: text, Color: msg.Color, Lane: lane, Width: w, Height: h, Started: now, Sprite: a.captionSprite(text, w, h, captionColor(msg.Color, prefs.DanmakuColor), prefs)})
			activeText = append(activeText, strings.TrimSpace(text))
		}
	}
	a.pendingCaptions = nil
	items := append([]flyingCaption(nil), a.captions...)
	if len(items) == 0 {
		return
	}
	ui.Box().Key("native-danmaku").Style(s.Position(s.Absolute), s.Left(area.X), s.Top(area.Y), s.Width(area.W), s.Height(area.H), s.Overflow(s.Clip)).Role(ui.RoleNone).Draw(func(p *ui.Painter, r ui.Rect) {
		moving := false
		style := spriteStyle(prefs)
		for _, item := range items {
			x := captionX(item, p.Now(), r.W, speed)
			if x+item.Width < 0 {
				continue
			}
			y := top + float32(item.Lane)*(lineHeight+gap)
			if y+item.Height > r.H-bottom {
				continue
			}
			moving = true
			sprite := item.Sprite
			var bmp *ui.Bitmap
			if item.NextSprite != nil && item.NextSprite.style == style {
				if next := item.NextSprite.bitmap.Load(); next != nil {
					sprite, bmp = item.NextSprite, next
				}
			}
			if bmp == nil && sprite != nil && sprite.style == style {
				bmp = sprite.bitmap.Load()
			}
			if bmp != nil {
				p.Image(bmp, ui.Rect{X: r.X + x - 4, Y: r.Y + y - 4, W: sprite.width, H: sprite.height}, ui.Contain)
			} else {
				p.Transform(ui.Translation(x, y).Around(0, 0), func() { paintCaption(p, r.X, r.Y, item.Text, captionColor(item.Color, prefs.DanmakuColor), prefs) })
			}
		}
		if moving {
			if prefs.DanmakuFPS >= 120 {
				p.AnimationFrame()
			} else {
				p.AnimationFrameRate(float32(max(30, prefs.DanmakuFPS)))
			}
		}
	})
}

func (a *app) queueCaptions(messages []platforms.ChatMessage) {
	if !a.barrageVisible() || !a.shown || a.page != "player" || a.minimized {
		return
	}
	for _, msg := range messages {
		if msg.Kind != "superchat" && len(a.pendingCaptions) < 64 {
			a.pendingCaptions = append(a.pendingCaptions, msg)
		}
	}
}
func (a *app) clearFlyingChat() {
	a.captions = nil
	a.pendingCaptions = nil
	a.captionMu.Lock()
	clear(a.captionJobs)
	a.captionJobs = a.captionJobs[:0]
	clear(a.captionCache)
	a.captionMu.Unlock()
}

func (a *app) updateCaptionPreferences(before, after library.Preferences) {
	if a.roomPlaybackPreferences(before).Danmaku && !a.roomPlaybackPreferences(after).Danmaku {
		a.clearFlyingChat()
		return
	}
	if before.DanmakuSpeed != after.DanmakuSpeed {
		oldSpeed, newSpeed := before.DanmakuSpeed, after.DanmakuSpeed
		if oldSpeed <= 0 {
			oldSpeed = 1
		}
		if newSpeed <= 0 {
			newSpeed = 1
		}
		now := time.Now()
		for i := range a.captions {
			elapsed := now.Sub(a.captions[i].Started)
			a.captions[i].Started = now.Add(-time.Duration(float64(elapsed) * oldSpeed / newSpeed))
		}
	}
}
