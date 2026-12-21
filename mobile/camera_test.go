package mobile

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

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
