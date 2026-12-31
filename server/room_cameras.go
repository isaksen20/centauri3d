package main

import (
	"context"
	"crypto/subtle"
	"errors"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"centauri3d/bridge"
	"centauri3d/internal/lanpair"
)

type roomCamera struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

var roomCameraHTTP = &http.Client{
	Transport: &http.Transport{DialContext: (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
		ResponseHeaderTimeout: 4 * time.Second, IdleConnTimeout: 10 * time.Second},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func roomCameraURL(value string) (*url.URL, error) {
	address, err := url.Parse(strings.TrimSpace(value))
	if err != nil || (address.Scheme != "http" && address.Scheme != "https") ||
		!lanpair.Private(net.ParseIP(address.Hostname())) || address.User != nil ||
		address.Fragment != "" || address.RawQuery != "" || address.ForceQuery || address.Path == "" {
		return nil, errors.New("Oppgi en lokal HTTP- eller HTTPS-adresse til et JPEG-bilde eller en MJPEG-strøm, for eksempel http://192.168.1.30:81/stream")
	}
	return address, nil
}

func (a *app) roomCameraList() []roomCamera {
	a.Lock()
	defer a.Unlock()
	return append([]roomCamera{}, a.roomCameras...)
}

func (a *app) changeRoomCamera(id, name, address string, remove bool) error {
	var camera roomCamera
	if !remove {
		name = strings.TrimSpace(name)
		if name == "" || len([]rune(name)) > 100 || strings.ContainsFunc(name, unicode.IsControl) {
			return errors.New("Oppgi et kameranavn på inntil 100 tegn")
		}
		value, err := roomCameraURL(address)
		if err != nil {
			return err
		}
		camera = roomCamera{ID: id, Name: name, URL: value.String()}
	}
	a.Lock()
	defer a.Unlock()
	next := slices.Clone(a.roomCameras)
	i := slices.IndexFunc(next, func(old roomCamera) bool { return old.ID == id })
	if id != "" && i < 0 {
		return errors.New("Kameraet finnes ikke på serveren")
	}
	switch {
	case remove && i >= 0:
		next = slices.Delete(next, i, i+1)
	case remove:
		return errors.New("Velg et kamera som skal fjernes")
	case i >= 0:
		next[i] = camera
	default:
		if len(next) >= 16 {
			return errors.New("Serveren har nådd grensen på 16 romkameraer")
		}
		camera.ID = token(12)
		next = append(next, camera)
	}
	if err := writeJSONFile(filepath.Join(a.directory, "room-cameras.json"), next); err != nil {
		return err
	}
	a.roomCameras = next
	return nil
}

func openRoomCamera(ctx context.Context, client *http.Client, camera roomCamera) (*bridge.JPEGStream, error) {
	address, err := roomCameraURL(camera.URL)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address.String(), nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, errors.New("Fikk ikke kontakt med romkameraet")
	}
	content, params, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if res.StatusCode != http.StatusOK || (content != "image/jpeg" && (content != "multipart/x-mixed-replace" || params["boundary"] == "")) {
		res.Body.Close()
		return nil, errors.New("Kameraet må levere JPEG eller MJPEG. Sjekk at adressen peker til /capture eller /stream")
	}
	return bridge.NewJPEGStream(res), nil
}

func (a *app) listRoomCameraAPI(w http.ResponseWriter, _ *http.Request) {
	cameras := a.roomCameraList()
	for i := range cameras {
		cameras[i].URL = ""
	}
	jsonReply(w, http.StatusOK, cameras)
}

func (a *app) roomCameraSource(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	cameras := a.roomCameraList()
	i := slices.IndexFunc(cameras, func(camera roomCamera) bool { return camera.ID == id })
	if i < 0 {
		fail(w, http.StatusNotFound, "Romkameraet finnes ikke på serveren")
		return
	}
	source := func(ctx context.Context) (*bridge.JPEGStream, error) {
		return openRoomCamera(ctx, roomCameraHTTP, cameras[i])
	}
	key := sessionKey(r)
	if r.URL.Path == "/v1/room-camera/photo" {
		select {
		case a.cameraSlots <- struct{}{}:
			defer func() { <-a.cameraSlots }()
		default:
			fail(w, http.StatusTooManyRequests, "For mange samtidige kameravisninger")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		stream, err := source(ctx)
		if err != nil {
			fail(w, http.StatusBadGateway, err.Error())
			return
		}
		defer stream.Close()
		frame, err := stream.Next()
		if err != nil {
			fail(w, http.StatusBadGateway, "Fikk ikke et JPEG-bilde fra romkameraet")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(frame)
		return
	}
	a.streamCameraSource(w, r, source, func() bool {
		a.Lock()
		defer a.Unlock()
		return time.Now().Before(a.sessions[key].Expires)
	})
}

func (a *app) adminRoomCameras(w http.ResponseWriter, r *http.Request) {
	key, session := a.adminSession(r)
	if key == "" {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	data := struct {
		CSRF, Error string
		Cameras     []roomCamera
	}{CSRF: session.CSRF}
	if r.Method == http.MethodPost {
		if !adminForm(w, r) {
			return
		}
		if subtle.ConstantTimeCompare([]byte(session.CSRF), []byte(r.PostForm.Get("csrf"))) != 1 {
			fail(w, http.StatusForbidden, "Ugyldig skjemaøkt")
			return
		}
		err := a.changeRoomCamera(r.PostForm.Get("id"), r.PostForm.Get("name"), r.PostForm.Get("url"), r.PostForm.Get("action") == "remove")
		if err == nil {
			http.Redirect(w, r, "/admin/room-cameras", http.StatusSeeOther)
			return
		}
		data.Error = err.Error()
	}
	data.Cameras = a.roomCameraList()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if data.Error != "" {
		w.WriteHeader(http.StatusUnprocessableEntity)
	}
	_ = adminPage.ExecuteTemplate(w, "room-cameras.html", data)
}
