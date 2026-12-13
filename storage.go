package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"golang.org/x/term"
)

const maxConfig = 16 << 20
const refresh = 24 * time.Hour

type profile struct {
	Name    string
	Source  string
	Data    []byte
	Updated time.Time
	Choices map[string]string
}
type library struct {
	Active   int
	Profiles []profile
	path     string
}

func readLibrary(path string) (library, error) {
	l := library{path: path}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return l, nil
	}
	if err != nil || json.Unmarshal(b, &l) != nil || l.Active < 0 || l.Active >= len(l.Profiles) {
		return library{}, errors.New("本地配置库无法读取，请检查权限或从备份恢复")
	}
	return l, nil
}

// Replace only after a complete write. Never persist an unvalidated download.
func (l library) save() error {
	data, err := json.Marshal(l)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(l.path), ".save-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), l.path)
}
func (l library) list() {
	for i, p := range l.Profiles {
		mark := " "
		if i == l.Active {
			mark = "*"
		}
		kind := "本地"
		if p.Source != "" {
			kind = "订阅"
		}
		fmt.Printf("%s %d  %-14s  %s  %s\n", mark, i+1, clean(p.Name), kind, p.Updated.Local().Format("2006-01-02 15:04"))
	}
	if len(l.Profiles) == 0 {
		fmt.Println("尚未导入配置。")
	}
}
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)
}
func bounded(r io.Reader) ([]byte, error) {
	data, e := io.ReadAll(io.LimitReader(r, maxConfig+1))
	if e != nil || len(data) == 0 || len(data) > maxConfig {
		return nil, errors.New("配置为空、读取失败或超过 16 MiB")
	}
	return data, nil
}
func local(path string) ([]byte, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, errors.New("无法打开配置文件")
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() {
		return nil, errors.New("请选择普通 YAML 文件")
	}
	return bounded(f)
}
func validURL(s string) bool {
	u, e := url.Parse(s)
	return e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Fragment == ""
}

var client = &http.Client{Timeout: 25 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 || !validURL(req.URL.String()) {
		return errors.New("拒绝重定向")
	}
	req.Header.Del("Referer")
	return nil
}}

func download(ctx context.Context, s string) ([]byte, error) {
	if !validURL(s) {
		return nil, errors.New("需要 HTTPS 订阅网址")
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, s, nil)
	if e != nil {
		return nil, errors.New("网址无效")
	}
	req.Header.Set("User-Agent", "clash.meta/flclash-cli-"+version)
	res, e := client.Do(req)
	if e != nil {
		return nil, errors.New("订阅下载失败，请检查网络、证书或链接")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("订阅服务返回 HTTP %d", res.StatusCode)
	}
	return bounded(res.Body)
}
func (l *library) add(ctx context.Context, args []string) error {
	if len(args) < 1 || len(args) > 2 {
		return errors.New("用法：import 文件路径或 --url [配置名]")
	}
	p := profile{Updated: time.Now()}
	var e error
	if args[0] == "--url" {
		fmt.Print("HTTPS 订阅网址（隐藏输入）> ")
		raw, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Println()
		if err != nil {
			return errors.New("需要交互式终端")
		}
		p.Source = strings.TrimSpace(string(raw))
		p.Name = fmt.Sprintf("订阅-%d", len(l.Profiles)+1)
		p.Data, e = download(ctx, p.Source)
	} else {
		p.Name = strings.TrimSuffix(filepath.Base(args[0]), filepath.Ext(args[0]))
		p.Data, e = local(args[0])
	}
	if e != nil {
		return e
	}
	if len(args) == 2 {
		p.Name = args[1]
	}
	p.Name = clean(strings.TrimSpace(p.Name))
	if p.Name == "" || strings.Contains(p.Name, "://") {
		return errors.New("请指定不含网址的配置名")
	}
	for _, old := range l.Profiles {
		if old.Name == p.Name {
			return errors.New("重名，请在导入命令末尾加一个不同的配置名")
		}
	}
	if _, e := parse(p.Data); e != nil {
		return e
	}
	l.Active = len(l.Profiles)
	l.Profiles = append(l.Profiles, p)
	if e = l.save(); e != nil {
		return errors.New("保存配置失败")
	}
	fmt.Printf("已导入并选中 %s。\n", p.Name)
	return nil
}
