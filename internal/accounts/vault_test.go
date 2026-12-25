package accounts

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"live-mygo/internal/platforms"
)

type memorySecrets struct{ key []byte }

func (s *memorySecrets) Get(string) ([]byte, error) { return s.key, nil }
func (s *memorySecrets) Set(_ string, key []byte) error {
	s.key = append([]byte(nil), key...)
	return nil
}

func TestVaultEncryptsAndRejectsTampering(t *testing.T) {
	v := Vault{Dir: t.TempDir(), Secrets: &memorySecrets{}}
	cs := []Cookie{{Name: "SESSDATA", Value: "test-private-cookie", Domain: ".bilibili.com", Path: "/", Secure: true, HTTPOnly: true}}
	if err := v.Save(platforms.Bilibili, cs); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(v.Dir, "bilibili.enc")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("test-private-cookie")) {
		t.Fatal("明文 Cookie 被写入磁盘")
	}
	// Windows 不使用 POSIX 权限位，账号文件的保护来自用户目录 ACL。
	if runtime.GOOS != "windows" {
		info, _ := os.Stat(path)
		if info.Mode().Perm() != 0600 {
			t.Fatal("账号文件权限不是 0600")
		}
	}
	got, err := v.Header(platforms.Bilibili, "https://api.live.bilibili.com/room")
	if err != nil || got != "SESSDATA=test-private-cookie" {
		t.Fatalf("读取失败：%q %v", got, err)
	}
	raw[len(raw)-1] ^= 1
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = v.Load(platforms.Bilibili); err == nil {
		t.Fatal("接受了被改动的密文")
	}
}

func TestCookieScopeAndExpiry(t *testing.T) {
	cs := []Cookie{
		{Name: "SESSDATA", Value: "valid", Domain: ".bilibili.com", Path: "/", Secure: true},
		{Name: "expired", Value: "old", Domain: ".bilibili.com", Path: "/", Expires: time.Now().Add(-time.Hour)},
		{Name: "foreign", Value: "wrong", Domain: ".douyu.com", Path: "/"},
		{Name: "hostonly", Value: "one", Domain: "passport.bilibili.com", Path: "/"},
	}
	for _, u := range []string{"https://cdn.bilivideo.com/live.flv", "https://bilibili.com.evil.example/", "https://www.douyu.com/", "http://api.live.bilibili.com/"} {
		got, err := Header(platforms.Bilibili, cs, u)
		if err != nil || got != "" {
			t.Fatalf("Cookie 越界：%s %q %v", u, got, err)
		}
	}
	got, err := Header(platforms.Bilibili, cs, "https://api.live.bilibili.com/")
	if err != nil || got != "SESSDATA=valid" || strings.Contains(got, "hostonly") {
		t.Fatalf("Cookie 域或过期处理错误：%q %v", got, err)
	}
}

func TestSaveRequiresOwnPlatformLoginCookie(t *testing.T) {
	v := Vault{Dir: t.TempDir(), Secrets: &memorySecrets{}}
	if err := v.Save(platforms.Douyu, []Cookie{{Name: "acf_auth", Value: "x", Domain: ".notdouyu.com", Path: "/"}}); err == nil {
		t.Fatal("接受了其他站点的 Cookie")
	}
	if err := v.Save(platforms.Bilibili, []Cookie{{Name: "buvid3", Value: "guest", Domain: ".bilibili.com", Path: "/"}}); err == nil {
		t.Fatal("将游客会话当成登录")
	}
}

func TestQieLoginStaysWithinOfficialDomain(t *testing.T) {
	v := Vault{Dir: t.TempDir(), Secrets: &memorySecrets{}}
	cs := []Cookie{{Name: "token", Value: "synthetic-qie-login", Domain: ".qie.tv", Path: "/", Secure: true, HTTPOnly: true}}
	if err := v.Save(platforms.Qie, cs); err != nil {
		t.Fatal(err)
	}
	if got, err := v.Header(platforms.Qie, "https://www.qie.tv/swf_api/web_room/1"); err != nil || got != "token=synthetic-qie-login" {
		t.Fatal("取流接口未收到保存的登录", got, err)
	}
	for _, target := range []string{"https://cdn.qiecdn.com/live.flv", "https://qie.tv.example.com/", "http://www.qie.tv/"} {
		if got, err := v.Header(platforms.Qie, target); err != nil || got != "" {
			t.Fatal("账号 Cookie 越界", target, got, err)
		}
	}
	if err := v.Save(platforms.Qie, []Cookie{{Name: "uid", Value: "123", Domain: ".qie.tv", Path: "/"}}); err == nil {
		t.Fatal("将 uid 当成有效登录")
	}
}

func TestHuyaRequiresActiveLoginPair(t *testing.T) {
	p := platforms.Huya
	uid := Cookie{Name: "udb_uid", Value: "234", Domain: ".huya.com"}
	token := Cookie{Name: "udb_biztoken", Value: "example", Domain: "www.huya.com"}
	if HasLogin(p, []Cookie{uid}) || HasLogin(p, []Cookie{token}) || !HasLogin(p, []Cookie{uid, token}) {
		t.Fatal("虎牙登录标志识别错误")
	}
	token.Expires = time.Now().Add(-time.Hour)
	if HasLogin(p, []Cookie{uid, token}) {
		t.Fatal("过期登录仍被接受")
	}
	token.Expires = time.Time{}
	token.Domain = "huya.com.invalid"
	if HasLogin(p, []Cookie{uid, token}) {
		t.Fatal("接受了其他网站的登录标志")
	}
}
