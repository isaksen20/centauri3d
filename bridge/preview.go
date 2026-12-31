package bridge

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
)

const maxFilePreview = 2 << 20

func (h *Hub) FilePreview(ctx context.Context, id, name string) ([]byte, error) {
	if !validFile(name) {
		return nil, errors.New("Ugyldig filnavn")
	}
	p, err := h.get(id)
	if err != nil {
		return nil, err
	}
	switch p.Kind {
	case "cc1":
		p.Lock()
		info, err := p.sdcpCall(260, Object{"Url": "/local/" + name}, "")
		p.unlockPrinter()
		if err != nil {
			return nil, err
		}
		return p.ccPreview(ctx, str(obj(info["FileInfo"])["Thumbnail"]))
	case "moonraker":
		return p.moonPreview(ctx, name)
	case "octoprint":
		res, err := p.requestContext(ctx, mediaHTTP, http.MethodGet, "/downloads/files/local/"+escapeFile(name), "", nil)
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		return inlinePreview(res.Body)
	}
	return nil, errors.New("Filen har ingen forhåndsvisning")
}

func (p *Printer) ccPreview(ctx context.Context, ref string) ([]byte, error) {
	base, err := printerURL(p.Address)
	if err != nil || ref == "" || len(ref) > 3*maxFilePreview {
		return nil, errors.New("Filen har ingen forhåndsvisning")
	}
	if strings.HasPrefix(ref, "data:image/") {
		prefix, body, ok := strings.Cut(ref, ",")
		if !ok || !strings.HasSuffix(prefix, ";base64") {
			return nil, errors.New("Ugyldig forhåndsvisning")
		}
		data, err := base64.StdEncoding.DecodeString(body)
		if err != nil {
			return nil, err
		}
		return checkedPreview(data)
	}
	reference, err := url.Parse(ref)
	if err != nil || reference.Path == "" || !strings.HasPrefix(reference.Path, "/") ||
		reference.User != nil || reference.Opaque != "" || reference.RawQuery != "" || reference.Fragment != "" ||
		path.Clean(reference.Path) != reference.Path || strings.ContainsAny(reference.Path, "\\\x00\r\n") {
		return nil, errors.New("Ugyldig forhåndsvisningsadresse")
	}
	if reference.Host != "" && (!strings.EqualFold(reference.Hostname(), base.Hostname()) ||
		(reference.Port() != "" && reference.Port() != "80" && reference.Port() != "3030")) {
		return nil, errors.New("Forhåndsvisningen ligger på en annen vert")
	}
	port := reference.Port()
	if port == "" {
		port = "80"
	}
	target := url.URL{Scheme: "http", Host: net.JoinHostPort(base.Hostname(), port), Path: reference.Path}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Close = true
	res, err := mediaHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	return readPreview(res)
}

func (p *Printer) moonPreview(ctx context.Context, name string) ([]byte, error) {
	meta, err := p.json("GET", "/server/files/metadata?filename="+url.QueryEscape(name), nil)
	if err != nil {
		return nil, err
	}
	var best string
	var area float64
	for _, raw := range arr(obj(meta["result"])["thumbnails"]) {
		thumbnail := obj(raw)
		relative := str(thumbnail["relative_path"])
		w, h, size := num(thumbnail["width"]), num(thumbnail["height"]), num(thumbnail["size"])
		if relative == "" || strings.HasPrefix(relative, "/") || relative == ".." || strings.HasPrefix(relative, "../") || path.Clean(relative) != relative ||
			strings.ContainsAny(relative, "\\\x00\r\n") || w < 1 || h < 1 || w > 2048 || h > 2048 || size > maxFilePreview {
			continue
		}
		if w*h > area {
			best, area = relative, w*h
		}
	}
	if best == "" {
		return nil, errors.New("Filen har ingen forhåndsvisning")
	}
	res, err := p.requestContext(ctx, mediaHTTP, http.MethodGet, "/server/files/gcodes/"+escapeFile(path.Join(path.Dir(name), best)), "", nil)
	if err != nil {
		return nil, err
	}
	return readPreview(res)
}

func readPreview(res *http.Response) ([]byte, error) {
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.ContentLength > maxFilePreview {
		return nil, errors.New("Filen har ingen tilgjengelig forhåndsvisning")
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxFilePreview+1))
	if err != nil {
		return nil, err
	}
	return checkedPreview(data)
}

func checkedPreview(data []byte) ([]byte, error) {
	if len(data) <= maxFilePreview {
		cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
		if err == nil && (format == "png" || format == "jpeg") && cfg.Width > 0 && cfg.Height > 0 &&
			cfg.Width <= 2048 && cfg.Height <= 2048 {
			return data, nil
		}
	}
	return nil, errors.New("Forhåndsvisningen er ikke et gyldig bilde")
}

func inlinePreview(gcode io.Reader) ([]byte, error) {
	scan := bufio.NewScanner(io.LimitReader(gcode, 2*maxFilePreview))
	scan.Buffer(make([]byte, 4096), 128<<10)
	var block strings.Builder
	var best []byte
	var area int
	collecting := false
	for scan.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(scan.Text(), ";"))
		switch {
		case strings.HasPrefix(line, "thumbnail begin "), strings.HasPrefix(line, "thumbnail_JPG begin "):
			block.Reset()
			collecting = true
		case collecting && (line == "thumbnail end" || line == "thumbnail_JPG end"):
			collecting = false
			data, err := base64.StdEncoding.DecodeString(block.String())
			if err == nil {
				cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
				if err == nil && cfg.Width > 0 && cfg.Width <= 2048 && cfg.Height > 0 && cfg.Height <= 2048 &&
					cfg.Width*cfg.Height > area {
					best, area = data, cfg.Width*cfg.Height
				}
			}
		case collecting:
			if block.Len()+len(line) > base64.StdEncoding.EncodedLen(maxFilePreview) {
				collecting = false
			} else {
				block.WriteString(line)
			}
		}
	}
	return checkedPreview(best)
}
