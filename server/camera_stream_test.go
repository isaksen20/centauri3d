package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"centauri3d/bridge"
)

func TestCameraStreamKeepsFramesForLegacyPreviewRequests(t *testing.T) {
	var upstream bytes.Buffer
	for _, value := range []byte{1, 2, 3} {
		fmt.Fprint(&upstream, "--frame\r\nContent-Type: image/jpeg\r\nContent-Length: 5\r\n\r\n")
		upstream.Write([]byte{0xff, 0xd8, value, 0xff, 0xd9})
		fmt.Fprint(&upstream, "\r\n")
	}
	fmt.Fprint(&upstream, "--frame--\r\n")

	a := &app{cameraSlots: make(chan struct{}, 1)}
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/v1/camera?id=printer&preview=1", nil)
	a.streamCameraSource(response, request, func(context.Context) (*bridge.JPEGStream, error) {
		return bridge.NewJPEGStream(&http.Response{
			Header: http.Header{"Content-Type": {"multipart/x-mixed-replace; boundary=frame"}},
			Body:   io.NopCloser(&upstream),
		}), nil
	}, func() bool { return true })

	stream := bridge.NewJPEGStream(response.Result())
	defer stream.Close()
	for _, value := range []byte{1, 2, 3} {
		frame, err := stream.Next()
		if err != nil || !bytes.Equal(frame, []byte{0xff, 0xd8, value, 0xff, 0xd9}) {
			t.Fatalf("frame %d: got %v, %v", value, frame, err)
		}
	}
}
