//go:build darwin || windows

package app

import (
	"context"
	"live-mygo/internal/platforms"
	"log"
	"sort"
	"sync"
	"time"
)

func roomKey(r platforms.Room) string { return string(r.Platform) + ":" + r.ID }
func (a *app) favoriteRooms() []platforms.Room {
	if a.library == nil {
		return nil
	}
	rooms := append([]platforms.Room(nil), a.library.Favorites...)
	for i, r := range rooms {
		if fresh, ok := a.libraryRooms[roomKey(r)]; ok {
			rooms[i] = fresh
		} else if a.failedFavorites[roomKey(r)] {
			rooms[i].Live = false
		}
	}
	sort.SliceStable(rooms, func(i, j int) bool {
		ip, jp := a.library.Details(rooms[i]).Pinned, a.library.Details(rooms[j]).Pinned
		if ip != jp {
			return ip
		}
		x, xok := a.libraryRooms[roomKey(rooms[i])]
		y, yok := a.libraryRooms[roomKey(rooms[j])]
		return xok && x.Live && (!yok || !y.Live)
	})
	return rooms
}

func (a *app) refreshFavorites(force bool) {
	a.refreshFavoriteRooms(force, false)
}

func (a *app) refreshFavoriteRooms(force, notificationsOnly bool) {
	if a.closing || a.library == nil || a.win == nil || len(a.library.Favorites) == 0 {
		return
	}
	if !a.canRefreshFavorites(force, notificationsOnly, time.Now()) {
		return
	}
	a.libraryRefreshing = true
	a.notificationRefresh = notificationsOnly
	rooms := append([]platforms.Room(nil), a.library.Favorites...)
	if notificationsOnly {
		rooms = nil
		for _, room := range a.library.Favorites {
			if a.library.Details(room).Notify {
				rooms = append(rooms, room)
			}
		}
	}
	if len(rooms) == 0 {
		a.libraryRefreshing = false
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
		defer cancel()
		jobs := make(chan platforms.Room, len(rooms))
		for _, r := range rooms {
			jobs <- r
		}
		close(jobs)
		results := map[string]platforms.Room{}
		var mu sync.Mutex
		var wg sync.WaitGroup
		for range min(3, len(rooms)) {
			wg.Go(func() {
				for old := range jobs {
					if ctx.Err() != nil {
						return
					}
					req, done := context.WithTimeout(ctx, 8*time.Second)
					r, err := a.client.RoomInfo(req, old.Platform, old.ID)
					done()
					if err != nil {
						continue
					}
					if r.Anchor == "" {
						r.Anchor = old.Anchor
					}
					if r.Cover == "" {
						r.Cover = old.Cover
					}
					// 收藏的身份不因平台别名解析而变化。
					r.ID = old.ID
					mu.Lock()
					results[roomKey(old)] = r
					mu.Unlock()
				}
			})
		}
		wg.Wait()
		a.win.Update(func() {
			defer a.refreshUI()
			if a.closing {
				return
			}
			now := time.Now()
			a.finishFavoriteRefresh(rooms, results, now)
			a.notifyLiveRooms(results, now)
			if a.fullRefreshPending {
				a.fullRefreshPending = false
				a.refreshFavorites(true)
			}
			fresh := make([]platforms.Room, 0, len(results))
			for _, r := range results {
				fresh = append(fresh, r)
			}
			if err := a.library.UpdateFavorites(fresh); err != nil {
				log.Print("保存关注直播状态失败：", err)
			}
			if len(results) < len(rooms) {
				a.toast = "部分直播间状态暂未更新，可稍后刷新"
			}
		})
	}()
}

func (a *app) canRefreshFavorites(force, notificationsOnly bool, now time.Time) bool {
	if !force && !notificationsOnly && now.Sub(a.libraryRefresh) < time.Minute {
		return false
	}
	if a.libraryRefreshing {
		if !notificationsOnly && a.notificationRefresh {
			a.fullRefreshPending = true
		}
		return false
	}
	return true
}
func (a *app) finishFavoriteRefresh(rooms []platforms.Room, results map[string]platforms.Room, now time.Time) {
	a.libraryRefreshing = false
	if !a.notificationRefresh {
		a.libraryRefresh = now
		a.libraryRooms = make(map[string]platforms.Room, len(results))
		a.failedFavorites = make(map[string]bool)
	}
	a.notificationRefresh = false
	if a.libraryRooms == nil {
		a.libraryRooms = map[string]platforms.Room{}
	}
	if a.failedFavorites == nil {
		a.failedFavorites = map[string]bool{}
	}
	for _, room := range rooms {
		key := roomKey(room)
		if fresh, ok := results[key]; ok {
			a.libraryRooms[key] = fresh
			delete(a.failedFavorites, key)
		} else {
			delete(a.libraryRooms, key)
			a.failedFavorites[key] = true
		}
	}
}
