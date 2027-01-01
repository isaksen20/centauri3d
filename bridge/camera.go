package bridge

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"centauri3d/internal/usbpair"
	"centauri3d/internal/usbvideo"
)

const maxJPEG = 4 << 20

var cameraHTTP = func() *http.Client {
	c := client(5 * time.Second)
	c.Timeout = 0
	c.Transport.(*http.Transport).ResponseHeaderTimeout = 5 * time.Second
	return c
}()

// JPEGStream reads consecutive frames, or one frame from a snapshot-only camera.
type JPEGStream struct {
	body  io.ReadCloser
	parts *multipart.Reader
	read  bool
	first []byte
}

func NewJPEGStream(res *http.Response) *JPEGStream {
	media, args, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	s := &JPEGStream{body: res.Body}
	if strings.HasPrefix(media, "multipart/") && args["boundary"] != "" {
		boundary := args["boundary"]
		in := bufio.NewReader(res.Body)
		if strings.HasPrefix(boundary, "--") {
			// Some firmware includes the wire delimiter in the boundary parameter.
			timeout := time.AfterFunc(7*time.Second, s.Close)
			prefix, _ := in.Peek(2 + len(boundary))
			timeout.Stop()
			if strings.HasPrefix(string(prefix), boundary+"\r") || strings.HasPrefix(string(prefix), boundary+"\n") {
				boundary = strings.TrimPrefix(boundary, "--")
			}
		}
		s.parts = multipart.NewReader(in, boundary)
	}
	return s
}

func (s *JPEGStream) Live() bool { return s.parts != nil }
func (s *JPEGStream) Close()     { s.body.Close() }

func (s *JPEGStream) Next() ([]byte, error) {
	if s.first != nil {
		frame := s.first
		s.first = nil
		return frame, nil
	}
	return s.next(7 * time.Second)
}

func (s *JPEGStream) next(wait time.Duration) ([]byte, error) {
	if s.parts == nil && s.read {
		return nil, io.EOF
	}
	s.read = true
	timeout := time.AfterFunc(wait, s.Close)
	defer timeout.Stop()
	var in io.Reader = s.body
	length := 0
	if s.parts != nil {
		part, err := s.parts.NextPart()
		if err != nil {
			return nil, err
		}
		in = part
		length, _ = strconv.Atoi(part.Header.Get("Content-Length"))
	}
	if length > maxJPEG {
		return nil, errors.New("Kamerabildet er for stort")
	}
	var data []byte
	var err error
	if length > 0 {
		data = make([]byte, length)
		_, err = io.ReadFull(in, data)
	} else {
		data, err = io.ReadAll(io.LimitReader(in, maxJPEG+1))
	}
	if err != nil {
		return nil, err
	}
	if len(data) < 4 || len(data) > maxJPEG || data[0] != 0xff || data[1] != 0xd8 || data[len(data)-2] != 0xff || data[len(data)-1] != 0xd9 {
		return nil, errors.New("Kameraet returnerte ikke et gyldig JPEG-bilde")
	}
	return data, nil
}

func localCamera(v any) string {
	s := str(v)
	u, err := url.Parse(s)
	if err == nil && strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "//") && u.Host == "" && u.Scheme == "" {
		return s
	}
	return ""
}
func (p *Printer) moonCamera() string {
	m, err := p.json("GET", "/server/webcams/list", nil)
	if err != nil {
		return ""
	}
	for _, v := range arr(obj(m["result"])["webcams"]) {
		w := obj(v)
		if !flag(w["enabled"]) {
			continue
		}
		if s := localCamera(w["stream_url"]); s != "" {
			return s
		}
		if s := localCamera(w["snapshot_url"]); s != "" {
			return s
		}
	}
	return ""
}
func (p *Printer) octoCamera() string {
	m, err := p.json("GET", "/api/settings", nil)
	if err != nil {
		return ""
	}
	w := obj(m["webcam"])
	for _, k := range []string{"streamUrl", "stream", "snapshot"} {
		if s := localCamera(w[k]); s != "" {
			return s
		}
	}
	return ""
}

var usbCameraStatusHTTP = client(2 * time.Second)

func (h *Hub) NodeCameraSettings(ctx context.Context, id, method string, body io.Reader) (json.RawMessage, error) {
	p, err := h.get(id)
	if err != nil {
		return nil, err
	}
	if p.Kind != "marlin" || p.Address == usbLocalAddress || !usbpair.ValidToken(p.Key) {
		return nil, errors.New("Kamerainnstillinger krever en paret skrivernode")
	}
	if method != http.MethodGet && method != http.MethodPut {
		return nil, errors.New("Ugyldig kamerahandling")
	}
	res, err := p.requestContext(ctx, lanHTTP, method, "/camera/settings", "application/json", body)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var report json.RawMessage
	if err := json.NewDecoder(io.LimitReader(res.Body, 2048)).Decode(&report); err != nil {
		return nil, errors.New("Noden returnerte ugyldige kamerainnstillinger")
	}
	return report, nil
}

func (p *Printer) marlinCameraRequest(ctx context.Context, client *http.Client, action string) (*http.Response, error) {
	endpoint := usbvideo.Endpoint(action)
	if endpoint == "" {
		return nil, errors.New("Ugyldig kameraforespørsel")
	}
	if p.Address != usbLocalAddress {
		return p.requestContext(ctx, client, http.MethodGet, "/camera"+endpoint, "", nil)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+usbvideo.Address+endpoint, nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, errors.New("Fikk ikke kontakt med USB-kameraet")
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, errors.New("USB-kameraet er utilgjengelig")
	}
	return res, nil
}

func (p *Printer) marlinCameraOnline() bool {
	res, err := p.marlinCameraRequest(context.Background(), usbCameraStatusHTTP, "state")
	return err == nil && usbvideo.Online(res)
}

func (h *Hub) OpenCamera(ctx context.Context, id string) (*JPEGStream, error) {
	p, err := h.get(id)
	if err != nil {
		return nil, err
	}
	return p.openCamera(ctx)
}

func (p *Printer) openCamera(ctx context.Context) (*JPEGStream, error) {
	switch p.Kind {
	case "cc1":
		return p.openCCCamera(ctx)
	case "reprap":
		return nil, errors.New("Kamera er foreløpig utilgjengelig for RepRapFirmware")
	case "marlin":
		res, err := p.marlinCameraRequest(ctx, cameraHTTP, "stream")
		if err != nil {
			return nil, err
		}
		return NewJPEGStream(res), nil
	}
	endpoint := p.Camera
	if endpoint == "" {
		switch p.Kind {
		case "moonraker":
			endpoint = p.moonCamera()
		case "octoprint":
			endpoint = p.octoCamera()
		}
	}
	if endpoint == "" {
		return nil, errors.New("Kamera er ikke konfigurert")
	}
	res, err := p.requestContext(ctx, cameraHTTP, "GET", endpoint, "", nil)
	if err != nil {
		return nil, err
	}
	return NewJPEGStream(res), nil
}

func (p *Printer) openCCCamera(ctx context.Context) (*JPEGStream, error) {
	printer, err := printerURL(p.Address)
	if err != nil {
		return nil, err
	}
	host := printer.Hostname()
	fallback := &url.URL{Scheme: "http", Host: net.JoinHostPort(host, "3031"), Path: "/video"}

	// Serialize cold-start negotiation while leaving the live connections independent.
	p.ccCameraMu.Lock()
	defer p.ccCameraMu.Unlock()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	location := fallback
	if p.ccCameraAddress != "" {
		if cached, err := ccCameraURL(host, p.ccCameraAddress); err == nil {
			location = cached
		}
	}
	stream, err := openCCStream(ctx, location)
	if err == nil || ctx.Err() != nil {
		return stream, err
	}

	// Retry a cold start once if the printer restarted since it was discovered.
	var reply Object
	var activationErr error
	for attempt := 0; attempt < 2 && ctx.Err() == nil; attempt++ {
		p.Lock()
		reply, activationErr = p.sdcpCall(386, Object{"Enable": 1}, "")
		p.unlockPrinter()
		var refused *sdcpAckError
		if activationErr == nil || errors.As(activationErr, &refused) {
			break
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	location = fallback
	if advertised := str(reply["VideoUrl"]); advertised != "" {
		if valid, err := ccCameraURL(host, advertised); err == nil {
			location = valid
		}
	}
	for _, delay := range []time.Duration{100 * time.Millisecond, 400 * time.Millisecond, time.Second, 2 * time.Second} {
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
		stream, err = openCCStream(ctx, location)
		if err == nil {
			p.ccCameraAddress = location.String()
			return stream, nil
		}
	}
	if activationErr != nil {
		return nil, fmt.Errorf("CC1 kunne ikke aktivere kameraet: %w", activationErr)
	}
	return nil, err
}

func ccCameraURL(host, raw string) (*url.URL, error) {
	if strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") {
		raw = "http://" + net.JoinHostPort(host, "3031") + raw
	} else if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.Hostname() != host || u.User != nil || u.Fragment != "" {
		return nil, errors.New("CC1 returnerte en ugyldig kameraadresse")
	}
	return u, nil
}

func openCCStream(ctx context.Context, address *url.URL) (*JPEGStream, error) {
	target := *address
	query := target.Query()
	query.Set("timestamp", strconv.FormatInt(time.Now().UnixMilli(), 10))
	target.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Close = true
	res, err := cameraHTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Fikk ikke kontakt med CC1-kameraet: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("CC1-kameraet svarte HTTP %d", res.StatusCode)
	}
	stream := NewJPEGStream(res)
	first, err := stream.next(2 * time.Second)
	if err != nil {
		stream.Close()
		return nil, err
	}
	stream.first = first
	return stream, nil
}

func (h *Hub) Photo(id string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
	defer cancel()
	return h.PhotoContext(ctx, id)
}

func (h *Hub) PhotoContext(ctx context.Context, id string) ([]byte, error) {
	p, err := h.get(id)
	if err != nil {
		return nil, err
	}
	if p.Kind == "marlin" {
		response, err := p.marlinCameraRequest(ctx, cameraHTTP, "snapshot")
		if err != nil {
			return nil, err
		}
		if strings.EqualFold(response.Header.Get("X-UStreamer-Online"), "false") {
			response.Body.Close()
			return nil, errors.New("USB-kameraet er frakoblet")
		}
		stream := NewJPEGStream(response)
		defer stream.Close()
		return stream.Next()
	}
	stream, err := p.openCamera(ctx)
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	return stream.Next()
}
