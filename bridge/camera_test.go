package bridge

import (
	"bytes"
	"context"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"io"
	"net/http"
	"testing"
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
