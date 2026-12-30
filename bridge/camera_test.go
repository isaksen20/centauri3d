package bridge

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestCC1CameraURLStaysOnConfiguredPrinter(t *testing.T) {
	const host = "192.168.1.110"
	for _, source := range []string{host + ":3031/video", "http://" + host + ":3031/video", "/video"} {
		u, err := ccCameraURL(host, source)
		if err != nil || u.String() != "http://192.168.1.110:3031/video" {
			t.Fatalf("valid camera URL rejected: %v", err)
		}
	}
	for _, source := range []string{"http://192.168.1.111:3031/video", "http://192.168.1.110@192.168.1.111/video"} {
		if _, err := ccCameraURL(host, source); err == nil {
			t.Fatalf("accepted camera URL outside configured printer: %s", source)
		}
	}
}

func TestCameraReadsConsecutiveJPEGs(t *testing.T) {
	for _, test := range []struct{ name, boundary, wire string }{
		{"standard", "test", "--test"},
		{"CC1 reports delimiter", "--foo", "--foo"},
		{"leading dashes in boundary", "--test", "----test"},
	} {
		t.Run(test.name, func(t *testing.T) {
			one := []byte{0xff, 0xd8, 1, 0xff, 0xd9}
			two := []byte{0xff, 0xd8, 2, 0xff, 0xd9}
			var body bytes.Buffer
			for _, data := range [][]byte{one, two} {
				body.WriteString(test.wire + "\r\nContent-Type: image/jpeg\r\nContent-Length: 5\r\n\r\n")
				body.Write(data)
				body.WriteString("\r\n")
			}
			body.WriteString(test.wire + "--\r\n")
			source := NewJPEGStream(&http.Response{Body: io.NopCloser(&body), Header: http.Header{"Content-Type": {"multipart/x-mixed-replace; boundary=" + test.boundary}}})
			defer source.Close()
			for _, want := range [][]byte{one, two} {
				got, err := source.Next()
				if err != nil || !bytes.Equal(got, want) {
					t.Fatalf("frame %x, error %v", got, err)
				}
			}
		})
	}
}

func TestCC1ColdCameraActivatesOnFirstFrameFailure(t *testing.T) {
	var started atomic.Bool
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		var packet Object
		if ws.ReadJSON(&packet) != nil {
			return
		}
		request := obj(packet["Data"])
		if num(request["Cmd"]) != 386 || num(obj(request["Data"])["Enable"]) != 1 {
			t.Error("expected SDCP camera enable")
			return
		}
		started.Store(true)
		_ = ws.WriteJSON(Object{"Topic": "sdcp/response/test", "Data": Object{
			"RequestID": request["RequestID"], "Data": Object{"Ack": 0, "VideoUrl": "/video"},
		}})
	}))
	defer server.Close()
	socket, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	printer := &Printer{Device: Device{Address: "192.168.1.110", Kind: "cc1"}, sdcp: &sdcpClient{ws: socket, last: time.Now()}}
	printer.sdcp.identity.Data.MainboardID = "test"
	frame := []byte{0xff, 0xd8, 7, 0xff, 0xd9}
	original := cameraHTTP
	t.Cleanup(func() { cameraHTTP = original })
	cameraHTTP = &http.Client{Transport: testTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Query().Get("timestamp") == "" {
			t.Error("camera request omitted the stream timestamp")
		}
		data := []byte("camera is not initialized")
		if started.Load() {
			data = frame
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"image/jpeg"}},
			Body: io.NopCloser(bytes.NewReader(data))}, nil
	})}
	stream, err := printer.openCCCamera(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	got, err := stream.Next()
	if err != nil || !bytes.Equal(got, frame) || !started.Load() {
		t.Fatalf("first frame after start = %x, error %v", got, err)
	}
}

func TestMarlinUSBWebcamStatusStreamAndSnapshot(t *testing.T) {
	body, mimeType := marlinCameraFixture(t)
	original := usbCameraStatusHTTP
	usbCameraStatusHTTP = &http.Client{Transport: testTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "http://127.0.0.1:8088/state" {
			t.Fatalf("unexpected webcam status URL: %s", r.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"result":{"source":{"online":true}}}`))}, nil
	})}
	t.Cleanup(func() { usbCameraStatusHTTP = original })
	offline := false
	previous := cameraHTTP
	cameraHTTP = &http.Client{Transport: testTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "127.0.0.1:8088" {
			t.Fatalf("unexpected webcam address: %s", r.URL)
		}
		h := http.Header{}
		switch r.URL.Path {
		case "/stream":
			h.Set("Content-Type", mimeType)
			return &http.Response{StatusCode: http.StatusOK, Header: h, Body: io.NopCloser(bytes.NewReader(body))}, nil
		case "/snapshot":
			h.Set("Content-Type", "image/jpeg")
			h.Set("X-UStreamer-Online", strconv.FormatBool(!offline))
			return &http.Response{StatusCode: http.StatusOK, Header: h, Body: io.NopCloser(bytes.NewReader([]byte{0xff, 0xd8, 0xff, 0xd9}))}, nil
		}
		t.Fatalf("unexpected webcam endpoint: %s", r.URL.Path)
		return nil, nil
	})}
	t.Cleanup(func() { cameraHTTP = previous })

	fakeLAN(t, func(r *http.Request) (int, string) {
		switch r.URL.Path {
		case "/api/job":
			return http.StatusOK, `{"state":"Operational"}`
		case "/api/printer":
			return http.StatusOK, `{}`
		}
		t.Fatalf("unexpected OctoPrint endpoint: %s", r.URL.Path)
		return http.StatusNotFound, ""
	})
	h, _ := NewHub("")
	device, err := h.Add(Device{Kind: "marlin", Address: usbLocalAddress, Key: "print-only"})
	if err != nil {
		t.Fatal(err)
	}
	status, err := h.Call("status", device.ID, nil)
	if err != nil || obj(obj(status)["caps"])["camera"] != true {
		t.Fatalf("USB camera was not advertised: %v, %v", status, err)
	}
	stream, err := h.OpenCamera(context.Background(), device.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if !stream.Live() {
		t.Fatal("USB camera fell back to a still image")
	}
	for i := 0; i < 2; i++ {
		if _, err := stream.Next(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.Photo(device.ID); err != nil {
		t.Fatal(err)
	}
	offline = true
	if _, err := h.Photo(device.ID); err == nil {
		t.Fatal("offline placeholder was accepted")
	}
}

func marlinCameraFixture(t *testing.T) ([]byte, string) {
	t.Helper()
	var content bytes.Buffer
	writer := multipart.NewWriter(&content)
	for i := 0; i < 2; i++ {
		part, err := writer.CreatePart(textproto.MIMEHeader{"Content-Type": {"image/jpeg"}})
		if err != nil {
			t.Fatal(err)
		}
		part.Write([]byte{0xff, 0xd8, 0xff, 0xd9})
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return content.Bytes(), "multipart/x-mixed-replace; boundary=" + writer.Boundary()
}
