package bridge

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"path"
	"sort"
	"strings"
	"time"
)

const MaxTimelapse = 2 << 30
const ccVideoDirectory = "/local/aic_tlp/"

func ccVideoName(source string) string {
	name, ok := strings.CutPrefix(source, ccVideoDirectory)
	if !ok || name != path.Base(name) || len(name) > 512 || strings.ContainsAny(name, "\\\x00\r\n") || !strings.EqualFold(path.Ext(name), ".mp4") {
		return ""
	}
	return name
}

func (p *Printer) ccTimelapses() ([]Object, error) {
	if p.Kind != "cc1" {
		return nil, errors.New("Tidsforløp er utilgjengelig på denne skriveren")
	}
	reply, err := p.sdcpCall(320, nil, "")
	if err != nil {
		return nil, err
	}
	ids := arr(reply["HistoryData"])
	out := []Object{}
	seen := map[string]bool{}
	for start := 0; start < len(ids); start += 30 {
		reply, err = p.sdcpCall(321, Object{"Id": ids[start:min(start+30, len(ids))]}, "")
		if err != nil {
			return nil, err
		}
		for _, raw := range arr(reply["HistoryDetailList"]) {
			job := obj(raw)
			name := ccVideoName(str(job["TimeLapseVideoUrl"]))
			if name == "" || !flag(job["TimeLapseVideoStatus"]) || seen[name] {
				continue
			}
			seen[name] = true
			out = append(out, Object{"name": name, "size": job["TimeLapseVideoSize"], "time": job["BeginTime"]})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return num(out[i]["time"]) > num(out[j]["time"]) })
	return out, nil
}

// Timelapse opens a video from the selected printer on its HTTP file service.
// The caller must close the response after streaming it.
func (h *Hub) Timelapse(ctx context.Context, id, name string) (*http.Response, error) {
	p, err := h.get(id)
	if err != nil {
		return nil, err
	}
	source := ccVideoDirectory + name
	if p.Kind != "cc1" || ccVideoName(source) == "" {
		return nil, errors.New("Ugyldig tidsforløp for denne skriveren")
	}
	address, err := printerURL(p.Address)
	if err != nil {
		return nil, err
	}
	device := &Printer{Device: p.Device}
	defer func() {
		if device.sdcp != nil {
			device.sdcp.close()
		}
	}()
	state, err := device.ccStatus()
	if err != nil {
		return nil, err
	}
	if state["state"] != "idle" {
		return nil, errors.New("Vent til CC1 er ledig før du laster ned tidsforløpet")
	}
	reply, err := device.sdcpCall(323, Object{"Url": []string{source}}, "")
	if err == nil {
		for _, candidate := range arr(reply["Data"]) {
			file := str(candidate)
			if strings.HasPrefix(file, "/") && path.Clean(file) == file && path.Base(file) == name {
				source = file
				break
			}
		}
	}
	address.Scheme = "http"
	address.Host = net.JoinHostPort(address.Hostname(), "80")
	address.Path = source
	for attempt := range 4 {
		res, openErr := openCCVideo(ctx, address.String())
		if openErr == nil {
			return res, nil
		}
		// The HTTP file may already exist even if the export request was refused.
		if err != nil || attempt == 3 {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(attempt+1) * time.Second):
		}
	}
	return nil, errors.New("CC1 kunne ikke levere videoen. Opptaket kan være slettet eller ufullstendig.")
}

func openCCVideo(ctx context.Context, address string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	res, err := timelapseHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK || res.ContentLength > MaxTimelapse {
		res.Body.Close()
		return nil, errors.New("Skriveren returnerte ingen nedlastbar video")
	}
	reader := bufio.NewReader(res.Body)
	header, readErr := reader.Peek(12)
	if readErr != nil || string(header[4:8]) != "ftyp" {
		res.Body.Close()
		return nil, errors.New("Skriveren returnerte ingen gyldig MP4-video")
	}
	// Preserve bytes already read for format validation.
	res.Body = struct {
		io.Reader
		io.Closer
	}{reader, res.Body}
	return res, nil
}

var timelapseHTTP = func() *http.Client {
	c := client(5 * time.Second)
	c.Timeout = 10 * time.Minute
	c.Transport.(*http.Transport).ResponseHeaderTimeout = 6 * time.Second
	return c
}()

// CopyTimelapse caps disk and bandwidth use even when the source omits its size.
func CopyTimelapse(out io.Writer, in *http.Response) error {
	defer in.Body.Close()
	n, err := io.Copy(out, io.LimitReader(in.Body, MaxTimelapse+1))
	if err != nil {
		return err
	}
	if n > MaxTimelapse || (in.ContentLength >= 0 && n != in.ContentLength) {
		return errors.New("Videoen er for stor eller nedlastingen ble avbrutt")
	}
	return nil
}
