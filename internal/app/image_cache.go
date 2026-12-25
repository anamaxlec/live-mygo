//go:build darwin || windows

package app

import "container/list"

// keyLRU 跟踪键的最近使用顺序：touch 命中提升到队首，淘汰取队尾。仅由 UI 线程访问。
type keyLRU struct {
	elems map[string]*list.Element
	order list.List // front = 最近使用
}

func (l *keyLRU) Len() int { return l.order.Len() }

func (l *keyLRU) touch(key string) {
	if l.elems == nil {
		l.elems = make(map[string]*list.Element)
	}
	if el, ok := l.elems[key]; ok {
		l.order.MoveToFront(el)
		return
	}
	l.elems[key] = l.order.PushFront(key)
}

func (l *keyLRU) evictOldest() (string, bool) {
	if l == nil {
		return "", false
	}
	back := l.order.Back()
	if back == nil {
		return "", false
	}
	key := back.Value.(string)
	l.order.Remove(back)
	delete(l.elems, key)
	return key, true
}
