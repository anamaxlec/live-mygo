package platforms

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

type biliCodec struct {
	Name     string `json:"codec_name"`
	Current  int    `json:"current_qn"`
	Accepted []int  `json:"accept_qn"`
	Base     string `json:"base_url"`
	URLs     []struct {
		Host  string `json:"host"`
		Extra string `json:"extra"`
	} `json:"url_info"`
}
type biliPlay struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		LiveStatus  int `json:"live_status"`
		PlayURLInfo struct {
			PlayURL struct {
				Descriptions []struct {
					ID   int    `json:"qn"`
					Name string `json:"desc"`
				} `json:"g_qn_desc"`
				Streams []struct {
					Formats []struct {
						Name   string      `json:"format_name"`
						Codecs []biliCodec `json:"codec"`
					} `json:"format"`
				} `json:"stream"`
			} `json:"playurl"`
		} `json:"playurl_info"`
	} `json:"data"`
}

func (c *Client) bilibili(ctx context.Context, id string, quality int, route ...string) (*Stream, error) {
	ref := "https://live.bilibili.com/" + id
	var detail struct {
		Code int `json:"code"`
		Data struct {
			ID       int64  `json:"room_id"`
			Title    string `json:"title"`
			Status   int    `json:"live_status"`
			UID      int64  `json:"uid"`
			Cover    string `json:"user_cover"`
			Keyframe string `json:"keyframe"`
			Category string `json:"area_name"`
		} `json:"data"`
	}
	if err := c.request(ctx, Bilibili, http.MethodGet, "https://api.live.bilibili.com/room/v1/Room/get_info?room_id="+id, ref, nil, &detail); err != nil {
		return nil, err
	}
	if detail.Code != 0 {
		return nil, fmt.Errorf("B 站房间信息请求失败（code %d）", detail.Code)
	}
	if detail.Data.ID == 0 {
		return nil, errors.New("未找到 B 站直播间")
	}
	id = strconv.FormatInt(detail.Data.ID, 10)
	if detail.Data.Status != 1 {
		return nil, errors.New("该 B 站房间当前未开播")
	}
	if quality < 0 {
		quality = 10000
	}
	var anchorCh chan string
	var metaCancel context.CancelFunc
	if detail.Data.UID > 0 {
		anchorCh = make(chan string, 1)
		var metaCtx context.Context
		metaCtx, metaCancel = context.WithTimeout(ctx, 2*time.Second)
		defer metaCancel()
		go func(uid int64) {
			var owner struct {
				Data struct {
					Info struct {
						Name string `json:"uname"`
					} `json:"info"`
				} `json:"data"`
			}
			if c.request(metaCtx, Bilibili, http.MethodGet, "https://api.live.bilibili.com/live_user/v1/Master/info?uid="+strconv.FormatInt(uid, 10), ref, nil, &owner) == nil {
				anchorCh <- owner.Data.Info.Name
				return
			}
			anchorCh <- ""
		}(detail.Data.UID)
	}
	q := url.Values{"room_id": {id}, "protocol": {"0,1"}, "format": {"0,1,2"}, "codec": {"0,1"}, "platform": {"web"}, "qn": {strconv.Itoa(quality)}, "ptype": {"8"}}
	stream, err := c.biliStream(ctx, "https://api.live.bilibili.com/xlive/web-room/v2/index/getRoomPlayInfo?"+q.Encode(), ref)
	if err != nil {
		return nil, err
	}
	cover := detail.Data.Cover
	if cover == "" {
		cover = detail.Data.Keyframe
	}
	stream.Room = Room{Platform: Bilibili, ID: id, Title: detail.Data.Title, Live: true, Cover: cover, Category: detail.Data.Category}
	if anchorCh != nil {
		stream.Room.Anchor = <-anchorCh
	}
	for i := range stream.Sources {
		stream.Sources[i].Headers, err = c.mediaHeaders(Bilibili, stream.Sources[i].URL, "https://live.bilibili.com/"+id)
		if err != nil {
			return nil, err
		}
	}
	if len(route) == 0 || !stream.SelectSource(route[0]) {
		stream.SelectSource(stream.Sources[0].ID)
	}
	return stream, nil
}

func (c *Client) biliStream(ctx context.Context, target, ref string) (*Stream, error) {
	request, err := c.newRequest(ctx, Bilibili, http.MethodGet, target, ref, nil)
	if err != nil {
		return nil, err
	}
	var play biliPlay
	response, err := c.requestJSON(request, Bilibili, &play)
	if err == nil {
		stream, parseErr := parseBiliPlay(play)
		if parseErr == nil {
			return stream, nil
		}
		err = parseErr
	} else if response == nil || response.StatusCode != http.StatusUnauthorized &&
		response.StatusCode != http.StatusForbidden && response.StatusCode != http.StatusPreconditionFailed {
		return nil, err
	}
	if _, cookieErr := request.Cookie("buvid3"); cookieErr == nil {
		return nil, err
	}
	// 首次取流无可用地址时，再尝试补充游客标识。
	guestCtx, cancel := context.WithTimeout(ctx, time.Second)
	_, guestErr := c.biliGuest(guestCtx)
	cancel()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if guestErr != nil {
		return nil, err
	}
	play = biliPlay{}
	if err := c.request(ctx, Bilibili, http.MethodGet, target, ref, nil, &play); err != nil {
		return nil, err
	}
	return parseBiliPlay(play)
}

func parseBiliPlay(play biliPlay) (*Stream, error) {
	if play.Code != 0 {
		return nil, fmt.Errorf("B 站取流失败（code %d）", play.Code)
	}
	type candidate struct {
		url, format string
		codec       biliCodec
		score       int
	}
	var avcCandidates, hevcCandidates []candidate
	names := map[int]string{}
	p := play.Data.PlayURLInfo.PlayURL
	for _, d := range p.Descriptions {
		names[d.ID] = d.Name
	}
	for _, s := range p.Streams {
		for _, f := range s.Formats {
			for _, co := range f.Codecs {
				isAVC := co.Name == "avc" || co.Name == ""
				isHEVC := co.Name == "hevc"
				if !isAVC && !isHEVC {
					continue
				}
				for _, u := range co.URLs {
					raw := u.Host + co.Base + u.Extra
					parsed, err := url.Parse(raw)
					if err != nil || parsed.Scheme != "https" && parsed.Scheme != "http" || parsed.Hostname() == "" {
						continue
					}
					score := 0
					if f.Name != "flv" {
						score += 2
					}
					if strings.Contains(parsed.Hostname(), "mcdn") {
						score += 4
					}
					if parsed.Scheme != "https" {
						score++
					}
					item := candidate{raw, f.Name, co, score}
					if isAVC {
						avcCandidates = append(avcCandidates, item)
					} else {
						hevcCandidates = append(hevcCandidates, item)
					}
				}
			}
		}
	}
	candidates := avcCandidates
	if len(candidates) == 0 {
		candidates = hevcCandidates
	}
	if len(candidates) == 0 {
		return nil, errors.New("B 站未返回可播放的直播流；可在账号设置中登录后重试")
	}
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].score < candidates[j].score })
	chosen := candidates[0]
	result := &Stream{URL: chosen.url, Format: chosen.format, QualityID: chosen.codec.Current}
	seen := map[string]bool{}
	for _, item := range candidates {
		if item.codec.Current != chosen.codec.Current {
			continue
		}
		u, _ := url.Parse(item.url)
		id := u.Hostname() + "|" + item.format
		if seen[id] {
			continue
		}
		seen[id] = true
		format := "FLV"
		if item.format != "flv" {
			format = "HLS"
		}
		result.Sources = append(result.Sources, Source{ID: id, Name: fmt.Sprintf("线路 %d", len(result.Sources)+1), Format: format, URL: item.url})
	}
	result.SourceID = result.Sources[0].ID
	for _, id := range chosen.codec.Accepted {
		name := names[id]
		if name == "" {
			name = strconv.Itoa(id)
		}
		result.Qualities = append(result.Qualities, Quality{id, name})
	}
	return result, nil
}
