package main

import (
	"net"
	"strings"
	"testing"
)

func TestDisplay(t *testing.T) {
	if serviceRows([]string{"tcp/25565"})[0] != "127.0.0.1:25565    TCP" {
		t.Fatal("missing IP")
	}
	x := linkText("udp/8080", "udp/5173")
	if strings.Fields(x)[0] != "127.0.0.1:8080" || !strings.Contains(x, "127.0.0.1:5173") || strings.Contains(x, "udp/") {
		t.Fatal(x)
	}
}
func TestAutomaticLocalPort(t *testing.T) {
	for _, proto := range []string{"tcp", "udp"} {
		p, e := start(true, nil)
		if e != nil {
			t.Fatal(e)
		}
		defer p.stop()
		var n int
		if proto == "tcp" {
			l, e := net.Listen("tcp4", addr(0))
			if e != nil {
				t.Fatal(e)
			}
			defer l.Close()
			n = l.Addr().(*net.TCPAddr).Port
		} else {
			l, e := net.ListenPacket("udp4", addr(0))
			if e != nil {
				t.Fatal(e)
			}
			defer l.Close()
			n = l.LocalAddr().(*net.UDPAddr).Port
		}
		p.remote[key(proto, n)] = true
		chosen := 0
		if e = p.bindPort(proto, n, &chosen); e != nil || chosen == 0 || chosen == n || p.links[key(proto, chosen)] != key(proto, n) {
			t.Fatal(proto, chosen, e)
		}
	}
}
