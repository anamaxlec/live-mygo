//go:build darwin || windows

package app

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"live-mygo/internal/accounts"
	"live-mygo/internal/platforms"
)

//go:embed follow_sync.js
var followSyncStepScript string

var (
	followProbeOnce  sync.Once
	followProbeCache string
)

// followProbeScript 把页面扫描（follow_page.js）与自动同步单步驱动（follow_sync.js）合成一次 Eval：
// 返回统一快照 {status, rows, captured, currentPage, totalPage, done, loggedIn, reason}。
func followProbeScript() string {
	followProbeOnce.Do(func() {
		followProbeCache = "(function(){\n" +
			"var __pageRaw = null;\ntry { __pageRaw = (function(){\n" + followPageScript + "\n})(); } catch (e) {}\n" +
			"var __page = null;\ntry { __page = __pageRaw ? JSON.parse(__pageRaw) : null; } catch (e) {}\n" +
			"var __syncRaw = null;\ntry {\n__syncRaw = " + followSyncStepScript + "\n} catch (e) {}\n" +
			"var __sync = {};\ntry { __sync = __syncRaw ? JSON.parse(__syncRaw) : {}; } catch (e) {}\n" +
			"__sync.rows = __page && __page.rows ? __page.rows : [];\n" +
			"__sync.cards = __page && __page.cards ? __page.cards : 0;\n" +
			"__sync.skipped = __page && __page.skipped ? __page.skipped : 0;\n" +
			"__sync.platform = __page && __page.platform ? __page.platform : (__sync.platform || '');\n" +
			"return JSON.stringify(__sync);\n})()"
	})
	return followProbeCache
}

type followPhase string

const (
	followPhaseLogin   followPhase = "login"
	followPhaseSyncing followPhase = "syncing"
	followPhasePreview followPhase = "preview"
	followPhaseManual  followPhase = "manual"
	followPhaseDone    followPhase = "done"
)

// followProgress 是自动同步的实时进度快照，供导入窗按阶段渲染。
type followProgress struct {
	Phase       followPhase
	Platform    platforms.Platform
	Discovered  int
	Captured    int
	CurrentPage int
	TotalPage   int
	LoggedIn    bool
	Message     string
}

type followSnapshot struct {
	Status      string          `json:"status"`
	Reason      string          `json:"reason"`
	Done        bool            `json:"done"`
	LoggedIn    bool            `json:"loggedIn"`
	CurrentPage int             `json:"currentPage"`
	TotalPage   int             `json:"totalPage"`
	Captured    int             `json:"captured"`
	Platform    string          `json:"platform"`
	Rows        []followPageRow `json:"rows"`
	Cards       int             `json:"cards"`
	Skipped     int             `json:"skipped"`
	Read        followRead      `json:"-"`
}

func parseFollowSnapshot(p platforms.Platform, text string) (followSnapshot, error) {
	var s followSnapshot
	if text == "" || len(text) > 4<<20 || json.Unmarshal([]byte(text), &s) != nil {
		return s, errors.New("无法解析页面同步快照")
	}
	if s.CurrentPage < 0 {
		s.CurrentPage = 0
	}
	if s.TotalPage < 0 || s.TotalPage > 50 {
		s.TotalPage = min(max(s.TotalPage, 0), 50)
	}
	if s.Platform == "" || s.Platform == string(p) {
		s.Read = followReadRows(p, s.Rows, s.Captured, s.Cards, s.Skipped)
	}
	return s, nil
}

// followCookieFingerprint 只对平台登录凭证 Cookie 生成指纹，忽略 buvid3/b_nut 等匿名追踪 Cookie，
// 防止登录页写入追踪 Cookie 后把已失效的旧登录误判为“刚完成重新登录”并死循环跳回关注页。
func followCookieFingerprint(p platforms.Platform, cookies []accounts.Cookie) string {
	var keys map[string]bool
	switch p {
	case platforms.Bilibili:
		keys = map[string]bool{"SESSDATA": true}
	case platforms.Douyu:
		keys = map[string]bool{"acf_auth": true}
	case platforms.Douyin:
		keys = map[string]bool{"sessionid": true}
	case platforms.Qie:
		keys = map[string]bool{"token": true}
	case platforms.Huya:
		keys = map[string]bool{"udb_uid": true, "udb_biztoken": true}
	}
	parts := make([]string, 0, len(cookies))
	for _, c := range accounts.Filter(p, cookies) {
		if keys != nil && !keys[c.Name] {
			continue
		}
		parts = append(parts, c.Name+"="+c.Value)
	}
	sort.Strings(parts)
	return strings.Join(parts, ";")
}

func (f *followImport) pollDelay() time.Duration {
	if f.pollInterval > 0 {
		return f.pollInterval
	}
	return 450 * time.Millisecond
}

func (f *followImport) loginDelay() time.Duration {
	if f.loginInterval > 0 {
		return f.loginInterval
	}
	return 900 * time.Millisecond
}

func (f *followImport) readCookies() ([]accounts.Cookie, error) {
	if f.cookiesFn != nil {
		return f.cookiesFn()
	}
	if f.session == nil {
		return nil, nil
	}
	raw, err := f.session.Cookies.List(mygo.CookieFilter{Domain: f.source.Domain()})
	if err != nil {
		return nil, err
	}
	out := make([]accounts.Cookie, 0, len(raw))
	for _, v := range raw {
		out = append(out, accounts.Cookie{Name: v.Name, Value: v.Value, Domain: v.Domain, Path: v.Path, Expires: v.Expires, Secure: v.Secure, HTTPOnly: v.HTTPOnly})
	}
	return out, nil
}

func (f *followImport) navigate(url string) {
	if f.navigateFn != nil {
		f.navigateFn(url)
		return
	}
	if f.web == nil {
		return
	}
	f.post(func() {
		if f.ctx != nil && f.ctx.Err() != nil {
			return
		}
		if f.web == nil {
			return
		}
		if err := f.web.Page().LoadURL(url); err != nil {
			f.message = "页面加载失败，请重试"
			f.panel.refresh()
		}
	})
}

func (f *followImport) saveAutoLogin(a *app, cookies []accounts.Cookie) error {
	var err error
	if f.saveLoginFn != nil {
		err = f.saveLoginFn(f.source, cookies)
	} else if a.vault != nil {
		err = a.vault.Save(f.source, cookies)
	}
	if err == nil && f.saveLoginFn == nil {
		f.post(func() {
			if f.ctx != nil && f.ctx.Err() != nil {
				return
			}
			if a.vault != nil {
				a.refreshAccountStatus()
			}
		})
	}
	return err
}

func (f *followImport) updateProgress(run context.Context, mutate func(*followProgress)) {
	f.post(func() {
		if f.ctx != nil && f.ctx.Err() != nil {
			return
		}
		// 本轮同步已被取消（点「先去勾选」/「重新同步」/关窗）时，丢弃已排队的旧进度回调，
		// 避免把界面从预览或新轮次改回旧的同步状态。
		if run != nil && run.Err() != nil {
			return
		}
		mutate(&f.progress)
		f.message = f.progress.Message
		f.panel.refresh()
		if f.onProgress != nil {
			f.onProgress(f.progress)
		}
	})
}

func (f *followImport) probe() (followSnapshot, error) {
	if f.probeFn != nil {
		return f.probeFn()
	}
	req, cancel := context.WithTimeout(f.ctx, 6*time.Second)
	defer cancel()
	raw, err := f.evaluate(req, followProbeScript())
	if err != nil {
		return followSnapshot{}, err
	}
	text, _ := raw.(string)
	return parseFollowSnapshot(f.source, text)
}

// startAutoSync 启动自动同步状态机：login（等待登录）→ syncing（自动翻页/滚底）→ preview（完成待确认）。
// 重复调用幂等；关窗取消 f.ctx 即可中止。
func (f *followImport) startAutoSync(a *app, phase followPhase, baseline string) {
	if f.source == "" || f.ctx == nil || f.autoSyncStarted {
		return
	}
	f.autoSyncStarted = true
	// 每次启动独立子 context：重同步或窗口关闭时取消旧循环，保证不会同时跑两个驱动。
	if f.syncCancel != nil {
		f.syncCancel()
	}
	runCtx, cancel := context.WithCancel(f.ctx)
	f.syncCancel = cancel
	f.progress = followProgress{Phase: phase, Platform: f.source, LoggedIn: phase == followPhaseSyncing}
	if phase == followPhaseLogin {
		f.progress.Message = "请在窗口中登录，登录后会自动同步关注"
	} else {
		f.progress.Message = "正在同步关注…"
	}
	f.message = f.progress.Message
	go f.runAutoSync(a, runCtx, phase, baseline)
}

func (f *followImport) runAutoSync(a *app, ctx context.Context, phase followPhase, baseline string) {
	wait := func(d time.Duration) bool {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
			return true
		}
	}
	var navGrace time.Time
	for ctx.Err() == nil {
		switch phase {
		case followPhaseLogin:
			cookies, err := f.readCookies()
			ok := err == nil && accounts.HasLogin(f.source, cookies)
			if ok && baseline != "" && followCookieFingerprint(f.source, cookies) == baseline {
				// 还是导致失效的同一份旧登录 Cookie，必须等用户在窗口里重新登录。
				ok = false
			}
			if ok {
				saveErr := f.saveAutoLogin(a, cookies)
				f.navigate(followURL(f.source))
				navGrace = time.Now().Add(3 * time.Second)
				phase = followPhaseSyncing
				msg := "正在打开关注页…"
				if saveErr != nil {
					msg = "登录成功，但保存到本机失败：" + saveErr.Error()
				}
				f.updateProgress(ctx, func(p *followProgress) {
					p.Phase = followPhaseSyncing
					p.LoggedIn = true
					p.Message = msg
				})
				if !wait(f.pollDelay()) {
					return
				}
				continue
			}
			if !wait(f.loginDelay()) {
				return
			}
		case followPhaseSyncing:
			snap, err := f.probe()
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				if !wait(f.pollDelay()) {
					return
				}
				continue
			}
			switch snap.Status {
			case "login":
				if time.Now().Before(navGrace) {
					if !wait(f.pollDelay()) {
						return
					}
					continue
				}
				// 页面反馈未登录或登录已失效：记录当前凭证 Cookie 指纹，回落到登录阶段，等新登录后自动继续。
				if cookies, err := f.readCookies(); err == nil {
					baseline = followCookieFingerprint(f.source, cookies)
				}
				f.navigate(f.source.LoginURL())
				phase = followPhaseLogin
				f.updateProgress(ctx, func(p *followProgress) {
					p.Phase = followPhaseLogin
					p.LoggedIn = false
					p.Message = "登录已失效，请在窗口中重新登录"
				})
				if !wait(f.pollDelay()) {
					return
				}
			case "loading":
				if !wait(f.pollDelay()) {
					return
				}
			case "ready":
				read := snap.Read
				f.updateProgress(ctx, func(p *followProgress) {
					f.add(read.Rooms)
					p.Phase = followPhaseSyncing
					p.LoggedIn = true
					p.Discovered = len(f.rooms)
					p.Captured = read.Captured
					p.CurrentPage = max(snap.CurrentPage, 1)
					p.TotalPage = snap.TotalPage
					if snap.Done {
						p.Phase = followPhasePreview
						if snap.Reason == "empty" {
							p.Message = "没有识别到关注主播，请确认登录状态或页面内容"
						} else {
							p.Message = fmt.Sprintf("已同步 %d 位主播", len(f.rooms))
						}
						if len(f.rooms) > 0 {
							f.preview = true
						}
					} else if snap.TotalPage > 0 {
						p.Message = fmt.Sprintf("正在同步关注… 第 %d/%d 页，已发现 %d 位主播", p.CurrentPage, p.TotalPage, len(f.rooms))
					} else {
						p.Message = fmt.Sprintf("正在同步关注… 已发现 %d 位主播", len(f.rooms))
					}
				})
				if snap.Done {
					return
				}
				if !wait(f.pollDelay()) {
					return
				}
			default:
				if !wait(f.pollDelay()) {
					return
				}
			}
		default:
			return
		}
	}
}
