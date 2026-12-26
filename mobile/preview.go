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
