package mobile

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
)

func (r *Remote) Slicer(id string) (string, error) {
	reply, err := r.request("GET", "/v1/slicer?id="+url.QueryEscape(id), "", nil, 0)
	return string(reply), err
}

func (r *Remote) ImportSliceProfiles(id, name, file string) (string, error) {
	return r.slicerUpload("/v1/slicer/profiles", url.Values{"id": {id}, "name": {name}}, file)
}

func (r *Remote) StartSlice(id, name, file, machine, process, filament string, embedded, arrange bool) (string, error) {
	params := url.Values{"id": {id}, "name": {name}, "machine": {machine}, "process": {process}, "filament": {filament}}
	if embedded {
		params.Set("embedded", "1")
	}
	if arrange {
		params.Set("arrange", "1")
	}
	return r.slicerUpload("/v1/slicer", params, file)
}

func (r *Remote) slicerUpload(path string, params url.Values, file string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	reply, err := r.request("POST", path+"?"+params.Encode(), "application/octet-stream", f, info.Size())
	return string(reply), err
}

func (r *Remote) SaveSlice(id, job, name, file string) error {
	params := url.Values{"id": {id}, "job": {job}, "file": {name}}
	req, err := http.NewRequest(http.MethodGet, r.address+"/v1/slicer/result?"+params.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+r.token)
	res, err := r.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	const max = 256 << 20
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "application/octet-stream" || res.ContentLength > max {
		return errors.New("Slicerresultatet er utilgjengelig")
	}
	f, err := os.Create(file)
	if err != nil {
		return err
	}
	n, copyErr := io.Copy(f, io.LimitReader(res.Body, max+1))
	closeErr := f.Close()
	if err = errors.Join(copyErr, closeErr); err != nil {
		return err
	}
	if n == 0 || n > max || (res.ContentLength >= 0 && n != res.ContentLength) {
		return errors.New("Ufullstendig slicerresultat (" + strconv.FormatInt(n, 10) + " byte)")
	}
	return nil
}
