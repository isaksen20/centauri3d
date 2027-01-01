package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const MaxUpload = 256 << 20

type Object = map[string]any

type Device struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Kind        string          `json:"kind"`
	Fingerprint string          `json:"fingerprint,omitempty"`
	Address     string          `json:"address"`
	Key         string          `json:"key,omitempty"`
	Camera      string          `json:"camera,omitempty"`
	Profile     *PrinterProfile `json:"profile,omitempty"`
}
type Printer struct {
	Device
	sync.Mutex
	sdcp            *sdcpClient
	ccIdentity      identity
	ccIdentityAt    time.Time
	ccAttributes    Object
	ccAttributesAt  time.Time
	usbTransportMu  sync.Mutex
	usbTransport    *http.Transport
	reprap          reprapSession
	ccCameraMu      sync.Mutex
	ccCameraAddress string
}
type Hub struct {
	sync.Mutex
	printers map[string]*Printer
	usbPairs map[string]*usbEnrollment
	file     string
}

func NewHub(file string) (*Hub, error) {
	h := &Hub{printers: make(map[string]*Printer), file: file}
	if file == "" {
		return h, nil
	}
	data, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return h, nil
	}
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return h, nil
	}
	var devices []Device
	if err = json.Unmarshal(data, &devices); err != nil {
		return nil, err
	}
	for _, d := range devices {
		if err = validate(d); err != nil {
			return nil, err
		}
		h.printers[d.ID] = &Printer{Device: d}
	}
	return h, nil
}
func private(ip net.IP) bool { return ip != nil && ip.IsPrivate() && ip.To4() != nil }
func printerURL(address string) (*url.URL, error) {
	if !strings.Contains(address, "://") {
		address = "http://" + address
	}
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !private(net.ParseIP(u.Hostname())) || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("Bruk en privat IPv4-adresse, eventuelt med port")
	}
	return u, nil
}
func validate(d Device) error {
	u, err := d.endpoint()
	if err != nil {
		return err
	}
	switch d.Kind {
	case "auto", "cc1", "moonraker", "octoprint":
	case "reprap":
		if d.Camera != "" {
			return errors.New("Kamera er foreløpig utilgjengelig for RepRapFirmware")
		}
	case "marlin":
		if d.Key == "" || d.Camera != "" {
			return errors.New("Marlin USB krever en OctoPrint API-nøkkel")
		}
		if u.Scheme == "https" {
			if _, err := usbPin(d.Fingerprint); err != nil {
				return err
			}
		}
	default:
		return errors.New("Ukjent skrivertype")
	}
	if d.Camera != "" {
		v, err := url.Parse(d.Camera)
		if err != nil || !strings.HasPrefix(d.Camera, "/") || v.Host != "" || v.IsAbs() || strings.HasPrefix(d.Camera, "//") {
			return errors.New("Kamera må angis som en sti på skriveren")
		}
	}
	if d.Kind == "cc1" && u.Port() != "" && u.Port() != "80" && u.Port() != "3030" {
		return errors.New("CC1 bruker port 3030")
	}
	return nil
}
func public(d Device) Device {
	d.Key = ""
	d.Profile = copyPrinterProfile(d.Profile)
	return d
}

func (h *Hub) saveLocked() error {
	if h.file == "" {
		return nil
	}
	devices := make([]Device, 0, len(h.printers))
	for _, p := range h.printers {
		devices = append(devices, p.Device)
	}
	data, err := json.MarshalIndent(devices, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(path.Dir(h.file), ".printers-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), h.file)
}
func (h *Hub) List() []Device {
	h.Lock()
	defer h.Unlock()
	out := make([]Device, 0, len(h.printers))
	for _, p := range h.printers {
		out = append(out, public(p.Device))
	}
	return out
}
func preparePrinter(d Device) (Device, error) {
	d.Address = strings.TrimSpace(d.Address)
	d.Profile = nil
	if d.Kind == "" {
		d.Kind = "auto"
	}
	if err := validate(d); err != nil {
		return Device{}, err
	}
	if d.Kind == "auto" {
		found, err := detect(d.Address, d.Key)
		if err != nil {
			return Device{}, err
		}
		found.Camera = d.Camera
		if d.Name != "" {
			found.Name = d.Name
		}
		d = found
	}
	if d.Name == "" {
		d.Name = map[string]string{"cc1": "Centauri Carbon", "moonraker": "Klipper", "octoprint": "OctoPrint", "marlin": "Marlin USB", "reprap": "RepRapFirmware"}[d.Kind]
	}
	if d.Kind == "moonraker" {
		u, _ := d.endpoint()
		if u.Port() == "" && u.Scheme == "http" && !strings.HasPrefix(d.Address, "http://") {
			u.Host = net.JoinHostPort(u.Hostname(), "7125")
			d.Address = u.String()
		}
	}
	return d, nil
}

// Probe uses the same address and driver validation as Add without saving a printer.
func (h *Hub) Probe(d Device) (Object, error) {
	if d.Kind == "marlin" && strings.TrimSpace(d.Key) == "" {
		address, err := usbPairAddress(d.Address)
		if err != nil {
			return nil, err
		}
		return Object{"kind": d.Kind, "address": address, "pairing_required": true}, nil
	}
	d, err := preparePrinter(d)
	if err != nil {
		return nil, err
	}
	printer := &Printer{Device: d}
	defer printer.close()
	status, err := printer.snapshot()
	if err != nil {
		return nil, err
	}
	return Object{"kind": d.Kind, "name": d.Name, "address": d.Address, "state": status["state"]}, nil
}

func (h *Hub) Add(d Device) (Device, error) {
	d, err := preparePrinter(d)
	if err != nil {
		return Device{}, err
	}
	p := &Printer{Device: d}
	_, err = p.snapshot()
	p.releaseSDCP()
	if err != nil {
		p.close()
		return Device{}, err
	}
	h.Lock()
	defer h.Unlock()
	for _, existing := range h.printers {
		u, _ := existing.endpoint()
		v, _ := d.endpoint()
		if existing.Kind == d.Kind && (u.Host == v.Host || (d.Kind == "cc1" && u.Hostname() == v.Hostname())) {
			p.close()
			return public(existing.Device), nil
		}
	}
	d.ID = randomHex(12)
	p.Device = d
	h.printers[d.ID] = p
	if err := h.saveLocked(); err != nil {
		delete(h.printers, d.ID)
		p.close()
		return Device{}, err
	}
	return public(d), nil
}
func (h *Hub) get(id string) (*Printer, error) {
	h.Lock()
	defer h.Unlock()
	p := h.printers[id]
	if p == nil {
		return nil, errors.New("Skriveren er ikke lagt til")
	}
	return p, nil
}
func (h *Hub) Remove(id string) error {
	h.Lock()
	p := h.printers[id]
	if p == nil {
		h.Unlock()
		return nil
	}
	delete(h.printers, id)
	if err := h.saveLocked(); err != nil {
		h.printers[id] = p
		h.Unlock()
		return err
	}
	h.Unlock()
	p.close()
	return nil
}
func (p *Printer) close() {
	p.Lock()
	defer p.Unlock()
	p.usbTransportMu.Lock()
	if p.usbTransport != nil {
		p.usbTransport.CloseIdleConnections()
	}
	p.usbTransportMu.Unlock()
	p.releaseSDCP()
}
func (h *Hub) Call(op, id string, data []byte) (any, error) {
	switch op {
	case "printers":
		return h.List(), nil
	case "discover":
		return Discover(), nil
	case "usb_pair_start":
		var args struct{ Address, Name, Label string }
		if err := json.Unmarshal(data, &args); err != nil {
			return nil, err
		}
		return h.StartUSBPair(context.Background(), args.Address, args.Name, args.Label)
	case "usb_pair_status":
		return h.CheckUSBPair(context.Background(), id)
	case "add", "probe":
		var d Device
		if err := json.Unmarshal(data, &d); err != nil {
			return nil, err
		}
		if op == "probe" {
			return h.Probe(d)
		}
		return h.Add(d)
	case "remove":
		return Object{}, h.Remove(id)
	case "printer_profile":
		var args struct {
			Profile json.RawMessage `json:"profile"`
		}
		if err := json.Unmarshal(data, &args); err != nil || args.Profile == nil {
			return nil, errors.New("Oppgi en skriverprofil eller be om å fjerne den")
		}
		var profile *PrinterProfile
		if err := json.Unmarshal(args.Profile, &profile); err != nil {
			return nil, errors.New("Ugyldige verdier i skriverprofilen")
		}
		return h.UpdateProfile(id, profile)
	}
	if op == "rename" {
		var args struct{ Name string }
		if err := json.Unmarshal(data, &args); err != nil {
			return nil, err
		}
		return h.Rename(id, args.Name)
	}
	p, err := h.get(id)
	if err != nil {
		return nil, err
	}
	p.Lock()
	defer p.unlockPrinter()
	args := Object{}
	if len(data) > 0 {
		if err = json.Unmarshal(data, &args); err != nil {
			return nil, err
		}
	}
	switch op {
	case "status":
		return p.snapshot()
	case "printer_profile_suggest":
		return p.suggestProfile()
	case "files":
		return p.files()
	case "canvas":
		return p.canvas()
	case "print_options":
		return p.ccPrintOptions(str(args["file"]))
	case "timelapses":
		return p.ccTimelapses()
	case "history":
		return p.history()
	case "action":
		return Object{}, p.action(args)
	}
	return nil, fmt.Errorf("Ukjent forespørsel")
}
func (h *Hub) Upload(id, name string, r io.Reader) (any, error) {
	return h.upload(context.Background(), id, name, r, false, false)
}

func (h *Hub) UploadWhenIdle(id, name string, r io.Reader) (any, error) {
	return h.upload(context.Background(), id, name, r, true, true)
}

func (h *Hub) UploadFromControl(ctx context.Context, id, name string, r io.Reader) (any, error) {
	return h.upload(ctx, id, name, r, true, false)
}

func (h *Hub) upload(ctx context.Context, id, name string, r io.Reader, requireIdle, reuse bool) (any, error) {
	p, err := h.get(id)
	if err != nil {
		return nil, err
	}
	if p.Kind == "reprap" {
		return nil, errors.New("RepRapFirmware støtter foreløpig bare overvåking i Centauri3D")
	}
	if !validFile(name) || path.Base(name) != name {
		return nil, errors.New("Velg en .gcode-, .gco- eller .g-fil")
	}
	f, err := os.CreateTemp("", "centauri3d-upload-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	n, err := io.Copy(f, io.LimitReader(r, MaxUpload+1))
	if err != nil {
		return nil, err
	}
	if n == 0 || n > MaxUpload {
		return nil, errors.New("Filen må være mellom 1 byte og 256 MB")
	}
	if _, err = f.Seek(0, 0); err != nil {
		return nil, err
	}
	p.Lock()
	defer p.unlockPrinter()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return Object{"name": name}, p.upload(ctx, name, f, n, requireIdle, reuse)
}
func validFile(name string) bool {
	if name == "" || len(name) > 1000 || strings.ContainsAny(name, "\\\r\n\x00") || strings.HasPrefix(name, "/") || path.Clean(name) != name || strings.HasPrefix(name, "../") {
		return false
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".gcode", ".gco", ".g":
		return true
	}
	return false
}

// Update changes a saved printer while retaining its identity and API key.
func (h *Hub) Update(d Device, clearKey bool) error {
	current, err := h.get(d.ID)
	if err != nil {
		return err
	}
	d.Profile = current.Profile
	d.Name = strings.TrimSpace(d.Name)
	d.Address = strings.TrimSpace(d.Address)
	if d.Name == "" || d.Kind == "auto" {
		return errors.New("Oppgi skrivernavn og skrivertype")
	}
	if d.Key == "" && !clearKey {
		d.Key = current.Key
	}
	if d.Kind == "cc1" || clearKey {
		d.Key = ""
	}
	if err = validate(d); err != nil {
		return err
	}

	return h.replace(current, d)
}

func (h *Hub) Rename(id, name string) (Device, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 100 || strings.ContainsFunc(name, unicode.IsControl) {
		return Device{}, errors.New("Oppgi et visningsnavn på inntil 100 tegn")
	}
	current, err := h.get(id)
	if err != nil {
		return Device{}, err
	}
	d := current.Device
	if d.Name == name {
		return public(d), nil
	}
	d.Name = name
	if err := h.replace(current, d); err != nil {
		return Device{}, err
	}
	return public(d), nil
}

func (h *Hub) replace(current *Printer, d Device) error {
	replacement := &Printer{Device: d}
	var err error
	if d.Kind != current.Kind || d.Address != current.Address || d.Key != current.Key || d.Fingerprint != current.Fingerprint {
		_, err = replacement.snapshot()
		replacement.releaseSDCP()
		if err != nil {
			replacement.close()
			return err
		}
	}
	if err := h.commitReplacement(current, replacement); err != nil {
		replacement.close()
		return err
	}
	current.close()
	return nil
}

func (h *Hub) commitReplacement(current, replacement *Printer) error {
	h.Lock()
	defer h.Unlock()
	id := replacement.ID
	if h.printers[id] != current {
		return errors.New("Skriveren har blitt endret. Oppdater siden.")
	}
	h.printers[id] = replacement
	if err := h.saveLocked(); err != nil {
		h.printers[id] = current
		return err
	}
	return nil
}
