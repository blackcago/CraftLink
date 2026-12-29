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
func TestLiveFriends(t *testing.T) {
	if os.Getenv("CRAFTLINK_CHECK_MQTT") != "1" {
		t.Skip()
	}
	testPairing(t, true)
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
	testPairing(t, false)
}
func testPairing(t *testing.T, live bool) {
	c := token(10)
	h := contact{Secret: c, Host: true}
	g := contact{Secret: c}
	for i := 0; i < 2; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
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
				p, friend, e := (pairing{Live: live, contact: f, Me: name, Saved: i > 0, Note: func(string) {}, Confirm: func(n string) bool { return n == "Гость" }}).connect(ctx)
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

func TestLiveSingleBroker(t *testing.T) {
	if os.Getenv("CRAFTLINK_CHECK_MQTT") != "1" {
		t.Skip()
	}
	saved := brokers
	defer func() { brokers = saved }()
	for _, b := range saved {
		brokers = []string{"wss://127.0.0.1:1/mqtt", b}
		t.Run(b, func(t *testing.T) { testPairing(t, true) })
	}
}

func TestRoomCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := openRoom(ctx, token(10), nil); err != context.Canceled {
		t.Fatal(err)
	}
}

func TestLiveRoomReplay(t *testing.T) {
	r := liveRoom{box: mail(token(10)), queues: []chan string{make(chan string, 1), make(chan string, 1)}, incoming: make(chan signal, 2)}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for _, kind := range []string{"hello", "offer"} {
		if err := r.send(ctx, signal{Kind: kind}); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range r.queues {
		v, ok := r.box.unpack(<-q)
		if !ok || v.Kind != "offer" {
			t.Fatal("outdated message")
		}
	}
	r.incoming <- signal{Kind: "answer", Room: "old"}
	r.incoming <- signal{Kind: "answer", Room: "current"}
	if _, err := r.wait(ctx, func(v signal) bool { return v.Room == "current" }); err != nil {
		t.Fatal(err)
	}
}
