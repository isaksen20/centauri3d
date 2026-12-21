package bridge

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCCVideoChecksFormatAndStreamsOriginalBytes(t *testing.T) {
	video := []byte("\x00\x00\x00\x18ftypisom\x00\x00\x02\x00isommp41")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/video.mp4" {
			w.Write(video)
			return
		}
		w.Write([]byte("<html>Export unavailable</html>"))
	}))
	defer server.Close()
	response, err := openCCVideo(t.Context(), server.URL+"/video.mp4")
	if err != nil {
		t.Fatal(err)
	}
	var downloaded bytes.Buffer
	if err := CopyTimelapse(&downloaded, response); err != nil || !bytes.Equal(downloaded.Bytes(), video) {
		t.Fatalf("download lost data: %v", err)
	}
	if _, err := openCCVideo(t.Context(), server.URL+"/missing.mp4"); err == nil {
		t.Fatal("an HTML error page was accepted as a video")
	}
}
