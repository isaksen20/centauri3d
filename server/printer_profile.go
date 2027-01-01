package main

import (
	"crypto/subtle"
	"log"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"centauri3d/bridge"
)

func profileSetupLocation(id, view string) string {
	return "/admin/printer-profile?" + url.Values{"id": {id}, "setup": {controlView(view)}}.Encode()
}

var printerLimitFields = [...]string{"x_min", "x_max", "y_min", "y_max", "z_min", "z_max", "nozzle_max", "bed_max", "chamber_max"}

func (a *app) printerProfile(w http.ResponseWriter, r *http.Request) {
	key, session := a.adminSession(r)
	if key == "" {
		http.Redirect(w, r, "/admin#printers", http.StatusSeeOther)
		return
	}
	var printer *bridge.Device
	for _, candidate := range a.hub.List() {
		if candidate.ID == r.URL.Query().Get("id") {
			printer = &candidate
			break
		}
	}
	if printer == nil {
		http.NotFound(w, r)
		return
	}
	setup := r.URL.Query().Get("setup")
	destination := "/admin#printers"
	if setup != "" {
		destination = controlLocation(setup)
	}
	data := struct {
		Printer                  *bridge.Device
		CSRF, Error, Destination string
		Values                   url.Values
		Saved, Setup             bool
	}{Printer: printer, CSRF: session.CSRF, Values: profileValues(printer.Profile), Destination: destination, Setup: setup != "",
		Saved: r.Method == http.MethodGet && r.URL.Query().Get("saved") == "1"}
	if r.Method == http.MethodPost {
		if !adminForm(w, r) {
			return
		}
		if subtle.ConstantTimeCompare([]byte(session.CSRF), []byte(r.PostForm.Get("csrf"))) != 1 {
			http.Error(w, "Ugyldig skjemaøkt", http.StatusForbidden)
			return
		}
		if !a.maintenanceRequest(w) {
			return
		}
		defer a.maintenance.leave()
		profile := profileFromForm(r.PostForm)
		if r.PostForm.Get("action") == "remove" {
			profile = nil
		} else {
			data.Values = r.PostForm
		}
		if _, err := a.hub.UpdateProfile(printer.ID, profile); err != nil {
			data.Error = err.Error()
		} else {
			if !data.Setup {
				destination = "/admin/printer-profile?" + url.Values{"id": {printer.ID}, "saved": {"1"}}.Encode()
			}
			http.Redirect(w, r, destination, http.StatusSeeOther)
			return
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if data.Error != "" {
		w.WriteHeader(http.StatusUnprocessableEntity)
	}
	if err := adminPage.ExecuteTemplate(w, "printer-profile.html", data); err != nil {
		log.Printf("Kunne ikke vise skriverprofil: %v", err)
	}
}

func (a *app) suggestPrinterProfile(w http.ResponseWriter, r *http.Request) {
	if !a.controlMutation(w, r) {
		return
	}
	result, err := a.hub.Call("printer_profile_suggest", r.URL.Query().Get("id"), nil)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	jsonReply(w, http.StatusOK, result)
}

func profileFromForm(values url.Values) *bridge.PrinterProfile {
	read := func(key string) float64 {
		raw := strings.TrimSpace(values.Get(key))
		if raw == "" {
			return 0
		}
		value, err := strconv.ParseFloat(strings.ReplaceAll(raw, ",", "."), 64)
		if err != nil {
			return math.NaN()
		}
		return value
	}
	extruders, _ := strconv.Atoi(values.Get("extruders"))
	limits := map[string]float64{}
	for _, key := range printerLimitFields {
		field := "limit_" + key
		if strings.TrimSpace(values.Get(field)) != "" {
			limits[key] = read(field)
		}
	}
	return &bridge.PrinterProfile{Model: values.Get("model"), X: read("x"), Y: read("y"), Z: read("z"),
		Shape: values.Get("shape"), Origin: values.Get("origin"), Kinematics: values.Get("kinematics"),
		OriginX: read("origin_x"), OriginY: read("origin_y"),
		Extruders: extruders, Nozzle: read("nozzle"), HeatedBed: values.Get("heated_bed") == "on",
		Chamber: values.Get("heated_chamber") == "on", Limits: limits}
}

func profileValues(p *bridge.PrinterProfile) url.Values {
	v := make(url.Values)
	if p == nil {
		return v
	}
	for key, value := range map[string]float64{"x": p.X, "y": p.Y, "z": p.Z, "nozzle": p.Nozzle} {
		v.Set(key, strconv.FormatFloat(value, 'f', -1, 64))
	}
	for key, value := range map[string]float64{"origin_x": p.OriginX, "origin_y": p.OriginY} {
		if value != 0 {
			v.Set(key, strconv.FormatFloat(value, 'f', -1, 64))
		}
	}
	for _, key := range printerLimitFields {
		if value, ok := p.Limits[key]; ok {
			v.Set("limit_"+key, strconv.FormatFloat(value, 'f', -1, 64))
		}
	}
	v.Set("extruders", strconv.Itoa(p.Extruders))
	v.Set("model", p.Model)
	v.Set("shape", p.Shape)
	v.Set("origin", p.Origin)
	v.Set("kinematics", p.Kinematics)
	if p.HeatedBed {
		v.Set("heated_bed", "on")
	}
	if p.Chamber {
		v.Set("heated_chamber", "on")
	}
	return v
}
