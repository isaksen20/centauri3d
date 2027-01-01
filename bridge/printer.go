package bridge

import (
	"bytes"
	"context"
	"crypto/md5" // The CC1 upload protocol requires this file checksum.
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/url"
	"os"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

func temp(dst Object, name string, reading, target any) {
	if numeric(reading) {
		dst[name] = Object{"actual": reading, "target": target}
	}
}
func (p *Printer) snapshot() (Object, error) {
	switch p.Kind {
	case "cc1":
		return p.ccStatus()
	case "moonraker":
		return p.moonStatus()
	case "octoprint", "marlin":
		return p.octoStatus()
	case "reprap":
		return p.reprapStatus()
	}
	return nil, errors.New("Ukjent skriver")
}
func (p *Printer) baseStatus() Object {
	return Object{"state": "unknown", "temps": Object{}, "caps": Object{"camera": p.Camera != "", "files": true, "upload": true}}
}
func (p *Printer) ccStatus() (Object, error) {
	s, err := p.sdcpCall(0, nil, "Status")
	if err != nil {
		return nil, err
	}
	firmware := p.sdcp.identity.Data.FirmwareVersion
	if time.Since(p.ccAttributesAt) > 30*time.Second {
		attributes, err := p.sdcpCall(1, nil, "Attributes")
		if err != nil {
			return nil, err
		}
		p.ccAttributes, p.ccAttributesAt = attributes, time.Now()
	}
	m := p.baseStatus()
	m["firmware"] = firmware
	caps := obj(m["caps"])
	caps["camera"] = num(p.ccAttributes["CameraStatus"]) == 1
	caps["canvas"] = flag(s["AmsConnectStatus"])
	caps["history"] = true
	caps["timelapse"] = caps["camera"] == true || has(arr(p.ccAttributes["Capabilities"]), "TIMELAPSE")
	caps["printControl"] = has(arr(p.ccAttributes["Capabilities"]), "PRINT_CONTROL")
	caps["files"] = has(arr(p.ccAttributes["Capabilities"]), "FILE_TRANSFER")
	caps["upload"] = caps["files"]
	t := obj(m["temps"])
	temp(t, "Dyse", s["TempOfNozzle"], s["TempTargetNozzle"])
	temp(t, "Byggeplate", s["TempOfHotbed"], s["TempTargetHotbed"])
	temp(t, "Kammer", s["TempOfBox"], s["TempTargetBox"])
	j := obj(s["PrintInfo"])
	machine := arr(s["CurrentStatus"])
	active := false
	for _, code := range machine {
		if num(code) == 1 && numeric(code) {
			active = true
		}
	}
	if len(machine) == 1 && numeric(machine[0]) && num(machine[0]) == 0 {
		m["state"] = "idle"
	} else if active {
		m["state"] = "printing"
	} else {
		m["state"] = "busy"
	}
	if active {
		switch num(j["Status"]) {
		case 6:
			m["state"] = "paused"
		case 14:
			m["state"] = "error"
		case 5, 7, 12:
			m["state"] = "busy"
		}
	}
	jobID := str(j["TaskId"])
	if jobID != "" {
		m["job_id"] = jobID
	}
	switch num(j["Status"]) {
	case 8:
		m["job_outcome"] = "cancelled"
	case 9:
		m["job_outcome"] = "complete"
	case 14:
		m["job_outcome"] = "error"
	}
	reason := int(num(j["ErrorStatusReason"]))
	number := int(num(j["ErrorNumber"]))
	if reason == 0 && jobID != "" && (m["state"] == "paused" || m["job_outcome"] == "error" || m["job_outcome"] == "cancelled") {
		// CC1 firmware can report the pause cause only in the current task details.
		detail, _ := p.sdcpCall(321, Object{"Id": []string{jobID}}, "")
		for _, raw := range arr(detail["HistoryDetailList"]) {
			task := obj(raw)
			if task["TaskId"] == jobID {
				reason = int(num(task["ErrorStatusReason"]))
				break
			}
		}
	}
	ccPrintWarning(m, reason, number)
	m["filename"] = j["Filename"]
	m["progress"] = j["Progress"]
	m["layer"] = j["CurrentLayer"]
	m["layers"] = j["TotalLayer"]
	m["elapsed"] = j["CurrentTicks"]
	if num(j["TotalTicks"]) > 0 {
		m["remaining"] = max(0, num(j["TotalTicks"])-num(j["CurrentTicks"]))
	}
	fans := obj(s["CurrentFanSpeed"])
	m["fans"] = fans
	caps["fan"] = keysPresent(fans, "ModelFan", "AuxiliaryFan", "BoxFan")
	caps["speed"] = numeric(j["PrintSpeedPct"])
	caps["speed_enabled"] = m["state"] == "printing"
	light := obj(s["LightStatus"])
	caps["light"] = exists(light, "SecondLight")
	motors := obj(p.ccAttributes["DevicesStatus"])
	axes := Object{"x": flag(motors["XMotorStatus"]), "y": flag(motors["YMotorStatus"]), "z": flag(motors["ZMotorStatus"])}
	if len(motors) == 0 && exists(s, "CurrenCoord") {
		axes = Object{"x": true, "y": true, "z": true}
	}
	m["motion_axes"] = axes
	caps["motion"] = axes["x"] == true || axes["y"] == true || axes["z"] == true
	heaters := Object{}
	if numeric(s["TempTargetNozzle"]) {
		heaters["extruder"] = "Dyse"
	}
	if numeric(s["TempTargetHotbed"]) {
		heaters["heater_bed"] = "Byggeplate"
	}
	m["heaters"] = heaters
	m["position"] = s["CurrenCoord"]
	m["speed"] = j["PrintSpeedPct"]
	m["light"] = s["LightStatus"]
	m["platform"] = s["PlatFormType"]
	return m, nil
}

func ccPrintWarning(status Object, reason, number int) {
	switch reason {
	case 0:
		if number != 0 {
			status["warning"] = fmt.Sprintf("Skriverfeil (kode %d)", number)
		}
	case 3:
		status["warning"] = "Tomt for filament"
		status["pause_reason"] = "filament_runout"
	case 6:
		status["warning"] = "Filamentet sitter fast"
	case 7:
		status["warning"] = "Automatisk nivellering mislyktes"
	case 13, 14, 17, 23:
		status["warning"] = "Skriveren fant ikke hjemmeposisjonen"
	case 18:
		status["warning"] = "Utskriften har løsnet fra byggeplaten"
	case 24:
		status["warning"] = "Feil i G-kodefilen"
	case 1, 33, 34:
		status["warning"] = "Temperaturfeil"
	default:
		status["warning"] = fmt.Sprintf("Skriverfeil (årsakskode %d)", reason)
	}
}

func (p *Printer) moonStatus() (Object, error) {
	info, err := p.json("GET", "/server/info", nil)
	if err != nil {
		return nil, err
	}
	server := obj(info["result"])
	if !exists(server, "klippy_state") {
		return nil, errors.New("Adressen svarte ikke som Moonraker")
	}
	m := p.baseStatus()
	m["firmware"] = server["moonraker_version"]
	caps := obj(m["caps"])
	caps["history"] = has(arr(server["components"]), "history")
	if p.Camera == "" && has(arr(server["components"]), "webcam") {
		if p.moonCamera() != "" {
			caps["camera"] = true
		}
	}
	if str(server["klippy_state"]) != "ready" {
		m["state"] = "offline"
		return m, nil
	}
	known, err := p.json("GET", "/printer/objects/list", nil)
	if err != nil {
		return nil, err
	}
	names := arr(obj(known["result"])["objects"])
	q := []string{}
	for _, v := range names {
		name := str(v)
		switch {
		case name == "print_stats", name == "virtual_sdcard", name == "toolhead", name == "gcode_move", name == "fan", name == "heater_bed", name == "extruder",
			strings.HasPrefix(name, "extruder") && regexp.MustCompile(`^extruder[0-9]+$`).MatchString(name),
			strings.HasPrefix(name, "temperature_sensor "), strings.HasPrefix(name, "heater_generic "), strings.HasPrefix(name, "fan_generic "), strings.HasPrefix(name, "filament_switch_sensor "), strings.HasPrefix(name, "filament_motion_sensor "):
			q = append(q, url.QueryEscape(name))
		}
	}
	values, err := p.json("GET", "/printer/objects/query?"+strings.Join(q, "&"), nil)
	if err != nil {
		return nil, err
	}
	status := obj(obj(values["result"])["status"])
	j := obj(status["print_stats"])
	jobState := str(j["state"])
	switch jobState {
	case "standby", "complete", "cancelled":
		m["state"] = "idle"
	case "printing", "paused", "error":
		m["state"] = j["state"]
	}
	if jobState == "complete" || jobState == "cancelled" || jobState == "error" {
		m["job_outcome"] = jobState
	}
	m["filename"] = j["filename"]
	m["warning"] = j["message"]
	m["elapsed"] = j["print_duration"]
	if v := obj(status["virtual_sdcard"])["progress"]; numeric(v) {
		progress := num(v)
		m["progress"] = progress * 100
		if progress > 0 && progress < 1 && num(j["print_duration"]) > 0 {
			m["remaining"] = num(j["print_duration"]) * (1 - progress) / progress
			m["remaining_estimated"] = true
		}
	}
	m["layer"] = obj(j["info"])["current_layer"]
	m["layers"] = obj(j["info"])["total_layer"]
	temps := obj(m["temps"])
	heaters := Object{}
	fans := Object{}
	sensors := Object{}
	filamentMissing := false
	for key, v := range status {
		o := obj(v)
		if exists(o, "temperature") {
			temp(temps, temperatureName(key), o["temperature"], o["target"])
			if exists(o, "target") {
				heaters[key] = temperatureName(key)
			}
		}
		if (key == "fan" || strings.HasPrefix(key, "fan_generic ")) && exists(o, "speed") {
			fans[key] = num(o["speed"]) * 100
		}
		if exists(o, "filament_detected") {
			sensors[key] = o["filament_detected"]
			filamentMissing = filamentMissing || (o["enabled"] == true && o["filament_detected"] == false)
		}
	}
	if m["state"] == "paused" && filamentMissing {
		m["pause_reason"] = "filament_runout"
	}
	m["fans"] = fans
	m["sensors"] = sensors
	m["heaters"] = heaters
	m["position"] = obj(status["toolhead"])["position"]
	m["homed"] = obj(status["toolhead"])["homed_axes"]
	if v := obj(status["gcode_move"])["speed_factor"]; numeric(v) {
		m["speed"] = num(v) * 100
	}
	caps["motion"] = status["toolhead"] != nil
	caps["printControl"] = j != nil
	caps["fan"] = status["fan"] != nil
	caps["speed"] = status["gcode_move"] != nil
	caps["emergency"] = true
	return m, nil
}
func temperatureName(key string) string {
	switch key {
	case "extruder", "tool0":
		return "Dyse"
	case "heater_bed", "bed":
		return "Byggeplate"
	case "chamber":
		return "Kammer"
	}
	return key
}

func (p *Printer) octoStatus() (Object, error) {
	j, err := p.json("GET", "/api/job", nil)
	if err != nil {
		return nil, err
	}
	if !exists(j, "state") {
		return nil, errors.New("Adressen svarte ikke som OctoPrint")
	}
	m := p.baseStatus()
	caps := obj(m["caps"])
	if p.Kind == "marlin" {
		caps["camera"] = p.marlinCameraOnline()
	} else if p.Camera == "" && p.octoCamera() != "" {
		caps["camera"] = true
	}
	switch strings.ToLower(str(j["state"])) {
	case "operational", "ready":
		m["state"] = "idle"
	case "printing", "starting", "finishing":
		m["state"] = "printing"
	case "paused", "pausing":
		m["state"] = "paused"
	case "cancelled", "cancelling":
		m["state"], m["job_outcome"] = "busy", "cancelled"
	case "offline", "closed", "offline after error":
		m["state"] = "offline"
	case "error":
		m["state"], m["job_outcome"] = "error", "error"
	default:
		m["state"] = "busy"
	}
	caps["printControl"] = true
	m["warning"] = j["error"]
	m["filename"] = obj(obj(j["job"])["file"])["name"]
	progress := obj(j["progress"])
	m["progress"] = progress["completion"]
	m["elapsed"] = progress["printTime"]
	m["remaining"] = progress["printTimeLeft"]
	d, err := p.json("GET", "/api/printer", nil)
	if err == nil {
		temps := obj(m["temps"])
		heaters := Object{}
		v := obj(d["temperature"])
		if v == nil {
			v = obj(obj(d["state"])["temperature"])
		}
		for key, value := range v {
			t := obj(value)
			temp(temps, temperatureName(key), t["actual"], t["target"])
			if exists(t, "target") {
				heaters[key] = temperatureName(key)
			}
		}
		m["heaters"] = heaters
		caps["motion"] = true
	}
	return m, nil
}

func (p *Printer) canvas() (Object, error) {
	if p.Kind != "cc1" {
		return nil, errors.New("CANVAS er utilgjengelig")
	}
	s, err := p.ccStatus()
	if err != nil {
		return nil, err
	}
	if obj(s["caps"])["canvas"] != true {
		return nil, errors.New("CANVAS er ikke tilkoblet")
	}
	return p.sdcpCall(324, nil, "")
}

func (p *Printer) ccPrintOptions(file string) (Object, error) {
	colors, err := p.ccFileColors(file)
	if err != nil {
		return nil, err
	}
	feed, err := p.canvas()
	if err != nil {
		return nil, err
	}
	return Object{"colors": colors, "canvas": feed}, nil
}

func (p *Printer) ccFileColors(file string) ([]Object, error) {
	if p.Kind != "cc1" || !validFile(file) {
		return nil, errors.New("Ugyldig G-kodefil for CC1")
	}
	reply, err := p.sdcpCall(260, Object{"Url": "/local/" + file}, "")
	if err != nil {
		return nil, err
	}
	info := obj(reply["FileInfo"])
	if info == nil {
		return nil, errors.New("CC1 returnerte ingen filinformasjon")
	}
	mapping := arr(info["ColorMapping"])
	if len(mapping) > 32 {
		return nil, errors.New("Filen inneholder mer enn 32 filamentvalg")
	}
	colors := make([]Object, 0, len(mapping))
	for i, raw := range mapping {
		entry := obj(raw)
		colors = append(colors, Object{"tool": i, "color": str(entry["color"]), "planned_slot": entry["tray_id"], "planned_unit": entry["ams_id"]})
	}
	return colors, nil
}
func (p *Printer) history() ([]Object, error) {
	out := []Object{}
	if p.Kind == "moonraker" {
		m, err := p.json("GET", "/server/history/list?limit=30&order=desc", nil)
		if err != nil {
			return nil, err
		}
		for _, v := range arr(obj(m["result"])["jobs"]) {
			j := obj(v)
			out = append(out, Object{"name": j["filename"], "state": j["status"], "time": j["end_time"], "duration": j["total_duration"]})
		}
		return out, nil
	}
	if p.Kind == "cc1" {
		m, err := p.sdcpCall(320, nil, "")
		if err != nil {
			return nil, err
		}
		ids := arr(m["HistoryData"])
		if len(ids) == 0 {
			return out, nil
		}
		ids = ids[:min(30, len(ids))]
		m, err = p.sdcpCall(321, Object{"Id": ids}, "")
		if err != nil {
			return nil, err
		}
		for _, v := range arr(m["HistoryDetailList"]) {
			j := obj(v)
			entry := Object{"id": j["TaskId"], "name": j["TaskName"], "state": map[int]string{1: "complete", 2: "error", 3: "cancelled"}[int(num(j["TaskStatus"]))], "time": j["EndTime"], "duration": max(0, num(j["EndTime"])-num(j["BeginTime"]))}
			ccPrintWarning(entry, int(num(j["ErrorStatusReason"])), 0)
			out = append(out, entry)
		}
		return out, nil
	}
	return nil, errors.New("Historikk er utilgjengelig")
}

func (p *Printer) files() ([]Object, error) {
	out := []Object{}
	switch p.Kind {
	case "cc1":
		m, err := p.sdcpCall(258, Object{"Url": "/local"}, "")
		if err != nil {
			return nil, err
		}
		for _, f := range arr(m["FileList"]) {
			v := obj(f)
			name := strings.TrimPrefix(str(v["name"]), "/local/")
			if validFile(name) {
				out = append(out, Object{"name": name, "size": v["FileSize"], "layers": v["TotalLayers"]})
			}
		}
	case "moonraker":
		m, err := p.json("GET", "/server/files/list?root=gcodes", nil)
		if err != nil {
			return nil, err
		}
		for _, f := range arr(m["result"]) {
			v := obj(f)
			name := str(v["path"])
			if validFile(name) {
				out = append(out, Object{"name": name, "size": v["size"]})
			}
		}
	case "octoprint", "marlin":
		m, err := p.json("GET", "/api/files/local?recursive=true", nil)
		if err != nil {
			return nil, err
		}
		files := arr(m["files"])
		for len(files) > 0 {
			v := obj(files[len(files)-1])
			files = files[:len(files)-1]
			files = append(files, arr(v["children"])...)
			name := str(v["path"])
			if validFile(name) {
				out = append(out, Object{"name": name, "size": v["size"]})
			}
		}
	case "reprap":
		var err error
		out, err = p.reprapFiles()
		if err != nil {
			return nil, err
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(str(out[i]["name"])) < strings.ToLower(str(out[j]["name"]))
	})
	return out, nil
}

func (p *Printer) upload(ctx context.Context, name string, f *os.File, size int64, requireIdle, reuse bool) error {
	if p.Kind == "cc1" || requireIdle {
		status, err := p.snapshot()
		if err != nil {
			return err
		}
		if status["state"] != "idle" {
			if p.Kind == "cc1" {
				return errors.New("Vent til CC1 er ledig før du overfører en fil")
			}
			return errors.New("Skriveren må være ledig")
		}
	}
	if p.Kind == "cc1" && !strings.EqualFold(path.Ext(name), ".gcode") {
		return errors.New("CC1 bruker .gcode-filer")
	}
	// Only slicer results have a filename unique to this job and plate.
	reusableSize := int64(0)
	if reuse {
		reusableSize = size
	}
	saved, err := p.uploadTarget(name, reusableSize)
	p.releaseSDCP()
	if err != nil || saved {
		return err
	}
	if p.Kind == "cc1" {
		h := md5.New()
		if _, err := io.Copy(h, f); err != nil {
			return err
		}
		checksum := hex.EncodeToString(h.Sum(nil))
		if _, err := f.Seek(0, 0); err != nil {
			return err
		}
		uuid := randomHex(16)
		for offset := int64(0); offset < size; {
			count := min(1<<20, size-offset)
			buf := &bytes.Buffer{}
			form := multipart.NewWriter(buf)
			for k, v := range map[string]string{"S-File-MD5": checksum, "Check": "1", "Offset": strconv.FormatInt(offset, 10), "Uuid": uuid, "TotalSize": strconv.FormatInt(size, 10)} {
				form.WriteField(k, v)
			}
			part, err := form.CreateFormFile("File", name)
			if err != nil {
				return err
			}
			if _, err = io.CopyN(part, f, count); err != nil {
				return err
			}
			form.Close()
			res, err := p.requestContext(ctx, lanHTTP, "POST", "/uploadFile/upload", form.FormDataContentType(), buf)
			if err != nil {
				return err
			}
			var reply Object
			err = json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&reply)
			res.Body.Close()
			if err != nil || reply["code"] != "000000" {
				return fmt.Errorf("CC1 avviste opplastingen (kode %v)", reply["code"])
			}
			offset += count
		}
		time.Sleep(time.Second)
		return nil
	}
	endpoint := "/server/files/upload"
	fields := map[string]string{"root": "gcodes"}
	if p.Kind == "octoprint" || p.Kind == "marlin" {
		endpoint = "/api/files/local"
		fields = map[string]string{"print": "false", "select": "false"}
	}
	// Buffer the multipart framing only. The G-code stays on disk.
	framing := &bytes.Buffer{}
	form := multipart.NewWriter(framing)
	for k, v := range fields {
		form.WriteField(k, v)
	}
	if _, err := form.CreateFormFile("file", name); err != nil {
		return err
	}
	prefix := append([]byte(nil), framing.Bytes()...)
	framing.Reset()
	form.Close()
	return p.uploadHTTP(ctx, endpoint, form.FormDataContentType(), prefix, f, framing.Bytes(), size)
}
func (p *Printer) uploadTarget(name string, reusableSize int64) (bool, error) {
	files, err := p.files()
	if err != nil {
		return false, err
	}
	for _, f := range files {
		filename := str(f["name"])
		if !strings.EqualFold(filename, name) {
			continue
		}
		if reusableSize > 0 && filename == name {
			size := int64(num(f["size"]))
			if text, ok := f["size"].(string); ok {
				size, _ = strconv.ParseInt(text, 10, 64)
			}
			if size == reusableSize {
				return true, nil
			}
		}
		return false, errors.New("En fil med dette navnet finnes allerede på skriveren")
	}
	return false, nil
}

func (p *Printer) uploadHTTP(ctx context.Context, endpoint, t string, prefix []byte, f *os.File, suffix []byte, size int64) error {
	stream := io.MultiReader(bytes.NewReader(prefix), f, bytes.NewReader(suffix))
	res, err := p.requestSized(ctx, uploadHTTP, "POST", endpoint, t, stream, size+int64(len(prefix)+len(suffix)))
	if err != nil {
		return err
	}
	return res.Body.Close()
}
