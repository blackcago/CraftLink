package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var version = "v4.0.0"

const repo = "blackcago/CraftLink"

type asset struct {
	Name   string
	URL    string `json:"browser_download_url"`
	Digest string
	Size   int64
}
type release struct {
	Tag    string `json:"tag_name"`
	Assets []asset
}

var client = &http.Client{Timeout: 90 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
	h := r.URL.Hostname()
	if len(via) > 6 || r.URL.Scheme != "https" || (h != "github.com" && !strings.HasSuffix(h, ".githubusercontent.com")) {
		return fmt.Errorf("Недопустимый адрес загрузки")
	}
	return nil
}}

func newer(a, b string) bool {
	re := regexp.MustCompile("^v[0-9]{1,9}([.][0-9]{1,9}){2}$")
	if !re.MatchString(a) || !re.MatchString(b) {
		return false
	}
	for i, s := range strings.Split(a[1:], ".") {
		n, _ := strconv.Atoi(s)
		m, _ := strconv.Atoi(strings.Split(b[1:], ".")[i])
		if n != m {
			return n > m
		}
	}
	return false
}
func latest() (release, error) {
	var r release
	res, e := client.Get("https://api.github.com/repos/" + repo + "/releases/latest")
	if e != nil {
		return r, e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return r, fmt.Errorf("GitHub • %s", res.Status)
	}
	e = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&r)
	return r, e
}
func (r release) binary() (asset, error) {
	for _, a := range r.Assets {
		if newer(r.Tag, version) && a.Name == "CraftLink.exe" && a.URL == "https://github.com/"+repo+"/releases/download/"+r.Tag+"/CraftLink.exe" && a.Size > 0 && a.Size < 100<<20 && regexp.MustCompile("^sha256:[a-f0-9]{64}$").MatchString(a.Digest) {
			return a, nil
		}
	}
	return asset{}, fmt.Errorf("Нет проверяемой сборки для Windows")
}
func verify(a asset, src io.Reader, out io.Writer) error {
	h := sha256.New()
	n, e := io.Copy(io.MultiWriter(out, h), io.LimitReader(src, a.Size+1))
	if e != nil {
		return e
	}
	if n != a.Size || fmt.Sprintf("sha256:%x", h.Sum(nil)) != a.Digest {
		return fmt.Errorf("Размер или SHA-256 файла не совпадает с GitHub")
	}
	return nil
}
func install(r release) error {
	a, e := r.binary()
	if e != nil {
		return e
	}
	path, e := os.Executable()
	if e != nil {
		return e
	}
	res, e := client.Get(a.URL)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("GitHub • %s", res.Status)
	}
	tmp, e := os.CreateTemp(filepath.Dir(path), ".craftlink-*.exe")
	if e != nil {
		return e
	}
	defer os.Remove(tmp.Name())
	e = verify(a, res.Body, tmp)
	ce := tmp.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	old := path + "." + version + ".bak"
	if _, e = os.Stat(old); !os.IsNotExist(e) {
		return fmt.Errorf("Сохраните предыдущую копию %s в другой папке", old)
	}
	if e = os.Rename(path, old); e != nil {
		return e
	}
	if e = os.Rename(tmp.Name(), path); e != nil {
		os.Rename(old, path)
		return e
	}
	if e = exec.Command(path).Start(); e != nil {
		os.Rename(path, tmp.Name())
		os.Rename(old, path)
		return e
	}
	return nil
}
