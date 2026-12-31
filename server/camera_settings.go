package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"

	"centauri3d/bridge"
	"centauri3d/internal/lanpair"
	"centauri3d/internal/usbpair"
	"centauri3d/internal/usbvideo"
)

const cameraControlSocket = "/run/centauri3d-camera-csi/control.sock"

type pictureValues struct {
	Brightness   int  `json:"brightness"`
	Contrast     int  `json:"contrast"`
	Saturation   int  `json:"saturation"`
	Gamma        int  `json:"gamma"`
	Exposure     bool `json:"auto_exposure"`
	WhiteBalance bool `json:"white_balance"`
}

type pictureStatus struct {
	Values         pictureValues `json:"values"`
	SensorControls bool          `json:"sensor_controls"`
	Error          string        `json:"error"`
}

func pictureSocketAvailable() bool {
	info, err := os.Stat(cameraControlSocket)
	return err == nil && info.Mode()&os.ModeSocket != 0
}

func cameraSettingsLink(printer bridge.Device, local bool) string {
	if printer.Kind != "marlin" {
		return ""
	}
	if printer.Address == "http://127.0.0.1:5000" {
		if local {
			return "/admin/camera"
		}
		return ""
	}
	address, err := url.Parse(printer.Address)
	if err != nil || address.Scheme != "https" || address.Port() != usbpair.Port || !lanpair.Private(net.ParseIP(address.Hostname())) {
		return ""
	}
	settings := url.URL{Scheme: "https", Host: net.JoinHostPort(address.Hostname(), defaultAdminPort), Path: "/admin/camera"}
	return settings.String()
}

func (a *app) addStatusDetails(id string, result any) {
	a.addFailureStatus(id, result)
	status, ok := result.(bridge.Object)
	if !ok {
		return
	}
	for _, printer := range a.hub.List() {
		if printer.ID == id {
			if address := cameraSettingsLink(printer, pictureSocketAvailable()); address != "" {
				status["camera_settings"] = address
			}
			return
		}
	}
}

func requestPicture(ctx context.Context, action string, values pictureValues) (pictureStatus, error) {
	var status pictureStatus
	dialer := net.Dialer{Timeout: time.Second}
	conn, err := dialer.DialContext(ctx, "unix", cameraControlSocket)
	if err != nil {
		return status, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	request := struct {
		Action string        `json:"action"`
		Values pictureValues `json:"values"`
	}{action, values}
	if err = json.NewEncoder(conn).Encode(request); err != nil {
		return status, err
	}
	if err = json.NewDecoder(io.LimitReader(conn, 2048)).Decode(&status); err == nil && status.Error != "" {
		err = errors.New("Kameraet kunne ikke lagre bildeinnstillingene")
	}
	return status, err
}

type pictureSlider struct {
	Name, Title string
	Min, Max    int
	Value       *int
}

func pictureSliders(values *pictureValues) []pictureSlider {
	return []pictureSlider{
		{"brightness", "Lysstyrke", -30, 30, &values.Brightness},
		{"contrast", "Kontrast", 50, 150, &values.Contrast},
		{"saturation", "Fargemetning", 0, 180, &values.Saturation},
		{"gamma", "Gamma", 50, 250, &values.Gamma},
	}
}

func (a *app) cameraSettings(w http.ResponseWriter, r *http.Request) {
	key, session := a.adminSession(r)
	if key == "" {
		pending := a.setupPending()
		a.renderAdmin(w, r, adminData{Login: !pending, Setup: pending, CameraLogin: true}, http.StatusOK)
		return
	}
	if r.Method == http.MethodPost {
		if !adminForm(w, r) {
			return
		}
		if subtle.ConstantTimeCompare([]byte(session.CSRF), []byte(r.PostForm.Get("csrf"))) != 1 {
			http.Error(w, "Ugyldig skjemaøkt", http.StatusForbidden)
			return
		}
	}
	status, err := requestPicture(r.Context(), "get", pictureValues{})
	if err != nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = adminPage.ExecuteTemplate(w, "camera-settings.html", cameraSettingsPage{Error: "Kamerainnstillingene er tilgjengelige på enheten som kjører et støttet CSI-kamera."})
		return
	}
	if r.Method == http.MethodPost {
		values := status.Values
		if r.PostForm.Get("action") == "reset" {
			values = pictureValues{Contrast: 100, Saturation: 100, Gamma: 150, Exposure: true, WhiteBalance: true}
		} else {
			for _, slider := range pictureSliders(&values) {
				value, err := strconv.Atoi(r.PostForm.Get(slider.Name))
				if err != nil || value < slider.Min || value > slider.Max {
					http.Error(w, "Bildeinnstillingen er utenfor det tillatte området.", http.StatusBadRequest)
					return
				}
				*slider.Value = value
			}
			if status.SensorControls {
				values.Exposure = r.PostForm.Get("auto_exposure") == "on"
				values.WhiteBalance = r.PostForm.Get("white_balance") == "on"
			}
		}
		if _, err := requestPicture(r.Context(), "save", values); err != nil {
			http.Error(w, "Kameraet kunne ikke lagre bildeinnstillingene.", http.StatusBadGateway)
			return
		}
		http.Redirect(w, r, "/admin/camera?saved=1", http.StatusSeeOther)
		return
	}
	data := cameraSettingsPage{CSRF: session.CSRF, Saved: r.URL.Query().Get("saved") == "1",
		SensorControls: status.SensorControls, Values: status.Values, Sliders: pictureSliders(&status.Values)}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := adminPage.ExecuteTemplate(w, "camera-settings.html", data); err != nil {
		http.Error(w, "Kunne ikke vise kamerainnstillingene.", http.StatusInternalServerError)
	}
}

type cameraSettingsPage struct {
	CSRF, Error           string
	Saved, SensorControls bool
	Values                pictureValues
	Sliders               []pictureSlider
}

func (a *app) cameraSettingsPreview(w http.ResponseWriter, r *http.Request) {
	if key, _ := a.adminSession(r); key == "" {
		fail(w, http.StatusUnauthorized, "Logg inn på nytt.")
		return
	}
	client := http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, "http://"+usbvideo.Address+"/snapshot", nil)
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "Kunne ikke hente kamerabildet.")
		return
	}
	response, err := client.Do(req)
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "Kunne ikke hente kamerabildet.")
		return
	}
	defer response.Body.Close()
	const maxImage = 4 << 20
	jpeg, err := io.ReadAll(io.LimitReader(response.Body, maxImage+1))
	if response.StatusCode != http.StatusOK || err != nil || len(jpeg) < 4 || len(jpeg) > maxImage ||
		jpeg[0] != 0xff || jpeg[1] != 0xd8 || jpeg[len(jpeg)-2] != 0xff || jpeg[len(jpeg)-1] != 0xd9 {
		fail(w, http.StatusServiceUnavailable, "Kunne ikke hente kamerabildet.")
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Write(jpeg)
}
