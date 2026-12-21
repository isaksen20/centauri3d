package bridge

import (
	"bufio"
	"context"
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
	if s.parts == nil && s.read {
		return nil, io.EOF
	}
	s.read = true
	timeout := time.AfterFunc(7*time.Second, s.Close)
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

func (h *Hub) OpenCamera(ctx context.Context, id string) (*JPEGStream, error) {
	p, err := h.get(id)
	if err != nil {
		return nil, err
	}
	return p.openCamera(ctx)
}

func (p *Printer) openCamera(ctx context.Context) (*JPEGStream, error) {
	if p.Kind == "cc1" {
		return p.openCCCamera(ctx)
	}
	endpoint := p.Camera
	if endpoint == "" {
		if p.Kind == "moonraker" {
			endpoint = p.moonCamera()
		} else {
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
	stream, err := openCCStream(ctx, fallback)
	if err == nil || ctx.Err() != nil {
		return stream, err
	}
	// Some CC1 firmware returns HTTP 500 until SDCP has started the stream.
	p.Lock()
	if ctx.Err() != nil {
		p.Unlock()
		return nil, ctx.Err()
	}
	reply, activationErr := p.sdcpCall(386, Object{"Enable": 1}, "")
	p.Unlock()
	if activationErr != nil {
		return nil, fmt.Errorf("CC1 kunne ikke aktivere kameraet: %w", activationErr)
	}
	location := fallback
	if advertised := str(reply["VideoUrl"]); advertised != "" {
		location, err = ccCameraURL(host, advertised)
		if err != nil {
			return nil, err
		}
	}
	for delay := 200 * time.Millisecond; ; delay *= 2 {
		stream, err = openCCStream(ctx, location)
		if err == nil || ctx.Err() != nil || delay > 800*time.Millisecond {
			return stream, err
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

func ccCameraURL(host, raw string) (*url.URL, error) {
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.Hostname() != host || u.User != nil || u.Fragment != "" {
		return nil, errors.New("CC1 returnerte en ugyldig kameraadresse")
	}
	return u, nil
}

func openCCStream(ctx context.Context, address *url.URL) (*JPEGStream, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address.String(), nil)
	if err != nil {
		return nil, err
	}
	res, err := cameraHTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Fikk ikke kontakt med CC1-kameraet: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("CC1-kameraet svarte HTTP %d", res.StatusCode)
	}
	return NewJPEGStream(res), nil
}

func (h *Hub) Photo(id string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	stream, err := h.OpenCamera(ctx, id)
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	return stream.Next()
}
