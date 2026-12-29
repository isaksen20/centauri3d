package mobile

import (
	"context"
	"net/url"
)

func (l *Local) FilePreview(id, name string) ([]byte, error) {
	return l.hub.FilePreview(context.Background(), id, name)
}

func (r *Remote) FilePreview(id, name string) ([]byte, error) {
	params := url.Values{"id": {id}, "file": {name}}
	return r.request("GET", "/v1/file-preview?"+params.Encode(), "", nil, 0)
}

func (r *Remote) FailureImage(id, event string) ([]byte, error) {
	params := url.Values{"id": {id}, "event": {event}}
	return r.request("GET", "/v1/failure-image?"+params.Encode(), "", nil, 0)
}
