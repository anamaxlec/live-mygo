//go:build darwin || windows

package app

import (
	"net/url"
	"path"
	"strings"

	"live-mygo/internal/platforms"
)

// Media Foundation 的公开接口不能设置请求头，只试播能够直接访问的线路。
func mediaFoundationSource(stream *platforms.Stream) string {
	if stream == nil {
		return ""
	}
	if canPreviewMediaFoundation(stream.URL, stream.Format, stream.Headers) {
		return stream.URL
	}
	for _, source := range stream.Sources {
		if canPreviewMediaFoundation(source.URL, source.Format, source.Headers) {
			return source.URL
		}
	}
	return ""
}

func canPreviewMediaFoundation(source, format string, headers map[string]string) bool {
	u, err := url.Parse(source)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Scheme != "https" && u.Scheme != "http" {
		return false
	}
	extension := strings.ToLower(path.Ext(u.Path))
	if extension == ".flv" {
		return false
	}
	switch strings.ToUpper(strings.TrimSpace(format)) {
	case "HLS", "MP4":
	case "":
		switch extension {
		case ".m3u8", ".mp4", ".m4v", ".mov":
		default:
			return false
		}
	default:
		return false
	}
	for name, value := range headers {
		if strings.TrimSpace(value) == "" {
			continue
		}
		switch strings.ToLower(name) {
		case "user-agent", "referer", "origin":
			// 普通浏览器请求头可能是可选的，无法直连时回到原线路。
		default:
			return false
		}
	}
	return true
}

func (a *app) closeMediaFoundationPreview() {
	if a.mediaFoundationWin != nil {
		a.mediaFoundationWin.Close()
	}
}
