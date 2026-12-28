package main

import (
	"crypto/sha256"
	"embed"
	"fmt"
	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wintun"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

//go:embed wintun.dll
var driver []byte

//go:embed Wintun-LICENSE.txt LICENSES.txt
var notices embed.FS

func init() { enable = activate }
func activate(s *peer) error {
	exe, _ := os.Executable()
	path := filepath.Join(filepath.Dir(exe), "wintun.dll")
	b, e := os.ReadFile(path)
	if os.IsNotExist(e) {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = f.Write(driver)
		ce := f.Close()
		if err != nil {
			return err
		}
		if ce != nil {
			return ce
		}
		b, e = os.ReadFile(path)
	}
	if e != nil || fmt.Sprintf("%x", sha256.Sum256(b)) != "e5da8447dc2c320edc0fc52fa01885c103de8c118481f683643cacc3220dafce" {
		return fmt.Errorf("Файл wintun.dll не прошёл проверку. Переместите EXE в отдельную папку")
	}
	a, e := wintun.CreateAdapter("CraftLink", "CraftLink", nil)
	if e != nil {
		return fmt.Errorf("Запустите от администратора. %v", e)
	}
	s.Lock()
	n := byte(1)
	if s.next%2 == 0 {
		n = 2
	}
	s.Unlock()
	ip := fmt.Sprintf("10.231.97.%d", n)
	netsh := filepath.Join(os.Getenv("SystemRoot"), "System32", "netsh.exe")
	cmd := exec.Command(netsh, "interface", "ipv4", "set", "address", "name=CraftLink", "source=static", "address="+ip, "mask=255.255.255.252", "gateway=none", "store=active")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if e = cmd.Run(); e != nil {
		a.Close()
		return fmt.Errorf("Ошибка настройки IPv4. %v", e)
	}
	session, e := a.StartSession(4 << 20)
	if e != nil {
		a.Close()
		return e
	}
	done := make(chan struct{})
	s.Lock()
	defer s.Unlock()
	if s.dead {
		session.End()
		a.Close()
		return fmt.Errorf("Сеанс закрыт")
	}
	s.ip = ip
	s.inject = func(data []byte) {
		if !validIP(data, 3-n, n) {
			return
		}
		buf, err := session.AllocateSendPacket(len(data))
		if err == nil {
			copy(buf, data)
			session.SendPacket(buf)
		}
	}
	s.shutdown = func() { close(done); s.inject = nil }
	go func() {
		defer a.Close()
		defer session.End()
		for {
			select {
			case <-done:
				return
			default:
			}
			data, err := session.ReceivePacket()
			if err != nil {
				windows.WaitForSingleObject(session.ReadWaitEvent(), 150)
				continue
			}
			if validIP(data, n, 3-n) {
				s.send(packet{Op: "ip", Data: data})
			}
			session.ReleaseReceivePacket(data)
		}
	}()
	return s.send(packet{Op: "adapter"})
}
