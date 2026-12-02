package platforms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type chatTestTransport func(*http.Request) (*http.Response, error)

func (f chatTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type testCookiesByURL map[string]string

func (cookies testCookiesByURL) Header(_ Platform, target string) (string, error) {
	target, _, _ = strings.Cut(target, "?")
	return cookies[target], nil
}

func TestDouyuFailoverUsesReferencesAndConfirmsSubscription(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: []string{"www.douyu.com"}})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		for _, expected := range []string{"type@=loginreq/roomid@=24422/", "type@=joingroup/rid@=24422/gid@=-9999/"} {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			if string(data[12:len(data)-1]) != expected {
				t.Errorf("订阅包不一致：%q", data)
			}
		}
		conn.Write(ctx, websocket.MessageBinary, douyuPacket("type@=loginres/"))
		conn.Write(ctx, websocket.MessageBinary, douyuPacket("type@=chatmsg/rid@=24422/nn@=观众/txt@=hello/dms@=1/"))
		<-ctx.Done()
	}))
	defer server.Close()
	local, _ := url.Parse(server.URL)
	var ports []string
	c := NewClient(nil)
	c.HTTP = &http.Client{Transport: chatTestTransport(func(r *http.Request) (*http.Response, error) {
		ports = append(ports, r.URL.Port())
		if len(ports) < 3 {
			return nil, errors.New("TLS handshake failure")
		}
		r.URL.Scheme = local.Scheme
		r.URL.Host = local.Host
		r.Host = local.Host
		return http.DefaultTransport.RoundTrip(r)
	})}
	ready, received := false, false
	err := c.ListenChat(ctx, Douyu, "24422", func(m ChatMessage) { received = m.Text == "hello"; cancel() }, func(s string) {
		if s == "已连接" {
			ready = true
		}
	})
	if !ready || !received || !reflect.DeepEqual(ports, []string{"8501", "8502", "8503"}) {
		t.Fatalf("没有正确换端点或订阅：%v %v %v %v", ports, ready, received, err)
	}
}

func TestBilibiliChatFailoverAcrossHostList(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: []string{"live.bilibili.com"}})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var auth struct {
			UID   int64  `json:"uid"`
			Buvid string `json:"buvid"`
		}
		if len(data) < 16 || json.Unmarshal(data[16:], &auth) != nil || auth.Buvid != "account-b3" || auth.UID != 42 {
			t.Errorf("弹幕订阅应使用取 token 时的登录身份：%+v", auth)
		}
		conn.Write(ctx, websocket.MessageBinary, biliPacket([]byte(`{"code":0}`), 8))
		conn.Write(ctx, websocket.MessageBinary, biliPacket([]byte(`{"cmd":"DANMU_MSG","info":[[0,1,25,16777215],"多节点成功",[7,"观众"]]}`), 5))
		<-ctx.Done()
	}))
	defer server.Close()
	local, _ := url.Parse(server.URL)
	var triedHosts []string
	c := NewClient(nil)
	c.HTTP = &http.Client{Transport: chatTestTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/x/frontend/finger/spi":
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"code":0,"data":{"b_3":"guest-b3","b_4":"guest-b4"}}`))}, nil
		case "/x/web-interface/nav":
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"code":0,"data":{"wbi_img":{"img_url":"https://i0.hdslb.com/bfs/wbi/7cd084941338484aae1ad9425b84077c.png","sub_url":"https://i0.hdslb.com/bfs/wbi/4932caff0ff746eab6f01bf08b70ac45.png"}}}`))}, nil
		case "/xlive/web-room/v1/index/getDanmuInfo":
			if cookie := r.Header.Get("Cookie"); cookie != "buvid3=account-b3; DedeUserID=42" {
				t.Errorf("取 token 使用了错误的身份：%q", cookie)
			}
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"code":0,"data":{"token":"tok","host_list":[{"host":"bad.chat.bilibili.com","wss_port":2245},{"host":"good.chat.bilibili.com","wss_port":443}]}}`))}, nil
		case "/sub":
			triedHosts = append(triedHosts, r.URL.Host)
			if r.URL.Hostname() == "bad.chat.bilibili.com" {
				if cookie := r.Header.Get("Cookie"); cookie != "node=first" {
					t.Errorf("首选节点收到错误 Cookie：%q", cookie)
				}
				return nil, errors.New("connection refused")
			}
			if cookie := r.Header.Get("Cookie"); cookie != "node=second" {
				t.Errorf("备用节点收到错误 Cookie：%q", cookie)
			}
			r.URL.Scheme = local.Scheme
			r.URL.Host = local.Host
			r.Host = local.Host
			return http.DefaultTransport.RoundTrip(r)
		default:
			t.Fatalf("意外请求：%s", r.URL)
			return nil, nil
		}
	})}
	if _, err := c.biliGuest(ctx); err != nil {
		t.Fatal(err)
	}
	c.Cookies = testCookiesByURL{
		"https://api.bilibili.com/": "buvid3=account-b3",
		"https://api.live.bilibili.com/xlive/web-room/v1/index/getDanmuInfo": "buvid3=account-b3; DedeUserID=42",
		"https://bad.chat.bilibili.com:2245/sub":                             "node=first",
		"https://good.chat.bilibili.com/sub":                                 "node=second",
	}
	ready, received := false, false
	err := c.ListenChat(ctx, Bilibili, "6", func(m ChatMessage) { received = m.Text == "多节点成功"; cancel() }, func(s string) {
		if s == "已连接" {
			ready = true
		}
	})
	if !ready || !received || !reflect.DeepEqual(triedHosts, []string{"bad.chat.bilibili.com:2245", "good.chat.bilibili.com"}) {
		t.Fatalf("B 站弹幕未按 host_list 故障转移：%v %v %v %v", triedHosts, ready, received, err)
	}
}

func TestDouyuSuperChatAndRoomIsolation(t *testing.T) {
	escape := func(s string) string { return strings.NewReplacer("@", "@A", "/", "@S").Replace(s) }
	nested := "nn@=观众/txt@=支持/uid@=42/"
	packet := douyuPacket("type@=comm_chatmsg/rid@=24422/cprice@=3000/chatmsg@=" + escape(nested) + "/")
	old := douyuPacket("type@=chatmsg/rid@=666/nn@=旧房间/txt@=错误消息/")
	var got []ChatMessage
	_, err := decodeDouyu(append(old, packet...), func(m ChatMessage) { got = append(got, m) }, func() {}, "24422")
	if err != nil || len(got) != 1 || got[0].Kind != "superchat" || got[0].Price != 30 || got[0].Text != "支持" {
		t.Fatalf("斗鱼醒目留言/房间隔离失败：%+v %v", got, err)
	}
}

func TestRoomInfoReadsMetadataWithoutStreamSigning(t *testing.T) {
	for _, p := range []Platform{Bilibili, Douyu} {
		t.Run(string(p), func(t *testing.T) {
			c := NewClient(nil)
			count := 0
			c.HTTP = &http.Client{Transport: chatTestTransport(func(r *http.Request) (*http.Response, error) {
				count++
				body := `{"code":0,"data":{"room_id":6,"live_status":1,"title":"test","keyframe":"https://example.com/cover.png"}}`
				if p == Douyu {
					body = `{"room":{"room_id":24422,"show_status":2,"room_name":"test","nickname":"anchor"}}`
				}
				if !strings.Contains(r.URL.Path, "get_info") && !strings.Contains(r.URL.Path, "betard") {
					t.Error("刷新关注不应取流")
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
			})}
			r, err := c.RoomInfo(context.Background(), p, map[Platform]string{Bilibili: "6", Douyu: "24422"}[p])
			if err != nil || count != 1 || r.Title != "test" || r.Live != (p == Bilibili) {
				t.Fatal(fmt.Sprintf("元信息失败：%+v %v", r, err))
			}
		})
	}
}
