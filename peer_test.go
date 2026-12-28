package main

import (
	w "github.com/pion/webrtc/v4"
	"net"
	"testing"
	"time"
)

func TestPair(t *testing.T) {
	a, e := start(true, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer a.stop()
	b, e := start(false, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer b.stop()
	x, e := a.code("")
	if e != nil {
		t.Fatal(e)
	}
	y, e := b.code(x)
	if e != nil {
		t.Fatal(e)
	}
	if e = a.apply(y, w.SDPTypeAnswer); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 100 && a.dc.ReadyState() != w.DataChannelStateOpen; i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if a.dc.ReadyState() != w.DataChannelStateOpen {
		t.Fatal("ICE")
	}
	if b.listen("tcp", 23455, 23456) == nil {
		t.Fatal("permission")
	}
	l, e := net.Listen("tcp4", addr(23455))
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	go func() {
		c, e := l.Accept()
		if e == nil {
			defer c.Close()
			buf := make([]byte, 128)
			n, _ := c.Read(buf)
			c.Write(buf[:n])
		}
	}()
	u, e := net.ListenPacket("udp4", addr(23455))
	if e != nil {
		t.Fatal(e)
	}
	defer u.Close()
	go func() { buf := make([]byte, 128); n, r, _ := u.ReadFrom(buf); u.WriteTo(buf[:n], r) }()
	for _, p := range []string{"tcp", "udp"} {
		a.Lock()
		a.allowed[key(p, 23455)] = true
		a.Unlock()
		a.send(packet{Op: "share", Port: 23455, Proto: p})
		for i := 0; i < 50; i++ {
			e = b.listen(p, 23455, 23456)
			if e == nil {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if e != nil {
			t.Fatal(e)
		}
		c, e := net.Dial(p, addr(23456))
		if e != nil {
			t.Fatal(e)
		}
		c.SetDeadline(time.Now().Add(time.Second * 3))
		c.Write([]byte("hello"))
		buf := make([]byte, 128)
		n, e := c.Read(buf)
		c.Close()
		if e != nil || string(buf[:n]) != "hello" {
			t.Fatal(p, e)
		}
		a, b = b, a
	}
}
func TestIP(t *testing.T) {
	b := []byte{69, 0, 0, 20, 0, 0, 0, 0, 64, 1, 0, 0, 10, 231, 97, 1, 10, 231, 97, 2}
	if !validIP(b, 1, 2) || validIP(b, 2, 1) || validIP(b[:10], 1, 2) {
		t.Fatal("validation")
	}
	b[16] = 192
	if validIP(b, 1, 2) {
		t.Fatal("routing")
	}
}

func TestSeveralPorts(t *testing.T) {
	v, e := parsePorts("3000, 5173; 25565 3000")
	if e != nil || len(v) != 3 {
		t.Fatal(v, e)
	}
	if _, e = parsePorts("0,1234"); e == nil {
		t.Fatal("zero")
	}
	a, e := start(true, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer a.stop()
	b, e := start(false, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer b.stop()
	x, e := a.code("")
	if e != nil {
		t.Fatal(e)
	}
	y, e := b.code(x)
	if e != nil {
		t.Fatal(e)
	}
	if e = a.apply(y, w.SDPTypeAnswer); e != nil {
		t.Fatal(e)
	}
	wait := func(ok func() bool) {
		t.Helper()
		for i := 0; i < 200; i++ {
			if ok() {
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatal("timeout")
	}
	wait(func() bool { return a.dc.ReadyState() == w.DataChannelStateOpen })
	s = a
	defer func() { s = nil }()
	if e = sharePorts(request{Op: "share", Proto: "udp", Code: "3000,5173,25565"}); e != nil {
		t.Fatal(e)
	}
	wait(func() bool { b.Lock(); defer b.Unlock(); return len(b.remote) == 3 })
	for i, p := range v {
		if e = b.listen("udp", p, 35401+i); e != nil {
			t.Fatal(e)
		}
	}
	if e = a.revoke("udp", 5173); e != nil {
		t.Fatal(e)
	}
	wait(func() bool {
		b.Lock()
		defer b.Unlock()
		return len(b.remote) == 2 && len(b.links) == 2 && b.sockets["udp/35402"] == nil
	})
}
