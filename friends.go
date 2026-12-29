package main

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	w "github.com/pion/webrtc/v4"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"
)

type contact struct {
	Name, Secret string
	Host         bool
}
type signal struct{ Kind, Room, ID, Name, SDP string }
type mailbox struct {
	base string
	box  cipher.AEAD
}

var relay = "https://ntfy.sh"
var signalClient = &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
var offline = errors.New("Не удалось связаться с ntfy.sh. Попробуйте ещё раз или откройте «Вручную».")
var alphabet = base32.NewEncoding("ABCDEFGHJKLMNPQRSTUVWXYZ23456789").WithPadding(base32.NoPadding)

func token(n int) string { b := make([]byte, n); rand.Read(b); return alphabet.EncodeToString(b) }
func shortCode(raw string) (string, error) {
	v := strings.ToUpper(strings.Join(strings.Fields(strings.ReplaceAll(raw, "-", "")), ""))
	if _, e := alphabet.DecodeString(v); e != nil || len(v) != 16 {
		return "", errors.New("Нужен код из 16 символов. Скопируйте его с вкладки «Друзья».")
	}
	return v, nil
}
func prettyCode(v string) string { return v[:4] + "-" + v[4:8] + "-" + v[8:12] + "-" + v[12:] }
func nickname(raw string) string {
	var out []rune
	for _, r := range strings.TrimSpace(raw) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(" _-.", r) {
			out = append(out, r)
		}
		if len(out) >= 22 {
			break
		}
	}
	if len(out) == 0 {
		return "Игрок"
	}
	return string(out)
}
func mail(secret string) mailbox {
	k := sha256.Sum256([]byte("CraftLink/key/" + secret))
	ch := sha256.Sum256([]byte("CraftLink/topic/" + secret))
	block, _ := aes.NewCipher(k[:])
	a, _ := cipher.NewGCM(block)
	return mailbox{fmt.Sprintf("%s/cl4-%x", relay, ch[:20]), a}
}
func (m mailbox) pack(s signal) string {
	var buf bytes.Buffer
	z := zlib.NewWriter(&buf)
	json.NewEncoder(z).Encode(s)
	z.Close()
	nonce := make([]byte, m.box.NonceSize())
	rand.Read(nonce)
	return base64.RawURLEncoding.EncodeToString(m.box.Seal(nonce, nonce, buf.Bytes(), nil))
}
func (m mailbox) unpack(v string) (s signal, ok bool) {
	b, e := base64.RawURLEncoding.DecodeString(v)
	n := m.box.NonceSize()
	if e != nil || len(b) < n {
		return
	}
	plain, e := m.box.Open(nil, b[:n], b[n:], nil)
	if e != nil {
		return
	}
	z, e := zlib.NewReader(bytes.NewReader(plain))
	if e != nil {
		return
	}
	defer z.Close()
	ok = json.NewDecoder(io.LimitReader(z, 65536)).Decode(&s) == nil
	return
}
func (m mailbox) send(ctx context.Context, s signal) error {
	body := m.pack(s)
	if len(body) > 4096 {
		return errors.New("Слишком много сетевых адресов. Используйте вкладку «Вручную».")
	}
	q, e := http.NewRequestWithContext(ctx, "POST", m.base, strings.NewReader(body))
	if e != nil {
		return e
	}
	q.Header.Set("Firebase", "no")
	q.Header.Set("Content-Type", "text/plain")
	r, e := signalClient.Do(q)
	if e != nil {
		return offline
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return offline
	}
	return nil
}
func (m mailbox) read(ctx context.Context) ([]signal, error) {
	q, e := http.NewRequestWithContext(ctx, "GET", m.base+"/json?poll=1&since=5m&nonce="+token(8), nil)
	if e != nil {
		return nil, e
	}
	r, e := signalClient.Do(q)
	if e != nil {
		return nil, offline
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return nil, offline
	}
	var out []signal
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	for {
		var v struct{ Message string }
		if e = dec.Decode(&v); e == io.EOF {
			break
		} else if e != nil {
			return nil, offline
		}
		if s, ok := m.unpack(v.Message); ok {
			out = append(out, s)
		}
	}
	return out, nil
}
func (m mailbox) wait(ctx context.Context, match func(signal) bool) (signal, error) {
	for {
		events, e := m.read(ctx)
		if e != nil {
			return signal{}, e
		}
		for i := len(events) - 1; i >= 0; i-- {
			if match(events[i]) {
				return events[i], nil
			}
			if events[i].Kind == "hello" {
				break
			}
		}
		select {
		case <-ctx.Done():
			return signal{}, ctx.Err()
		case <-time.After(2300 * time.Millisecond):
		}
	}
}

type pairing struct {
	contact
	Me      string
	Saved   bool
	Servers []w.ICEServer
	Note    func(string)
	Confirm func(string) bool
}

func (f pairing) connect(ctx context.Context) (result *peer, friend contact, err error) {
	m := mail(f.Secret)
	room, id := token(16), token(16)
	var incoming signal
	if f.Host {
		if err = m.send(ctx, signal{Kind: "hello", Room: room}); err != nil {
			return
		}
		f.Note("Ждём друга…")
		incoming, err = m.wait(ctx, func(v signal) bool { return v.Kind == "join" && v.Room == room })
		if err != nil {
			return
		}
		id = incoming.ID
		if !f.Confirm(nickname(incoming.Name)) {
			m.send(ctx, signal{Kind: "no", Room: room, ID: id})
			err = errors.New("Запрос отклонён")
			return
		}
	} else {
		f.Note("Ищем приглашение…")
		room = ""
		for {
			incoming, err = m.wait(ctx, func(v signal) bool {
				return (v.Kind == "hello" && v.Room != room) || (v.Room == room && v.ID == id && (v.Kind == "offer" || v.Kind == "no"))
			})
			if err != nil {
				return
			}
			if incoming.Kind == "no" {
				err = errors.New("Друг отклонил запрос")
				return
			}
			if incoming.Kind == "offer" {
				break
			}
			room = incoming.Room
			if err = m.send(ctx, signal{Kind: "join", Room: room, ID: id, Name: f.Me}); err != nil {
				return
			}
			f.Note("Запрос отправлен. Ждём подтверждения…")
		}
	}
	f.Note("Соединяем компьютеры…")
	p, e := start(f.Host, f.Servers)
	if e != nil {
		err = e
		return
	}
	defer func() {
		if result == nil {
			p.stop()
		}
	}()
	payload, e := p.code(incoming.SDP)
	if e != nil {
		err = e
		return
	}
	kind := "answer"
	if f.Host {
		kind = "offer"
	}
	if err = m.send(ctx, signal{Kind: kind, Room: room, ID: id, SDP: payload, Name: f.Me}); err != nil {
		return
	}
	if f.Host {
		answer, e := m.wait(ctx, func(v signal) bool { return v.Room == room && v.ID == id && v.Kind == "answer" })
		if e != nil {
			err = e
			return
		}
		if err = p.apply(answer.SDP, w.SDPTypeAnswer); err != nil {
			return
		}
	}
	timer := time.NewTimer(45 * time.Second)
	defer timer.Stop()
	for p.dc.ReadyState() != w.DataChannelStateOpen {
		select {
		case <-ctx.Done():
			err = ctx.Err()
			return
		case <-timer.C:
			err = errors.New("Нет прямой связи. Попробуйте TURN в настройках.")
			return
		case <-time.After(150 * time.Millisecond):
		}
	}
	friend = f.contact
	if !f.Saved {
		friend.Name = nickname(incoming.Name)
		if f.Host {
			friend.Secret = token(20)
			err = p.send(packet{Op: "contact", Data: []byte(friend.Secret)})
			if err != nil {
				return
			}
		} else {
			select {
			case friend.Secret = <-p.friendKey:
			case <-time.After(10 * time.Second):
				err = errors.New("Не удалось сохранить контакт")
				return
			case <-ctx.Done():
				err = ctx.Err()
				return
			}
		}
	}
	result = p
	return
}

func contactID(secret string) string {
	sum := sha256.Sum256([]byte("CraftLink/badge/" + secret))
	return alphabet.EncodeToString(sum[:3])
}
