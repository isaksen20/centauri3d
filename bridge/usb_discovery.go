package bridge

import (
	"context"
	"encoding/json"
	"net"
	"syscall"
	"time"

	"centauri3d/internal/lanpair"
)

const usbDiscoveryPort = 8556
const usbServicePort = "8555"
const usbDiscoveryProtocol = "Centauri3D-USB/1"

type usbAnnouncement struct {
	Protocol string `json:"protocol"`
	Request  string `json:"request"`
	Name     string `json:"name,omitempty"`
}

func ServeUSBDiscovery(ctx context.Context, device func() (string, bool)) error {
	socket, err := net.ListenUDP("udp4", &net.UDPAddr{Port: usbDiscoveryPort})
	if err != nil {
		return err
	}
	defer socket.Close()
	stopClose := context.AfterFunc(ctx, func() { socket.Close() })
	defer stopClose()
	buffer := make([]byte, 512)
	for {
		n, source, err := socket.ReadFromUDP(buffer)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		var packet usbAnnouncement
		if json.Unmarshal(buffer[:n], &packet) != nil || packet.Protocol != usbDiscoveryProtocol ||
			len(packet.Request) != 24 || packet.Name != "" {
			continue
		}
		name, ready := device()
		if !ready || !lanpair.FromLocalNetwork(source.IP, lanpair.Interfaces()) {
			continue
		}
		packet.Name = name
		response, err := json.Marshal(packet)
		if err == nil && len(response) <= len(buffer) {
			_, _ = socket.WriteToUDP(response, source)
		}
	}
}

func discoverUSB(addresses []string) []Device {
	socket, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return nil
	}
	defer socket.Close()
	if !enableUSBBroadcast(socket) {
		return nil
	}
	challenge := randomHex(12)
	request, _ := json.Marshal(usbAnnouncement{Protocol: usbDiscoveryProtocol, Request: challenge})
	_ = socket.SetDeadline(time.Now().Add(1300 * time.Millisecond))
	networks := []*net.IPNet{}
	broadcasts := map[string]bool{}
	for _, address := range addresses {
		ip, network, err := net.ParseCIDR(address)
		if err != nil || !private(ip) {
			continue
		}
		networks = append(networks, network)
		broadcast := append(net.IP(nil), ip.To4()...)
		for i := range broadcast {
			broadcast[i] |= ^network.Mask[i]
		}
		if key := broadcast.String(); !broadcasts[key] {
			_, _ = socket.WriteToUDP(request, &net.UDPAddr{IP: broadcast, Port: usbDiscoveryPort})
			broadcasts[key] = true
		}
	}
	seen := map[string]bool{}
	buffer := make([]byte, 512)
	var nodes []Device
	for {
		n, source, err := socket.ReadFromUDP(buffer)
		if err != nil {
			return nodes
		}
		ip := source.IP.String()
		if seen[ip] || !lanpair.FromLocalNetwork(source.IP, networks) || source.Port != usbDiscoveryPort {
			continue
		}
		var reply usbAnnouncement
		if json.Unmarshal(buffer[:n], &reply) != nil || reply.Protocol != usbDiscoveryProtocol ||
			reply.Request != challenge || reply.Name == "" || len(reply.Name) > 180 {
			continue
		}
		seen[ip] = true
		nodes = append(nodes, Device{Name: reply.Name, Kind: "marlin", Address: "https://" + net.JoinHostPort(ip, usbServicePort)})
	}
}

func enableUSBBroadcast(socket *net.UDPConn) bool {
	raw, err := socket.SyscallConn()
	if err != nil {
		return false
	}
	var socketErr error
	err = raw.Control(func(fd uintptr) {
		socketErr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_BROADCAST, 1)
	})
	return err == nil && socketErr == nil
}
