package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestInvitation(t *testing.T) {
	c := token(10)
	if v, e := shortCode(strings.ToLower(prettyCode(c))); e != nil || v != c {
		t.Fatal(v, e)
	}
	a := mail(c)
	s := signal{Name: "Кот", SDP: "example"}
	b := a.pack(s)
	if v, ok := a.unpack(b); !ok || v != s {
		t.Fatal(v)
	}
	if _, ok := mail(token(10)).unpack(b); ok {
		t.Fatal("wrong code")
	}
	if _, ok := a.unpack("bad"); ok {
		t.Fatal("invalid")
	}
}
func TestFriends(t *testing.T) {
	var mu sync.Mutex
	box := map[string][]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		k := strings.TrimSuffix(r.URL.Path, "/json")
		if r.Method == "POST" {
			b, _ := io.ReadAll(r.Body)
			box[k] = append(box[k], string(b))
			return
		}
		for _, v := range box[k] {
			json.NewEncoder(w).Encode(map[string]string{"message": v})
		}
	}))
	defer srv.Close()
	original := relay
	relay = srv.URL
	defer func() { relay = original }()
	c := token(10)
	h := contact{Secret: c, Host: true}
	g := contact{Secret: c}
	for i := 0; i < 2; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		type answer struct {
			p *peer
			f contact
			e error
		}
		done := make(chan answer, 2)
		for _, f := range []contact{h, g} {
			go func() {
				name := "Гость"
				if f.Host {
					name = "Хозяин"
				}
				p, friend, e := (pairing{contact: f, Me: name, Saved: i > 0, Note: func(string) {}, Confirm: func(n string) bool { return n == "Гость" }}).connect(ctx)
				done <- answer{p, friend, e}
			}()
		}
		a, b := <-done, <-done
		cancel()
		if a.e != nil || b.e != nil {
			t.Fatal(a.e, b.e)
		}
		a.p.stop()
		b.p.stop()
		h, g = a.f, b.f
		if !h.Host {
			h, g = g, h
		}
		if h.Name != "Гость" || g.Name != "Хозяин" || h.Secret != g.Secret || h.Secret == c {
			t.Fatal("contact mismatch")
		}
	}
}
func TestLiveEnvelope(t *testing.T) {
	if os.Getenv("CRAFTLINK_CHECK_RELAY") != "1" {
		t.Skip()
	}
	m := mail(token(10))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if e := m.send(ctx, signal{Kind: "test"}); e != nil {
		t.Fatal(e)
	}
	if _, e := m.wait(ctx, func(v signal) bool { return v.Kind == "test" }); e != nil {
		t.Fatal(e)
	}
}
