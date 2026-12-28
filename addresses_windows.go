package main

import (
	"encoding/binary"
	"fmt"
	"github.com/pion/transport/v3"
	"github.com/pion/transport/v3/stdnet"
	w "github.com/pion/webrtc/v4"
	"golang.org/x/sys/windows"
	"net"
	"unsafe"
)

// Older compatibility layers can expose the IPv4 table but fail GetAdaptersAddresses.
type ipv4Table struct {
	*stdnet.Net
	ifs []*transport.Interface
}

func (t *ipv4Table) Interfaces() ([]*transport.Interface, error) { return t.ifs, nil }
func (t *ipv4Table) InterfaceByIndex(i int) (*transport.Interface, error) {
	for _, x := range t.ifs {
		if x.Index == i {
			return x, nil
		}
	}
	return nil, transport.ErrInterfaceNotFound
}
func (t *ipv4Table) InterfaceByName(n string) (*transport.Interface, error) {
	for _, x := range t.ifs {
		if x.Name == n {
			return x, nil
		}
	}
	return nil, transport.ErrInterfaceNotFound
}
func init() {
	newConnection = func(c w.Configuration) (*w.PeerConnection, error) {
		base, err := stdnet.NewNet()
		if err == nil {
			return w.NewPeerConnection(c)
		}
		table := &ipv4Table{Net: base}
		get := windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetIpAddrTable")
		if get.Find() != nil {
			return nil, err
		}
		var size uint32 = 65536
		b := make([]byte, size)
		rc, _, _ := get.Call(uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&size)), 0)
		if rc != 0 || size < 4 || size > uint32(len(b)) {
			return nil, err
		}
		count := binary.LittleEndian.Uint32(b)
		for i := uint32(0); i < count && 4+24*(i+1) <= size; i++ {
			row := b[4+24*i:]
			ip := net.IP(row[:4])
			if ip.IsLoopback() || ip.IsUnspecified() {
				continue
			}
			idx := int(binary.LittleEndian.Uint32(row[4:]))
			x, _ := table.InterfaceByIndex(idx)
			if x == nil {
				x = transport.NewInterface(net.Interface{Index: idx, Name: fmt.Sprintf("IPv4-%d", idx), MTU: 1500, Flags: net.FlagUp | net.FlagRunning})
				table.ifs = append(table.ifs, x)
			}
			x.AddAddress(&net.IPNet{IP: ip, Mask: net.IPMask(row[8:12])})
		}
		if len(table.ifs) == 0 {
			return nil, err
		}
		var engine w.SettingEngine
		engine.SetNet(table)
		engine.SetNetworkTypes([]w.NetworkType{w.NetworkTypeUDP4, w.NetworkTypeTCP4})
		return w.NewAPI(w.WithSettingEngine(engine)).NewPeerConnection(c)
	}
}
