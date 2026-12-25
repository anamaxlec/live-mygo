package library

import (
	"strings"

	"live-mygo/internal/platforms"
)

type blockedUserRule struct {
	platform platforms.Platform
	id, name string
}

// ChatFilter 是 Preferences 屏蔽规则的预编译快照。
// 关键词小写和用户名去空白只做一次，避免逐条消息或每帧界面构建重复处理规则。
type ChatFilter struct {
	keywords []string
	users    []blockedUserRule
}

func CompileChatFilter(p Preferences) *ChatFilter {
	if !p.FilterEnabled {
		return nil
	}
	f := &ChatFilter{keywords: make([]string, 0, len(p.BlockedKeywords)), users: make([]blockedUserRule, 0, len(p.BlockedUsers))}
	for _, keyword := range p.BlockedKeywords {
		if keyword = strings.ToLower(strings.TrimSpace(keyword)); keyword != "" {
			f.keywords = append(f.keywords, keyword)
		}
	}
	for _, user := range p.BlockedUsers {
		rule := blockedUserRule{platform: user.Platform, id: user.ID, name: strings.TrimSpace(user.Name)}
		if rule.id != "" || rule.name != "" {
			f.users = append(f.users, rule)
		}
	}
	return f
}

func (f *ChatFilter) Blocks(platform platforms.Platform, msg platforms.ChatMessage) bool {
	if f == nil {
		return false
	}
	if len(f.keywords) > 0 {
		text := strings.ToLower(msg.Text)
		for _, keyword := range f.keywords {
			if strings.Contains(text, keyword) {
				return true
			}
		}
	}
	if len(f.users) == 0 {
		return false
	}
	user := ""
	for _, rule := range f.users {
		if rule.platform != platform {
			continue
		}
		if rule.id != "" && msg.UserID != "" {
			if rule.id == msg.UserID {
				return true
			}
			continue
		}
		if rule.name != "" {
			if user == "" {
				user = strings.TrimSpace(msg.User)
			}
			if strings.EqualFold(rule.name, user) {
				return true
			}
		}
	}
	return false
}

func (p Preferences) Blocks(platform platforms.Platform, msg platforms.ChatMessage) bool {
	return CompileChatFilter(p).Blocks(platform, msg)
}

// FilterCache 在 UI 线程缓存编译后的规则；规则未变化时直接复用，避免每次构建列表重算。
type FilterCache struct {
	valid    bool
	enabled  bool
	keywords []string
	users    []BlockedUser
	compiled *ChatFilter
}

func (c *FilterCache) Get(p Preferences) *ChatFilter {
	if c.valid && c.enabled == p.FilterEnabled &&
		equalStrings(c.keywords, p.BlockedKeywords) && equalBlockedUsers(c.users, p.BlockedUsers) {
		return c.compiled
	}
	c.valid = true
	c.enabled = p.FilterEnabled
	c.keywords = append(c.keywords[:0], p.BlockedKeywords...)
	c.users = append(c.users[:0], p.BlockedUsers...)
	c.compiled = CompileChatFilter(p)
	return c.compiled
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func equalBlockedUsers(a, b []BlockedUser) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
