package lanpair

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const DiscoveryPort = 8553
const Query = "CENTAURI3D-DISCOVER/1"

type Offer struct {
	Name    string `json:"name"`
	Port    int    `json:"port"`
	Address string `json:"address,omitempty"`
}

type Invitation struct {
	Address, Fingerprint, Secret string
	Remote                       bool
}

func (i Invitation) String() string {
	params := url.Values{"addr": {i.Address}, "pin": {i.Fingerprint}, "key": {i.Secret}}
	if i.Remote {
		params.Set("scope", "remote")
	}
	return "centauri3d://pair?" + params.Encode()
}

func Parse(raw string) (Invitation, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "centauri3d" || u.Host != "pair" || u.Path != "" || u.User != nil || u.Fragment != "" {
		return Invitation{}, errors.New("Dette er ikke en Centauri3D-paringskode")
	}
	values, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return Invitation{}, errors.New("Ugyldig paringskode")
	}
	scope := values.Get("scope")
	i := Invitation{Address: values.Get("addr"), Fingerprint: values.Get("pin"), Secret: values.Get("key"), Remote: scope == "remote"}
	pin, err := hex.DecodeString(i.Fingerprint)
	valid := ValidAddress(i.Address)
	if i.Remote {
		host, port, splitErr := net.SplitHostPort(i.Address)
		n, portErr := strconv.Atoi(port)
		valid = splitErr == nil && portErr == nil && n >= 1 && n <= 65535 && PublicIPv4(net.ParseIP(host))
	}
	if err != nil || len(pin) != 32 || !ValidSecret(i.Secret) || !valid || (scope != "" && !i.Remote) {
		return Invitation{}, errors.New("Paringskoden mangler gyldig adresse, fingeravtrykk eller engangsnøkkel")
	}
	return i, nil
}
func PublicIPv4(ip net.IP) bool {
	v := ip.To4()
	return v != nil && v[0] != 0 && v[0] < 224 && v.IsGlobalUnicast() && !v.IsPrivate() &&
		!(v[0] == 100 && v[1] >= 64 && v[1] <= 127) && !(v[0] == 198 && (v[1] == 18 || v[1] == 19))
}
func Private(ip net.IP) bool { return ip.To4() != nil && ip.IsPrivate() }
func ValidAddress(address string) bool {
	host, port, err := net.SplitHostPort(address)
	n, portErr := strconv.Atoi(port)
	return err == nil && portErr == nil && n >= 1 && n <= 65535 && Private(net.ParseIP(host))
}
func ValidSecret(secret string) bool {
	b, err := base64.RawURLEncoding.Strict().DecodeString(secret)
	return err == nil && len(b) == 24
}
func Interfaces() []*net.IPNet {
	addresses, _ := net.InterfaceAddrs()
	nets := []*net.IPNet{}
	for _, addr := range addresses {
		n, ok := addr.(*net.IPNet)
		if ok && Private(n.IP) {
			nets = append(nets, n)
		}
	}
	return nets
}
func FromLocalNetwork(ip net.IP, nets []*net.IPNet) bool {
	if !Private(ip) {
		return false
	}
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func Serve(ctx context.Context, listenIP net.IP, current func() (Offer, bool)) error {
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: listenIP, Port: DiscoveryPort})
	if err != nil {
		return err
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	// Keep the response small and reply only to a directly-connected LAN.
	buf := make([]byte, 128)
	nets := Interfaces()
	updated := time.Now()
	for {
		n, peer, err := c.ReadFromUDP(buf)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		if time.Since(updated) > 30*time.Second {
			nets = Interfaces()
			updated = time.Now()
		}
		if string(buf[:n]) == Query && FromLocalNetwork(peer.IP, nets) {
			if offer, enabled := current(); enabled {
				if data, err := json.Marshal(offer); err == nil {
					c.WriteToUDP(data, peer)
				}
			}
		}
	}
}

func Discover(addresses []string) ([]Offer, error) {
	c, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	if raw, err := c.SyscallConn(); err == nil {
		raw.Control(func(fd uintptr) {
			syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_BROADCAST, 1)
		})
	}
	var nets []*net.IPNet
	targets := map[string]bool{}
	for _, addr := range addresses {
		ip, n, err := net.ParseCIDR(addr)
		if err != nil || !Private(ip) {
			continue
		}
		nets = append(nets, n)
		broadcast := append(net.IP(nil), n.IP.To4()...)
		for i := range broadcast {
			broadcast[i] |= ^n.Mask[i]
		}
		targets[broadcast.String()] = true
	}
	out := []Offer{}
	if len(targets) == 0 {
		return out, nil
	}
	c.SetDeadline(time.Now().Add(1600 * time.Millisecond))
	for target := range targets {
		c.WriteToUDP([]byte(Query), &net.UDPAddr{IP: net.ParseIP(target), Port: DiscoveryPort})
	}
	buf := make([]byte, 320)
	seen := map[string]bool{}
	for len(out) < 32 {
		n, peer, err := c.ReadFromUDP(buf)
		if err != nil {
			break
		}
		if peer.Port != DiscoveryPort || !FromLocalNetwork(peer.IP, nets) {
			continue
		}
		var v Offer
		if json.Unmarshal(buf[:n], &v) != nil || v.Port < 1 || v.Port > 65535 || len(v.Name) > 100 {
			continue
		}
		v.Address = net.JoinHostPort(peer.IP.String(), strconv.Itoa(v.Port))
		if seen[v.Address] {
			continue
		}
		seen[v.Address] = true
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Address < out[j].Address })
	return out, nil
}
