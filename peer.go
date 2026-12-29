package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	w "github.com/pion/webrtc/v4"
	"net"
	"sync"
	"time"
)

type packet struct {
	Op    string
	ID    uint32
	Port  int
	Proto string
	Data  []byte
}
type peer struct {
	friendKey chan string
	sync.Mutex
	pc        *w.PeerConnection
	dc        *w.DataChannel
	next      uint32
	allowed   map[string]bool
	remote    map[string]bool
	owners    map[uint32]string
	links     map[string]string
	streams   map[uint32]net.Conn
	listeners map[string]net.Listener
	sockets   map[string]*net.UDPConn
	routes    map[string]uint32
	last      map[uint32]time.Time
	dead      bool
	ip        string
	other     bool
	inject    func([]byte)
	shutdown  func()
	msg       string
}

func key(proto string, p int) string { return fmt.Sprintf("%s/%d", proto, p) }
func addr(p int) string              { return fmt.Sprintf("127.0.0.1:%d", p) }
func valid(proto string, p int) bool {
	return (proto == "tcp" || proto == "udp") && p > 0 && p <= 65535
}
func (s *peer) send(m packet) error {
	b, _ := json.Marshal(m)
	for s.dc.BufferedAmount() > 2<<20 {
		if s.dc.ReadyState() != w.DataChannelStateOpen {
			return net.ErrClosed
		}
		time.Sleep(time.Millisecond * 5)
	}
	return s.dc.Send(b)
}
func (s *peer) drop(id uint32) {
	s.Lock()
	c := s.streams[id]
	delete(s.streams, id)
	delete(s.owners, id)
	delete(s.last, id)
	for k, v := range s.routes {
		if v == id {
			delete(s.routes, k)
		}
	}
	s.Unlock()
	if c != nil {
		c.Close()
	}
}
func (s *peer) stop() {
	s.Lock()
	if s.dead {
		s.Unlock()
		return
	}
	s.dead = true
	if s.shutdown != nil {
		s.shutdown()
	}
	for _, c := range s.streams {
		c.Close()
	}
	for _, c := range s.listeners {
		c.Close()
	}
	for _, c := range s.sockets {
		c.Close()
	}
	s.Unlock()
	go s.pc.Close()
}
func (s *peer) pump(id uint32, c net.Conn, udp bool) {
	defer func() { s.drop(id); s.send(packet{Op: "end", ID: id}) }()
	buf := make([]byte, 16384)
	for {
		if udp {
			c.SetReadDeadline(time.Now().Add(2 * time.Minute))
		}
		n, e := c.Read(buf)
		if n > 0 && s.send(packet{Op: "data", ID: id, Data: buf[:n]}) != nil {
			return
		}
		if e != nil {
			return
		}
	}
}
func (s *peer) receive(m packet) {
	id := m.ID
	k := key(m.Proto, m.Port)
	s.Lock()
	if s.dead {
		s.Unlock()
		return
	}
	c := s.streams[id]
	switch m.Op {
	case "contact":
		if len(m.Data) == 32 {
			select {
			case s.friendKey <- string(m.Data):
			default:
			}
		}
		s.Unlock()
		return
	case "ip":
		if s.inject != nil {
			s.inject(m.Data)
		}
		s.Unlock()
		return
	case "adapter":
		s.other = true
		s.Unlock()
		return
	case "unshare":
		delete(s.remote, k)
		s.disconnect(k)
		s.Unlock()
		return
	case "share":
		if valid(m.Proto, m.Port) && len(s.remote) < 128 {
			s.remote[k] = true
		}
		s.Unlock()
		return
	case "open":
		ok := s.allowed[k] && valid(m.Proto, m.Port) && c == nil && id%2 != s.next%2 && len(s.streams) < 256
		s.Unlock()
		if ok {
			dst, e := net.DialTimeout(m.Proto+"4", addr(m.Port), 2*time.Second)
			if e == nil {
				s.Lock()
				if s.dead || !s.allowed[k] {
					s.Unlock()
					dst.Close()
					return
				}
				s.owners[id] = k
				s.streams[id] = dst
				s.Unlock()
				go s.pump(id, dst, m.Proto == "udp")
				return
			}
		}
		s.send(packet{Op: "reject", ID: id})
		return
	case "reject":
		s.msg = "Друг не смог подключиться к сервису. Проверьте порт и запуск сервера."
	}
	s.Unlock()
	if c == nil {
		return
	}
	if m.Op == "end" || m.Op == "reject" {
		s.drop(id)
	}
	if m.Op == "data" {
		c.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if _, e := c.Write(m.Data); e != nil {
			s.drop(id)
			s.send(packet{Op: "end", ID: id})
		}
	}
}

type route struct {
	*net.UDPConn
	client *net.UDPAddr
}

func (r route) Close() error                { return nil }
func (r route) Write(b []byte) (int, error) { return r.WriteToUDP(b, r.client) }
func (s *peer) listen(proto string, p, local int) error {
	return s.bindPort(proto, p, &local)
}
func (s *peer) bindPort(proto string, p int, chosen *int) error {
	local := *chosen
	auto := local == 0
	if auto {
		local = p
	}
	s.Lock()
	defer s.Unlock()
	k := key(proto, local)
	if s.dead || !valid(proto, local) || !s.remote[key(proto, p)] {
		return errors.New("Порт недоступен")
	}
	if proto == "tcp" {
		l, e := net.Listen("tcp4", addr(local))
		if auto && e != nil {
			l, e = net.Listen("tcp4", addr(0))
		}
		if e != nil {
			return e
		}
		*chosen = l.Addr().(*net.TCPAddr).Port
		k = key(proto, *chosen)
		s.links[k] = key(proto, p)
		s.listeners[k] = l
		go func() {
			for {
				c, e := l.Accept()
				if e != nil {
					return
				}
				s.Lock()
				if s.dead || s.listeners[k] != l || len(s.streams) >= 256 {
					s.Unlock()
					c.Close()
					continue
				}
				s.next += 2
				id := s.next
				s.streams[id] = c
				s.Unlock()
				if s.send(packet{Op: "open", ID: id, Proto: proto, Port: p}) != nil {
					s.drop(id)
					continue
				}
				go s.pump(id, c, false)
			}
		}()
	} else {
		u, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: local})
		if auto && e != nil {
			u, e = net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		}
		if e != nil {
			return e
		}
		*chosen = u.LocalAddr().(*net.UDPAddr).Port
		k = key(proto, *chosen)
		s.links[k] = key(proto, p)
		s.sockets[k] = u
		go func() {
			buf := make([]byte, 65536)
			for {
				n, a, e := u.ReadFromUDP(buf)
				if e != nil {
					return
				}
				if n > 16384 {
					continue
				}
				name := k + "-" + a.String()
				s.Lock()
				id, exists := s.routes[name]
				if s.dead || s.sockets[k] != u || (!exists && len(s.streams) >= 256) {
					s.Unlock()
					continue
				}
				if !exists {
					s.next += 2
					id = s.next
					s.routes[name] = id
					s.streams[id] = route{u, a}
				}
				s.last[id] = time.Now()
				s.Unlock()
				if !exists {
					s.send(packet{Op: "open", ID: id, Proto: proto, Port: p})
				}
				s.send(packet{Op: "data", ID: id, Data: buf[:n]})
			}
		}()
	}
	return nil
}

var newConnection = w.NewPeerConnection

func start(offer bool, servers []w.ICEServer) (*peer, error) {
	pc, e := newConnection(w.Configuration{ICEServers: servers})
	if e != nil {
		return nil, e
	}
	z := uint16(0)
	yes := true
	dc, e := pc.CreateDataChannel("craftlink2", &w.DataChannelInit{Negotiated: &yes, ID: &z})
	if e != nil {
		pc.Close()
		return nil, e
	}
	s := &peer{friendKey: make(chan string, 1), owners: map[uint32]string{}, links: map[string]string{}, pc: pc, dc: dc, allowed: map[string]bool{}, remote: map[string]bool{}, streams: map[uint32]net.Conn{}, listeners: map[string]net.Listener{}, sockets: map[string]*net.UDPConn{}, routes: map[string]uint32{}, last: map[uint32]time.Time{}}
	if offer {
		s.next = 1
	}
	dc.OnMessage(func(x w.DataChannelMessage) {
		var m packet
		if len(x.Data) < 32000 && json.Unmarshal(x.Data, &m) == nil {
			s.receive(m)
		}
	})
	dc.OnClose(s.stop)
	pc.OnConnectionStateChange(func(st w.PeerConnectionState) {
		if st == w.PeerConnectionStateFailed {
			s.stop()
		}
	})
	go func() {
		for {
			time.Sleep(time.Minute)
			s.Lock()
			if s.dead {
				s.Unlock()
				return
			}
			var old []uint32
			for id, t := range s.last {
				if time.Since(t) > 2*time.Minute {
					old = append(old, id)
				}
			}
			s.Unlock()
			for _, id := range old {
				s.drop(id)
				s.send(packet{Op: "end", ID: id})
			}
		}
	}()
	return s, nil
}
func (s *peer) apply(code string, t w.SDPType) error {
	b, e := base64.RawURLEncoding.DecodeString(code)
	var d w.SessionDescription
	if e != nil || json.Unmarshal(b, &d) != nil || d.Type != t {
		return errors.New("Неверный код или порядок обмена")
	}
	return s.pc.SetRemoteDescription(d)
}
func (s *peer) code(invite string) (string, error) {
	var d w.SessionDescription
	var e error
	if invite == "" {
		d, e = s.pc.CreateOffer(nil)
	} else {
		if e = s.apply(invite, w.SDPTypeOffer); e != nil {
			return "", e
		}
		d, e = s.pc.CreateAnswer(nil)
	}
	if e != nil {
		return "", e
	}
	done := w.GatheringCompletePromise(s.pc)
	if e = s.pc.SetLocalDescription(d); e != nil {
		return "", e
	}
	select {
	case <-done:
	case <-time.After(14 * time.Second):
	}
	b, _ := json.Marshal(s.pc.LocalDescription())
	return base64.RawURLEncoding.EncodeToString(b), nil
}

var enable = func(*peer) error { return errors.New("Только Windows") }

func validIP(b []byte, src, dst byte) bool {
	return len(b) >= 20 && len(b) <= 16384 && b[0] == 0x45 && int(b[2])*256+int(b[3]) == len(b) &&
		string(b[12:15]) == "\x0a\xe7\x61" && string(b[16:19]) == "\x0a\xe7\x61" && b[15] == src && b[19] == dst
}

// Called under the peer lock when the remote owner withdraws a service.
func (s *peer) disconnect(k string) {
	for local, target := range s.links {
		if target != k {
			continue
		}
		if l := s.listeners[local]; l != nil {
			l.Close()
			delete(s.listeners, local)
		}
		if u := s.sockets[local]; u != nil {
			u.Close()
			delete(s.sockets, local)
		}
		delete(s.links, local)
	}
}
func (s *peer) revoke(proto string, p int) error {
	k := key(proto, p)
	s.Lock()
	delete(s.allowed, k)
	for id, owner := range s.owners {
		if owner == k {
			s.streams[id].Close()
		}
	}
	s.Unlock()
	return s.send(packet{Op: "unshare", Proto: proto, Port: p})
}
