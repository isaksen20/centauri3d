package bridge

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// PauseForFailure rechecks the job under the same lock as other printer commands.
func (h *Hub) PauseForFailure(id string, sampled Object) error {
	p, err := h.get(id)
	if err != nil {
		return err
	}
	p.Lock()
	defer p.unlockPrinter()
	current, err := p.snapshot()
	if err != nil {
		return err
	}
	if !SamePrint(sampled, current) || !trackedPrint(current) {
		return errors.New("Utskriften har endret seg")
	}
	return p.applyAction("pause", current, Object{})
}

func trackedPrint(status Object) bool {
	return status["state"] == "printing" && str(status["filename"]) != "" && str(status["job_outcome"]) == ""
}

func SamePrint(previous, current Object) bool {
	if !trackedPrint(previous) || str(previous["filename"]) != str(current["filename"]) {
		return false
	}
	if str(previous["job_id"]) != str(current["job_id"]) {
		return false
	}
	return num(current["elapsed"])+2 >= num(previous["elapsed"]) && num(current["progress"])+0.5 >= num(previous["progress"])
}

func (p *Printer) action(a Object) error {
	command := str(a["command"])
	if command == "emergency" && p.Kind == "moonraker" {
		_, err := p.json("POST", "/printer/emergency_stop", nil)
		return err
	}
	s, err := p.snapshot()
	if err != nil {
		return err
	}
	return p.applyAction(command, s, a)
}

func (p *Printer) applyAction(command string, s, a Object) error {
	if p.Kind == "reprap" {
		return errors.New("RepRapFirmware støtter foreløpig bare overvåking i Centauri3D")
	}
	state := str(s["state"])
	caps := obj(s["caps"])
	job := command == "start" || command == "pause" || command == "resume" || command == "cancel"
	if job && caps["printControl"] != true {
		return errors.New("Skriveren tilbyr ikke denne jobbstyringen")
	}
	switch command {
	case "start", "delete", "move", "home":
		if state != "idle" {
			return errors.New("Skriveren må være ledig")
		}
	case "pause":
		if state != "printing" {
			return errors.New("Ingen aktiv utskrift å sette på pause")
		}
	case "resume":
		if state != "paused" {
			return errors.New("Utskriften er ikke satt på pause")
		}
	case "cancel":
		if state != "printing" && state != "paused" && state != "busy" {
			return errors.New("Ingen aktiv utskrift å avbryte")
		}
	}
	file := str(a["file"])
	if command == "start" || command == "delete" {
		if !validFile(file) {
			return errors.New("Ugyldig filnavn")
		}
		list, err := p.files()
		if err != nil {
			return err
		}
		found := false
		for _, f := range list {
			if f["name"] == file {
				found = true
				break
			}
		}
		if !found {
			return errors.New("Filen finnes ikke på skriveren")
		}
	}
	switch p.Kind {
	case "cc1":
		return p.ccAction(command, file, s, a)
	case "moonraker", "octoprint", "marlin":
		return p.httpAction(command, file, s, a)
	}
	return errors.New("Ukjent handling")
}
func (p *Printer) ccAction(command, file string, s, a Object) error {
	cmd := map[string]int{"start": 128, "pause": 129, "cancel": 130, "resume": 131, "delete": 259, "fan": 403, "speed": 403, "light": 403, "temperature": 403, "move": 401, "home": 402}[command]
	if cmd == 0 {
		return errors.New("Handlingen er utilgjengelig på CC1")
	}
	var args Object
	switch command {
	case "fan":
		fans := obj(s["fans"])
		fan := str(a["fan"])
		if obj(s["caps"])["fan"] != true || !whole(a["value"], 0, 100) ||
			(fan != "ModelFan" && fan != "BoxFan" && fan != "AuxiliaryFan") {
			return errors.New("Ugyldig vifte eller verdi")
		}
		speeds := Object{}
		for _, name := range []string{"ModelFan", "BoxFan", "AuxiliaryFan"} {
			if !whole(fans[name], 0, 100) {
				return errors.New("Skriveren oppga ikke alle vifteverdiene")
			}
			speeds[name] = fans[name]
		}
		speeds[fan] = a["value"]
		args = Object{"TargetFanSpeed": speeds}
	case "speed":
		if obj(s["caps"])["speed"] != true || s["state"] != "printing" {
			return errors.New("Utskriftshastighet kan endres under utskrift")
		}
		switch num(a["value"]) {
		case 50, 100, 130, 160:
			args = Object{"PrintSpeedPct": a["value"]}
		default:
			return errors.New("CC1 støtter 50, 100, 130 og 160 prosent")
		}
	case "light":
		reported := obj(s["light"])
		on, ok := a["on"].(bool)
		if !ok || obj(s["caps"])["light"] != true {
			return errors.New("Lyset er utilgjengelig")
		}
		light := Object{"SecondLight": on}
		if rgb := arr(reported["RgbLight"]); len(rgb) == 3 {
			light["RgbLight"] = rgb
		}
		args = Object{"LightStatus": light}
	case "temperature":
		heater := str(a["heater"])
		fields := map[string]string{"extruder": "TempTargetNozzle", "heater_bed": "TempTargetHotbed"}
		limits := map[string]float64{"extruder": 320, "heater_bed": 110}
		if fields[heater] == "" || obj(s["heaters"])[heater] == nil || !whole(a["value"], 0, limits[heater]) {
			return errors.New("Ugyldig temperatur eller varmer")
		}
		args = Object{fields[heater]: a["value"]}
	case "move", "home":
		axis := strings.ToLower(str(a["axis"]))
		if axis == "" && command == "home" {
			axis = "xyz"
		}
		axes := obj(s["motion_axes"])
		if !axisAvailable(axis, axes) || (command == "move" && axis == "xyz") {
			return errors.New("Aksen er utilgjengelig")
		}
		args = Object{"Axis": strings.ToUpper(axis)}
		if command == "move" {
			step := num(a["value"])
			if !jogStep(step) {
				return errors.New("Velg et steg på 0,1, 0,5, 1, 10 eller 100 mm")
			}
			args["Step"] = step
		}
	case "delete":
		args = Object{"FileList": []string{"/local/" + file}, "FolderList": []string{}}
	case "start":
		mappings := []Object{}
		values := arr(a["slots"])
		if obj(s["caps"])["canvas"] == true {
			colors, err := p.ccFileColors(file)
			if err != nil {
				return err
			}
			if len(values) != len(colors) {
				return errors.New("Velg ett CANVAS-spor for hver farge i filen")
			}
		}
		if len(values) > 0 {
			if len(values) > 32 {
				return errors.New("For mange filamentvalg")
			}
			feed, err := p.canvas()
			if err != nil {
				return err
			}
			available := map[[2]int]bool{}
			for _, raw := range arr(feed["canvas_list"]) {
				unit := obj(raw)
				if !flag(unit["connected"]) {
					continue
				}
				for _, tray := range arr(unit["tray_list"]) {
					t := obj(tray)
					if num(t["status"]) > 0 && numeric(t["tray_id"]) {
						available[[2]int{int(num(unit["canvas_id"])), int(num(t["tray_id"]))}] = true
					}
				}
			}
			for i, raw := range values {
				pair := arr(raw)
				if len(pair) != 2 || !whole(pair[0], 0, 255) || !whole(pair[1], 0, 255) || !available[[2]int{int(num(pair[0])), int(num(pair[1]))}] {
					return errors.New("Et valgt CANVAS-spor er tomt eller utilgjengelig")
				}
				mappings = append(mappings, Object{"t": i, "canvas_id": pair[0], "tray_id": pair[1]})
			}
		}
		platform := s["platform"]
		if !whole(platform, 0, 1) {
			return errors.New("CC1 rapporterte ingen støttet plateside")
		}
		if whole(a["platform"], 0, 1) {
			platform = a["platform"]
		}
		calibration, timelapse := 0, 0
		if flag(a["calibrate"]) {
			calibration = 1
		}
		if flag(a["timelapse"]) {
			timelapse = 1
		}
		args = Object{"Filename": "/local/" + file, "StartLayer": 0, "Calibration_switch": calibration, "PrintPlatformType": platform, "Tlp_Switch": timelapse, "slot_map": mappings}
	}
	reply, err := p.sdcpCall(cmd, args, "")
	if cmd == 401 {
		if rejected, ok := err.(*sdcpAckError); ok && rejected.code == 3 {
			return errors.New("Kjør Home for denne aksen før du flytter den")
		}
	}
	if err == nil && len(arr(reply["ErrData"])) > 0 {
		return errors.New("CC1 kunne ikke slette filen")
	}
	return err
}

var heaterName = regexp.MustCompile(`^(heater_generic )?[a-zA-Z0-9_-]+$`)

func heaterLimit(heater string) float64 {
	if strings.Contains(heater, "bed") {
		return 120
	}
	if strings.Contains(heater, "chamber") {
		return 80
	}
	return 300
}

func axisAvailable(axis string, axes Object) bool {
	switch axis {
	case "x", "y", "z":
		return axes == nil || axes[axis] == true
	case "xyz":
		return axes == nil || (axes["x"] == true && axes["y"] == true && axes["z"] == true)
	default:
		return false
	}
}
func jogStep(value float64) bool {
	switch math.Abs(value) {
	case 0.1, 0.5, 1, 10, 100:
		return true
	default:
		return false
	}
}

func whole(v any, low, high float64) bool {
	f := num(v)
	return numeric(v) && f >= low && f <= high && math.Trunc(f) == f
}
func escapeFile(file string) string {
	parts := strings.Split(file, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}
func (p *Printer) httpAction(command, file string, s, a Object) error {
	moon := p.Kind == "moonraker"
	caps := obj(s["caps"])
	var endpoint string
	var args Object
	method := "POST"
	switch command {
	case "start", "delete", "pause", "resume", "cancel":
		if moon {
			endpoint = "/printer/print/" + command
			if command == "start" {
				args = Object{"filename": file}
			}
			if command == "delete" {
				method = "DELETE"
				endpoint = "/server/files/gcodes/" + escapeFile(file)
			}
		} else {
			endpoint = "/api/job"
			switch command {
			case "start":
				endpoint = "/api/files/local/" + escapeFile(file)
				args = Object{"command": "select", "print": true}
			case "delete":
				method = "DELETE"
				endpoint = "/api/files/local/" + escapeFile(file)
			case "cancel":
				args = Object{"command": "cancel"}
			default:
				args = Object{"command": "pause", "action": command}
			}
		}
	case "home", "move":
		if caps["motion"] != true {
			return errors.New("Bevegelse er utilgjengelig")
		}
		endpoint = "/api/printer/printhead"
		if command == "home" {
			axis := strings.ToLower(str(a["axis"]))
			if axis == "" {
				axis = "xyz"
			}
			if !axisAvailable(axis, nil) {
				return errors.New("Ugyldig akse")
			}
			selected := strings.Split(axis, "")
			args = Object{"command": "home", "axes": selected}
			if moon {
				endpoint = "/printer/gcode/script"
				script := "G28"
				if axis != "xyz" {
					script += " " + strings.ToUpper(axis)
				}
				args = Object{"script": script}
			}
		} else {
			axis := str(a["axis"])
			value := num(a["value"])
			if (axis != "x" && axis != "y" && axis != "z") || !jogStep(value) {
				return errors.New("Ugyldig bevegelse")
			}
			args = Object{"command": "jog", "absolute": false, axis: value, "speed": 600}
			if moon {
				if !strings.Contains(str(s["homed"]), axis) {
					return errors.New("Kjør home før aksen flyttes")
				}
				script := fmt.Sprintf("SAVE_GCODE_STATE NAME=centauri3d_jog\nG91\nG1 %s%.2f F600\nRESTORE_GCODE_STATE NAME=centauri3d_jog", strings.ToUpper(axis), value)
				endpoint = "/printer/gcode/script"
				args = Object{"script": script}
			}
		}
	case "temperature":
		heater := str(a["heater"])
		if obj(s["heaters"])[heater] == nil {
			return errors.New("Varmeren er utilgjengelig")
		}
		maxTemp := heaterLimit(heater)
		if !whole(a["value"], 0, maxTemp) {
			return errors.New("Temperaturen er utenfor tillatt område")
		}
		value := num(a["value"])
		if moon {
			if !heaterName.MatchString(heater) {
				return errors.New("Denne varmeren kan ikke styres")
			}
			endpoint = "/printer/gcode/script"
			args = Object{"script": fmt.Sprintf("SET_HEATER_TEMPERATURE HEATER=%s TARGET=%.0f", strings.ReplaceAll(heater, "heater_generic ", ""), value)}
		} else {
			switch heater {
			case "chamber", "bed":
				endpoint = "/api/printer/" + heater
				args = Object{"command": "target", "target": value}
			default:
				if !strings.HasPrefix(heater, "tool") {
					return errors.New("Denne varmeren kan ikke styres")
				}
				endpoint = "/api/printer/tool"
				args = Object{"command": "target", "targets": Object{heater: value}}
			}
		}
	case "fan", "speed":
		hi, lo := 100.0, 0.0
		if command == "speed" {
			hi = 200
			lo = 25
		}
		if !moon || caps[command] != true || !whole(a["value"], lo, hi) {
			return errors.New("Verdien eller funksjonen er utilgjengelig")
		}
		value := num(a["value"])
		script := "M220 S" + strconv.Itoa(int(value))
		if command == "fan" {
			script = "M106 S" + strconv.Itoa(int(math.Round(value*255/100)))
		}
		endpoint = "/printer/gcode/script"
		args = Object{"script": script}
	default:
		return errors.New("Ukjent handling")
	}
	_, err := p.json(method, endpoint, args)
	return err
}
