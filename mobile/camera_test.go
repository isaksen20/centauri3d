package mobile

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRemoteCameraPreviewKeepsConsecutiveFrames(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/camera" || r.URL.Query().Get("preview") != "" {
			t.Errorf("expected the regular camera stream, got %s", r.URL)
		}
		w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
		for _, value := range []byte{1, 2, 3} {
			fmt.Fprintf(w, "--frame\r\nContent-Type: image/jpeg\r\nContent-Length: 5\r\n\r\n")
			w.Write([]byte{0xff, 0xd8, value, 0xff, 0xd9})
			fmt.Fprint(w, "\r\n")
		}
		fmt.Fprint(w, "--frame--\r\n")
	}))
	defer server.Close()

	remote := &Remote{address: server.URL, http: server.Client()}
	camera := remote.Camera("printer", true)
	defer camera.Close()
	for _, value := range []byte{1, 2, 3} {
		frame, err := camera.Next()
		if err != nil || !bytes.Equal(frame, []byte{0xff, 0xd8, value, 0xff, 0xd9}) {
			t.Fatalf("frame %d: got %v, %v", value, frame, err)
		}
	}
}

func TestCameraResponseShowsPrinterError(t *testing.T) {
	_, err := cameraResponse(&http.Response{
		StatusCode: http.StatusUnprocessableEntity,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(`{"error":"CC1 kunne ikke aktivere kameraet"}`)),
	})
	if err == nil || err.Error() != "CC1 kunne ikke aktivere kameraet" {
		t.Fatalf("unexpected camera error: %v", err)
	}
}
