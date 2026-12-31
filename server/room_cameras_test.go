package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRoomCameraParsesJPEGAndMJPEG(t *testing.T) {
	jpeg := []byte{0xff, 0xd8, 0x01, 0xff, 0xd9}
	for _, media := range []string{"image/jpeg", "multipart/x-mixed-replace; boundary=frame"} {
		t.Run(media, func(t *testing.T) {
			client := &http.Client{Transport: roomCameraTransport(func(req *http.Request) (*http.Response, error) {
				if req.URL.Host != "192.168.1.30:81" || req.URL.Path != "/stream" || req.Header.Get("Authorization") != "" {
					t.Fatalf("unexpected upstream request %v", req.URL)
				}
				body := jpeg
				if media != "image/jpeg" {
					body = append([]byte("--frame\r\nContent-Type: image/jpeg\r\n\r\n"), jpeg...)
					body = append(body, []byte("\r\n--frame--\r\n")...)
				}
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {media}},
					Body: io.NopCloser(bytes.NewReader(body))}, nil
			})}
			camera, err := openRoomCamera(context.Background(), client, roomCamera{URL: "http://192.168.1.30:81/stream"})
			if err != nil {
				t.Fatal(err)
			}
			defer camera.Close()
			frame, err := camera.Next()
			if err != nil || !bytes.Equal(frame, jpeg) {
				t.Fatalf("bad camera frame: %v, %v", frame, err)
			}
		})
	}
}

type roomCameraTransport func(*http.Request) (*http.Response, error)

func (f roomCameraTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestRoomCameraListHidesUpstreamAddressAndRequiresPairing(t *testing.T) {
	a := &app{directory: t.TempDir()}
	for _, address := range []string{"http://127.0.0.1/image", "http://example.com/x", "http://192.168.1.22/image?token=xyz"} {
		if err := a.changeRoomCamera("", "Room", address, false); err == nil {
			t.Fatalf("accepted invalid camera address %q", address)
		}
	}
	if err := a.changeRoomCamera("", "Room", "http://192.168.1.22:81/stream", false); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodGet, "/v1/room-cameras", nil)
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("room cameras visible without pairing: %d", w.Code)
	}
	w = httptest.NewRecorder()
	a.listRoomCameraAPI(w, r)
	var listed []roomCamera
	if err := json.NewDecoder(w.Body).Decode(&listed); err != nil || len(listed) != 1 ||
		listed[0].Name != "Room" || listed[0].ID == "" || listed[0].URL != "" {
		t.Fatalf("unexpected public camera inventory: %v, %v", listed, err)
	}
}
