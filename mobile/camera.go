package mobile

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"centauri3d/bridge"
)

// Camera is read by one consumer. Close cancels any read in progress.
type Camera struct {
	ctx      context.Context
	cancel   context.CancelFunc
	open     func(context.Context) (*bridge.JPEGStream, error)
	stream   *bridge.JPEGStream
	preview  bool
	last     time.Time
	snapshot bool
}

func newCamera(preview bool, open func(context.Context) (*bridge.JPEGStream, error)) *Camera {
	ctx, cancel := context.WithCancel(context.Background())
	return &Camera{ctx: ctx, cancel: cancel, open: open, preview: preview}
}
func (l *Local) Camera(id string, preview bool) *Camera {
	return newCamera(preview, func(ctx context.Context) (*bridge.JPEGStream, error) {
		return l.hub.OpenCamera(ctx, id)
	})
}
func (r *Remote) Camera(id string, preview bool) *Camera {
	path := "/v1/camera?id=" + url.QueryEscape(id)
	if preview {
		path += "&preview=1"
	}
	fallback := false
	return newCamera(preview, func(ctx context.Context) (*bridge.JPEGStream, error) {
		endpoint := path
		if fallback {
			endpoint = "/v1/photo?id=" + url.QueryEscape(id)
		}
		req, err := http.NewRequestWithContext(ctx, "GET", r.address+endpoint, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+r.token)
		client := *r.http
		client.Timeout = 0
		res, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		if res.StatusCode == http.StatusNotFound && !fallback {
			res.Body.Close()
			fallback = true
			return r.openLegacyCamera(ctx, id)
		}
		return cameraResponse(res)
	})
}
func (r *Remote) openLegacyCamera(ctx context.Context, id string) (*bridge.JPEGStream, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", r.address+"/v1/photo?id="+url.QueryEscape(id), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+r.token)
	res, err := r.http.Do(req)
	if err != nil {
		return nil, err
	}
	return cameraResponse(res)
}
func cameraResponse(res *http.Response) (*bridge.JPEGStream, error) {
	if res.StatusCode != http.StatusOK {
		defer res.Body.Close()
		if res.StatusCode == http.StatusUnauthorized {
			return nil, errors.New("Paringen er utløpt eller trukket tilbake")
		}
		if res.Header.Get("Content-Type") == "application/json" {
			body, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
			return nil, responseError(res.StatusCode, body)
		}
		return nil, fmt.Errorf("Kameraet svarte HTTP %d", res.StatusCode)
	}
	return bridge.NewJPEGStream(res), nil
}
func (c *Camera) Close() { c.cancel() }
func (c *Camera) Next() ([]byte, error) {
	if c.snapshot {
		timer := time.NewTimer(time.Until(c.last.Add(time.Second)))
		defer timer.Stop()
		select {
		case <-c.ctx.Done():
			return nil, c.ctx.Err()
		case <-timer.C:
		}
	}
	if c.stream == nil {
		stream, err := c.open(c.ctx)
		if err != nil {
			return nil, err
		}
		c.stream = stream
		c.snapshot = !stream.Live()
	}
	for {
		frame, err := c.stream.Next()
		if err != nil || c.snapshot {
			c.stream.Close()
			c.stream = nil
		}
		if err != nil {
			return nil, err
		}
		if c.snapshot || !c.preview || time.Since(c.last) >= 190*time.Millisecond {
			c.last = time.Now()
			return frame, nil
		}
	}
}

func (r *Remote) RoomCameras() (string, error) {
	body, err := r.request("GET", "/v1/room-cameras", "", nil, 0)
	return string(body), err
}

func (r *Remote) WallSnapshot(id string, room bool) ([]byte, error) {
	base := "/v1/photo?id="
	if room {
		base = "/v1/room-camera/photo?id="
	}
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", r.address+base+url.QueryEscape(id), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+r.token)
	res, err := r.http.Do(req)
	if err != nil {
		return nil, err
	}
	stream, err := cameraResponse(res)
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	return stream.Next()
}

func (r *Remote) RoomCamera(id string) *Camera {
	return newCamera(false, func(ctx context.Context) (*bridge.JPEGStream, error) {
		req, err := http.NewRequestWithContext(ctx, "GET", r.address+"/v1/room-camera/stream?id="+url.QueryEscape(id), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+r.token)
		client := *r.http
		client.Timeout = 0
		res, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		return cameraResponse(res)
	})
}
