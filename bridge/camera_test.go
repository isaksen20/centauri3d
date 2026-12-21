package bridge

import (
	"bytes"
	"io"
	"net/http"
	"testing"
)

func TestCC1CameraURLStaysOnConfiguredPrinter(t *testing.T) {
	const host = "192.168.1.110"
	for _, source := range []string{host + ":3031/video", "http://" + host + ":3031/video"} {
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
