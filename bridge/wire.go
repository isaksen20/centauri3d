package bridge

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"centauri3d/internal/usbpair"

	"github.com/gorilla/websocket"
)

func randomHex(n int) string           { b := make([]byte, n); rand.Read(b); return hex.EncodeToString(b) }
func obj(v any) Object                 { m, _ := v.(map[string]any); return m }
func arr(v any) []any                  { a, _ := v.([]any); return a }
func str(v any) string                 { s, _ := v.(string); return s }
func num(v any) float64                { n, _ := v.(float64); return n }
func exists(m Object, key string) bool { v, ok := m[key]; return ok && v != nil }
func numeric(v any) bool               { _, ok := v.(float64); return ok }
func flag(v any) bool                  { return v == true || num(v) == 1 }
func keysPresent(o Object, names ...string) bool {
	for _, name := range names {
		if !exists(o, name) {
			return false
		}
	}
	return true
}
func has(a []any, v string) bool {
	for _, x := range a {
		if x == v {
			return true
		}
	}
	return false
}

func client(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: &http.Transport{DialContext: (&net.Dialer{Timeout: timeout}).DialContext, MaxIdleConns: 16, IdleConnTimeout: 30 * time.Second}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

var lanHTTP = client(6 * time.Second)
var mediaHTTP = client(3 * time.Second)
var uploadHTTP = client(8 * time.Minute)

func newRequest(method, address, contentType, key string, body io.Reader) (*http.Request, error) {
	r, err := http.NewRequest(method, address, body)
	if err != nil {
		return nil, err
	}
	if key != "" {
		r.Header.Set("X-Api-Key", key)
	}
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	return r, nil
}
func (p *Printer) request(c *http.Client, method, endpoint, contentType string, body io.Reader) (*http.Response, error) {
	return p.requestContext(context.Background(), c, method, endpoint, contentType, body)
}
func (p *Printer) requestContext(ctx context.Context, c *http.Client, method, endpoint, contentType string, body io.Reader) (*http.Response, error) {
	return p.requestSized(ctx, c, method, endpoint, contentType, body, -1)
}
func (p *Printer) requestSized(ctx context.Context, c *http.Client, method, endpoint, contentType string, body io.Reader, size int64) (*http.Response, error) {
	u, err := p.endpoint()
	if err != nil {
		return nil, err
	}
	if p.Kind == "cc1" {
		u.Host = net.JoinHostPort(u.Hostname(), "3030")
		u.Scheme = "http"
	}
	if p.Kind == "marlin" && u.Scheme == "https" {
		endpoint = "/node" + endpoint
	}
	key := p.Key
	if p.Kind == "reprap" {
		key = "" // The RepRapFirmware password is only sent to rr_connect.
	}
	r, err := newRequest(method, strings.TrimSuffix(u.String(), "/")+endpoint, contentType, key, body)
	if err != nil {
		return nil, err
	}
	if p.Kind == "cc1" {
		// The printer has a limited connection pool shared with its own web UI.
		r.Close = true
	}
	if size >= 0 {
		r.ContentLength = size
	}
	if p.Kind == "marlin" && u.Scheme == "https" {
		if usbpair.ValidToken(p.Key) {
			r.Header.Del("X-Api-Key")
			r.Header.Set("Authorization", "Bearer "+p.Key)
		}
		transport, err := p.pinnedUSBTransport()
		if err != nil {
			return nil, err
		}
		pinned := *c
		pinned.Transport = transport
		c = &pinned
	}
	res, err := c.Do(r.WithContext(ctx))
	if err != nil {
		return nil, errors.New("Fikk ikke kontakt med skriveren")
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		res.Body.Close()
		if p.Kind == "marlin" && res.StatusCode == http.StatusForbidden && endpoint == "/node/api/job" {
			return nil, errors.New("OctoPrint på USB-noden avviste statusforespørselen. Sjekk OctoPrint-tilgangen under Serverrolle på noden.")
		}
		return nil, fmt.Errorf("Skriveren svarte HTTP %d", res.StatusCode)
	}
	return res, nil
}
func (p *Printer) json(method, endpoint string, args Object) (Object, error) {
	var body io.Reader
	if args != nil {
		b, _ := json.Marshal(args)
		body = bytes.NewReader(b)
	}
	res, err := p.request(lanHTTP, method, endpoint, "application/json", body)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == 204 {
		return Object{}, nil
	}
	var m Object
	if err = json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&m); err != nil || m == nil {
		return nil, errors.New("Ugyldig svar fra skriveren")
	}
	return m, nil
}

type identity struct {
	Id   string
	Data struct{ MainboardID, MachineName, Name, FirmwareVersion string }
}

func udpDiscover(addresses []string, timeout time.Duration) map[string]identity {
	result := map[string]identity{}
	c, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return result
	}
	defer c.Close()
	if raw, e := c.SyscallConn(); e == nil {
		raw.Control(func(fd uintptr) { syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_BROADCAST, 1) })
	}
	c.SetDeadline(time.Now().Add(timeout))
	for _, ip := range addresses {
		c.WriteToUDP([]byte("M99999"), &net.UDPAddr{IP: net.ParseIP(ip), Port: 3000})
	}
	buffer := make([]byte, 8192)
	for {
		n, a, err := c.ReadFromUDP(buffer)
		if err != nil {
			break
		}
		var i identity
		if private(a.IP) && a.Port == 3000 && json.Unmarshal(buffer[:n], &i) == nil && i.Id != "" && i.Data.MainboardID != "" && strings.Contains(strings.ToLower(i.Data.MachineName), "centauri carbon") {
			result[a.IP.String()] = i
			if len(addresses) == 1 && addresses[0] == a.IP.String() {
				break
			}
		}
	}
	return result
}

func probeHTTP(address, kind, key string, c *http.Client) (Device, bool) {
	d := Device{Address: address, Kind: kind, Key: key}
	p := Printer{Device: d}
	endpoint := "/server/info"
	if kind == "octoprint" {
		endpoint = "/api/version"
	}
	res, err := p.request(c, http.MethodGet, endpoint, "", nil)
	if err != nil {
		return d, false
	}
	defer res.Body.Close()
	var m Object
	if json.NewDecoder(io.LimitReader(res.Body, 128<<10)).Decode(&m) != nil {
		return d, false
	}
	if kind == "moonraker" && str(obj(m["result"])["klippy_state"]) != "" {
		d.Name = "Klipper"
		if d.Address == localMoonrakerAddress {
			d.Name = "Klipper på serveren"
		}
		return d, true
	}
	if kind == "octoprint" && (strings.Contains(strings.ToLower(str(m["text"])), "octoprint") || (exists(m, "api") && exists(m, "server") && exists(m, "text"))) {
		d.Name = "OctoPrint"
		return d, true
	}
	return d, false
}
func detect(address, key string) (Device, error) {
	if address == localMoonrakerAddress {
		if d, ok := probeHTTP(address, "moonraker", key, mediaHTTP); ok {
			return d, nil
		}
		return Device{}, errors.New("Fant ikke lokal Moonraker på port 7125. Sjekk tjenesten og eventuell API-nøkkel")
	}
	u, err := printerURL(address)
	if err != nil {
		return Device{}, err
	}
	if i, ok := udpDiscover([]string{u.Hostname()}, 600*time.Millisecond)[u.Hostname()]; ok && (u.Port() == "" || u.Port() == "80" || u.Port() == "3030") {
		return Device{Address: u.Hostname(), Kind: "cc1", Name: i.Data.Name}, nil
	}
	for _, kind := range []string{"moonraker", "octoprint"} {
		for _, base := range []string{strings.TrimSuffix(u.String(), "/"), "http://" + u.Hostname() + ":7125", "http://" + u.Hostname() + ":5000"} {
			if u.Port() != "" && base != strings.TrimSuffix(u.String(), "/") {
				continue
			}
			if d, ok := probeHTTP(base, kind, key, mediaHTTP); ok {
				return d, nil
			}
		}
	}
	return Device{}, errors.New("Fant ingen støttet skriver. Velg type og oppgi API-nøkkel hvis skriveren krever det")
}

func Discover() []Device {
	nets, _ := net.InterfaceAddrs()
	var addresses []string
	for _, address := range nets {
		addresses = append(addresses, address.String())
	}
	found := DiscoverOn(addresses)
	if d, ok := probeHTTP(localMoonrakerAddress, "moonraker", "", mediaHTTP); ok {
		found = append([]Device{d}, found...)
	}
	return found
}

// DiscoverOn accepts interface address/prefix pairs, including those Android reports.
func DiscoverOn(addresses []string) []Device {
	targets := map[string]bool{}
	var broadcasts []string
	for _, a := range addresses {
		ip, n, err := net.ParseCIDR(a)
		if err != nil || !private(ip) {
			continue
		}
		ip = ip.To4()
		// Keep discovery bounded to the nearby /24, or a smaller interface subnet.
		bits, _ := n.Mask.Size()
		if bits < 24 {
			bits = 24
		}
		mask := net.CIDRMask(bits, 32)
		if mask == nil {
			continue
		}
		base := ip.Mask(mask)
		end := int(base[3]) + (1 << (32 - bits)) - 1
		if end <= int(base[3])+1 {
			continue
		}
		broadcasts = append(broadcasts, net.IPv4(base[0], base[1], base[2], byte(end)).String())
		for i := int(base[3]) + 1; i < end && len(targets) < 512; i++ {
			targets[net.IPv4(base[0], base[1], base[2], byte(i)).String()] = true
		}
	}
	if len(broadcasts) == 0 {
		return []Device{}
	}
	var wg sync.WaitGroup
	var lock sync.Mutex
	out := []Device{}
	wg.Add(1)
	go func() {
		defer wg.Done()
		found := udpDiscover(broadcasts, 1400*time.Millisecond)
		lock.Lock()
		defer lock.Unlock()
		for ip, i := range found {
			out = append(out, Device{Name: i.Data.Name, Address: ip, Kind: "cc1"})
		}
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		nodes := discoverUSB(addresses)
		lock.Lock()
		out = append(out, nodes...)
		lock.Unlock()
	}()
	c := client(350 * time.Millisecond)
	defer c.CloseIdleConnections()
	jobs := make(chan string)
	for i := 0; i < 48; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ip := range jobs {
				for _, probe := range []struct{ port, kind string }{{":7125", "moonraker"}, {"", "octoprint"}, {":5000", "octoprint"}, {"", "moonraker"}} {
					if d, ok := probeHTTP("http://"+ip+probe.port, probe.kind, "", c); ok {
						lock.Lock()
						out = append(out, d)
						lock.Unlock()
						break
					}
				}
			}
		}()
	}
	for ip := range targets {
		jobs <- ip
	}
	close(jobs)
	wg.Wait()
	sort.Slice(out, func(i, j int) bool { return out[i].Address < out[j].Address })
	return out
}

type sdcpAckError struct{ code float64 }

func (e *sdcpAckError) Error() string {
	return fmt.Sprintf("Skriveren avviste kommandoen (SDCP %g)", e.code)
}

type sdcpClient struct {
	ws       *websocket.Conn
	identity identity
}

func (p *Printer) releaseSDCP() {
	if p.sdcp == nil {
		return
	}
	ws := p.sdcp.ws
	p.sdcp = nil
	_ = ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(150*time.Millisecond))
	_ = ws.Close()
}

func (p *Printer) unlockPrinter() {
	p.releaseSDCP()
	p.Unlock()
}

func (p *Printer) sdcpCall(command int, args Object, want string) (Object, error) {
	if p.sdcp == nil {
		u, err := printerURL(p.Address)
		if err != nil {
			return nil, err
		}
		host := u.Hostname()
		if time.Since(p.ccIdentityAt) > time.Minute {
			id, ok := udpDiscover([]string{host}, 1100*time.Millisecond)[host]
			if !ok {
				return nil, errors.New("CC1 svarte ikke på LAN-oppdagelse")
			}
			p.ccIdentity, p.ccIdentityAt = id, time.Now()
		}
		dial := websocket.Dialer{HandshakeTimeout: 3 * time.Second}
		ws, res, err := dial.Dial("ws://"+host+":3030/websocket", nil)
		if err != nil {
			if res != nil {
				res.Body.Close()
				return nil, fmt.Errorf("CC1 avviste WebSocket-tilkoblingen (HTTP %d)", res.StatusCode)
			}
			return nil, errors.New("Kunne ikke koble til CC1")
		}
		ws.SetReadLimit(8 << 20)
		p.sdcp = &sdcpClient{ws: ws, identity: p.ccIdentity}
	}
	result, err := p.sdcp.exchange(command, args, want)
	var rejected *sdcpAckError
	if err != nil && !errors.As(err, &rejected) {
		p.releaseSDCP()
		p.ccIdentityAt, p.ccAttributesAt = time.Time{}, time.Time{}
	}
	return result, err
}
func (c *sdcpClient) exchange(command int, args Object, want string) (Object, error) {
	if args == nil {
		args = Object{}
	}
	board := c.identity.Data.MainboardID
	request := randomHex(16)
	deadline := time.Now().Add(4 * time.Second)
	if command == 323 {
		deadline = time.Now().Add(75 * time.Second)
	}
	c.ws.SetWriteDeadline(deadline)
	c.ws.SetReadDeadline(deadline)
	if err := c.ws.WriteJSON(Object{"Id": c.identity.Id, "Topic": "sdcp/request/" + board, "Data": Object{"Cmd": command, "Data": args, "RequestID": request, "MainboardID": board, "TimeStamp": time.Now().UnixMilli(), "From": 1}}); err != nil {
		return nil, errors.New("Forbindelsen til CC1 ble brutt")
	}
	acked := false
	for {
		var packet Object
		if err := c.ws.ReadJSON(&packet); err != nil {
			return nil, errors.New("CC1 svarte ikke på forespørselen")
		}
		topic := str(packet["Topic"])
		if topic == "sdcp/response/"+board {
			data := obj(packet["Data"])
			if data["RequestID"] != request {
				continue
			}
			reply := obj(data["Data"])
			if !numeric(reply["Ack"]) {
				return nil, errors.New("CC1 svarte uten gyldig statuskode")
			}
			if num(reply["Ack"]) != 0 {
				return nil, &sdcpAckError{code: num(reply["Ack"])}
			}
			if want == "" {
				return reply, nil
			}
			acked = true
		}
		if want != "" && acked && topic == "sdcp/"+strings.ToLower(want)+"/"+board {
			if reply := obj(packet[want]); reply != nil {
				return reply, nil
			}
		}
	}
}
