package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestResumeInvitation(t *testing.T) {
	m := mail(token(10))
	var saved string
	var poll int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			b, _ := io.ReadAll(r.Body)
			if saved == "" {
				saved = string(b)
				w.WriteHeader(503)
				return
			}
			if string(b) != saved {
				t.Error("changed invitation")
			}
			return
		}
		poll++
		if poll == 1 {
			w.WriteHeader(502)
			return
		}
		enc := json.NewEncoder(w)
		for _, v := range []string{saved, m.pack(signal{Kind: "join", Room: "test"}), saved} {
			enc.Encode(map[string]string{"message": v})
		}
	}))
	defer srv.Close()
	m.base = srv.URL
	var notes []string
	m.note = func(v string) { notes = append(notes, v) }
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := m.send(ctx, signal{Kind: "hello", Room: "test"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.wait(ctx, func(v signal) bool { return v.Kind == "join" && v.Room == "test" }); err != nil {
		t.Fatal(err)
	}
	if len(notes) != 4 || !strings.Contains(notes[0], "503") || !strings.Contains(notes[2], "502") {
		t.Fatal(notes)
	}
}
func TestRelayErrors(t *testing.T) {
	for _, status := range []int{403, 429} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "15")
			w.WriteHeader(status)
		}))
		m := mail(token(10))
		m.base = srv.URL + "/secret"
		ctx, cancel := context.WithCancel(context.Background())
		m.note = func(v string) {
			if !strings.Contains(v, "15 с") {
				t.Error(v)
			}
			cancel()
		}
		_, err := m.read(ctx)
		if status == 403 && (err == nil || !strings.Contains(err.Error(), "403") || strings.Contains(err.Error(), "secret")) {
			t.Fatal(err)
		}
		if status == 429 && !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		cancel()
		srv.Close()
	}
}
