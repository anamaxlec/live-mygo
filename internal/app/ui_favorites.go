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
	// 轻量指纹：不分配字符串地核对 Favorites 与置顶项，变化时才重新合并与排序。
	hash := uint64(14695981039346656037)
	mix := func(v uint64) {
		hash ^= v
		hash *= 1099511628211
	}
	for _, r := range a.library.Favorites {
		for i := 0; i < len(r.Platform); i++ {
			mix(uint64(r.Platform[i]))
		}
		for i := 0; i < len(r.ID); i++ {
			mix(uint64(r.ID[i]))
		}
		if r.Live {
			mix(1)
		} else {
			mix(0)
		}
		d := a.library.Details(r)
		if d.Pinned {
			mix(3)
		} else {
			mix(2)
		}
	}
	if a.favRoomsValid && a.favRoomsHash == hash {
		return a.favRoomsCache
	}
	rooms := append([]platforms.Room(nil), a.library.Favorites...)
	for i, r := range rooms {
		if fresh, ok := a.libraryRooms[roomKey(r)]; ok {
			rooms[i] = fresh
		} else if a.failedFavorites[roomKey(r)] {
			rooms[i].Live = false
		}
	}
	pinned := make(map[string]bool, len(rooms))
	live := make(map[string]bool, len(rooms))
	for _, r := range rooms {
		k := roomKey(r)
		pinned[k] = a.library.Details(r).Pinned
		fresh, ok := a.libraryRooms[k]
		live[k] = ok && fresh.Live
	}
	sort.SliceStable(rooms, func(i, j int) bool {
		ip, jp := pinned[roomKey(rooms[i])], pinned[roomKey(rooms[j])]
		if ip != jp {
			return ip
		}
		return live[roomKey(rooms[i])] && !live[roomKey(rooms[j])]
	})
	a.favRoomsValid = true
	a.favRoomsHash = hash
	a.favRoomsCache = rooms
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
		// 任何进行中的刷新（含通知轮询）都不并发启动或覆写状态位，全量请求排队等它结束。
		if !notificationsOnly {
			a.fullRefreshPending = true
		}
		return false
	}
	return true
}
func (a *app) finishFavoriteRefresh(rooms []platforms.Room, results map[string]platforms.Room, now time.Time) {
	a.favRoomsValid = false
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
