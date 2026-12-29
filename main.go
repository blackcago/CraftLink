package main

import (
	"fmt"
	webrtc "github.com/pion/webrtc/v4"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

var s *peer
var code string
var role string

type request struct {
	Op, Code, Proto, Turn, User, Pass string
	Port, Local                       int
	Lan                               bool
}

func action(q request) error {
	switch q.Op {
	case "quit", "reset":
		if s != nil {
			s.stop()
		}
		s = nil
		code = ""
		role = ""
		if q.Op == "quit" {
			go func() { time.Sleep(time.Second); os.Exit(0) }()
		}
		return nil
	case "status":
		return nil
	case "host", "join":
		if s != nil {
			return fmt.Errorf("Завершите текущий сеанс")
		}
		servers, e := iceConfig(q)
		if e != nil {
			return e
		}
		if q.Op == "host" {
			q.Code = ""
		} else if q.Code == "" {
			return fmt.Errorf("Вставьте приглашение")
		}
		p, e := start(q.Op == "host", servers)
		if e != nil {
			return e
		}
		code, e = p.code(q.Code)
		if e != nil {
			p.stop()
			return e
		}
		s = p
		role = q.Op
		return nil
	}
	if s == nil {
		return fmt.Errorf("Сначала подключитесь")
	}
	if q.Op == "answer" && role == "host" {
		if e := s.apply(q.Code, webrtc.SDPTypeAnswer); e != nil {
			return e
		}
		role = "ready"
		code = ""
		return nil
	}
	if q.Op == "adapter" {
		s.Lock()
		ok := s.ip == "" && !s.dead && s.dc.ReadyState() == webrtc.DataChannelStateOpen
		s.Unlock()
		if ok {
			return enable(s)
		}
		return fmt.Errorf("Проверьте состояние подключения")
	}
	if s.dc.ReadyState() != webrtc.DataChannelStateOpen || !valid(q.Proto, q.Port) {
		return fmt.Errorf("Проверьте соединение и номер порта")
	}
	switch q.Op {
	case "share":
		s.Lock()
		exists := s.allowed[key(q.Proto, q.Port)]
		full := len(s.allowed) >= 128
		s.Unlock()
		if exists {
			return fmt.Errorf("Этот порт уже открыт")
		}
		if full {
			return fmt.Errorf("Достигнут предел 128 портов")
		}
		if q.Proto == "tcp" {
			c, e := net.DialTimeout("tcp4", addr(q.Port), time.Second)
			if e != nil {
				return fmt.Errorf("Сначала запустите сервер на 127.0.0.1:%d. Для мира Minecraft откройте его для сети и укажите порт из чата.", q.Port)
			}
			c.Close()
		}
		s.Lock()
		s.allowed[key(q.Proto, q.Port)] = true
		s.Unlock()
		return s.send(packet{Op: "share", Port: q.Port, Proto: q.Proto})
	case "unshare":
		return s.revoke(q.Proto, q.Port)
	case "listen":
		if e := s.listen(q.Proto, q.Port, q.Local); e != nil {
			return fmt.Errorf("Проверьте доступ и выберите свободный порт. %v", e)
		}
	}
	return nil
}

func sharePorts(q request) error {
	ports, e := parsePorts(q.Code)
	if e != nil {
		return e
	}
	var problems []string
	for _, n := range ports {
		q.Port = n
		if err := action(q); err != nil {
			problems = append(problems, fmt.Sprintf("%d • %v", n, err))
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("%s", strings.Join(problems, "\n"))
	}
	return nil
}
func parsePorts(raw string) ([]int, error) {
	var ports []int
	seen := map[int]bool{}
	for _, v := range strings.Fields(strings.NewReplacer(",", " ", ";", " ").Replace(raw)) {
		n, e := strconv.Atoi(v)
		if e != nil || n < 1 || n > 65535 {
			return nil, fmt.Errorf("Нужны номера портов от 1 до 65535")
		}
		if !seen[n] {
			ports = append(ports, n)
			seen[n] = true
		}
	}
	if len(ports) == 0 || len(ports) > 16 {
		return nil, fmt.Errorf("Введите от 1 до 16 портов за раз")
	}
	return ports, nil
}

func iceConfig(q request) ([]webrtc.ICEServer, error) {
	servers := []webrtc.ICEServer{}
	if !q.Lan {
		servers = append(servers, webrtc.ICEServer{URLs: []string{"stun:stun.l.google.com:19302"}})
	}
	if q.Turn != "" {
		if !strings.HasPrefix(q.Turn, "turn:") && !strings.HasPrefix(q.Turn, "turns:") {
			return nil, fmt.Errorf("Укажите URL TURN")
		}
		servers = append(servers, webrtc.ICEServer{URLs: []string{q.Turn}, Username: q.User, Credential: q.Pass})
	}
	return servers, nil
}
