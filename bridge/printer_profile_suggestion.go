package bridge

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type profileSuggestion struct {
	Source string `json:"source"`
	Fields Object `json:"fields"`
}

func (p *Printer) suggestProfile() (profileSuggestion, error) {
	var source string
	var fields Object
	switch p.Kind {
	case "cc1":
		attrs, err := p.sdcpCall(1, nil, "Attributes")
		if err != nil {
			return profileSuggestion{}, err
		}
		p.ccAttributes, p.ccAttributesAt = attrs, time.Now()
		name := str(attrs["MachineName"])
		if name == "" {
			name = p.sdcp.identity.Data.MachineName
		}
		source, fields = elegooProfileSuggestion(name)
	case "moonraker":
		response, err := p.json(http.MethodGet, "/printer/objects/query?toolhead=axis_minimum,axis_maximum&configfile=settings", nil)
		if err != nil {
			return profileSuggestion{}, err
		}
		fields = moonProfileSuggestion(obj(obj(response["result"])["status"]))
		source = "moonraker"
	case "octoprint", "marlin":
		response, err := p.json(http.MethodGet, "/api/printerprofiles", nil)
		if err != nil {
			return profileSuggestion{}, err
		}
		fields = octoProfileSuggestion(obj(response["profiles"]))
		source = "octoprint"
	case "reprap":
		axes, err := p.reprapModel("move.axes")
		if err != nil {
			return profileSuggestion{}, err
		}
		fields = reprapProfileSuggestion(arr(axes))
		source = "reprap"
	}
	if len(fields) == 0 {
		return profileSuggestion{}, errors.New("Skriveren ga ingen profilverdier. Fyll inn målene manuelt.")
	}
	return profileSuggestion{Source: source, Fields: fields}, nil
}

func reprapProfileSuggestion(axes []any) Object {
	limits := make(map[string]float64)
	seen := make(map[string]bool)
	for _, raw := range axes {
		axis := obj(raw)
		letter := strings.ToLower(str(axis["letter"]))
		switch letter {
		case "x", "y", "z":
		default:
			continue
		}
		if seen[letter] {
			delete(limits, letter+"_min")
			delete(limits, letter+"_max")
			continue
		}
		seen[letter] = true
		if !numeric(axis["min"]) || !numeric(axis["max"]) {
			continue
		}
		low, high := num(axis["min"]), num(axis["max"])
		if low < high && math.Abs(low) <= 10000 && math.Abs(high) <= 10000 {
			limits[letter+"_min"], limits[letter+"_max"] = low, high
		}
	}
	if len(limits) == 0 {
		return nil
	}
	// Axis travel can extend beyond the build plate.
	return Object{"limits": limits}
}

func elegooProfileSuggestion(name string) (string, Object) {
	fields := Object{}
	addProfileModel(fields, name)
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "centauri carbon", "centauri carbon 1":
		// https://www.elegoo.com/products/centauri-carbon
		// Stock CC1 firmware has reported unrelated legacy XYZsize values.
		addProfileVolume(fields, 256, 256, 256)
		fields["shape"] = "rectangle"
		fields["kinematics"] = "corexy"
		fields["heated_bed"] = true
		return "elegoo_cc1_specs", fields
	default:
		return "cc1", fields
	}
}

func addProfileVolume(fields Object, x, y, z float64) {
	if profileDimension(x) && profileDimension(y) && profileDimension(z) {
		fields["x"], fields["y"], fields["z"] = x, y, z
	}
}

func profileDimension(value float64) bool { return value >= 1 && value <= 3000 }

func addProfileModel(fields Object, model string) {
	model = strings.TrimSpace(model)
	if model != "" && validProfileModel(model) {
		fields["model"] = model
	}
}

func addProfileNozzle(fields Object, nozzle float64) {
	if nozzle >= 0.05 && nozzle <= 3 {
		fields["nozzle"] = nozzle
	}
}

func moonProfileSuggestion(status Object) Object {
	fields := Object{}
	limits := map[string]float64{}
	settings := obj(obj(status["configfile"])["settings"])
	kinematics := str(obj(settings["printer"])["kinematics"])
	switch kinematics {
	case "cartesian", "corexy":
		toolhead := obj(status["toolhead"])
		minimum, maximum := arr(toolhead["axis_minimum"]), arr(toolhead["axis_maximum"])
		if len(minimum) >= 3 && len(maximum) >= 3 {
			size := [3]float64{}
			for i, axis := range []string{"x", "y", "z"} {
				if numeric(minimum[i]) && numeric(maximum[i]) {
					low, high := num(minimum[i]), num(maximum[i])
					size[i] = high - low
					if math.Abs(low) <= 10000 && math.Abs(high) <= 10000 && low < high {
						limits[axis+"_min"], limits[axis+"_max"] = low, high
					}
				}
			}
			addProfileVolume(fields, size[0], size[1], size[2])
		}
		fields["kinematics"] = kinematics
	case "delta":
		fields["kinematics"] = kinematics
	}
	if exists(settings, "heater_bed") {
		fields["heated_bed"] = true
		if maximum := num(obj(settings["heater_bed"])["max_temp"]); validProfileTemperature(maximum) {
			limits["bed_max"] = maximum
		}
	}
	// A single size can describe the profile only if all tool nozzles agree.
	extruders := 0
	nozzle := num(obj(settings["extruder"])["nozzle_diameter"])
	maximum := num(obj(settings["extruder"])["max_temp"])
	sameNozzle := true
	sameTemperature := true
	for name, section := range settings {
		if name != "extruder" {
			suffix, ok := strings.CutPrefix(name, "extruder")
			index, err := strconv.Atoi(suffix)
			if !ok || err != nil || index < 1 || strconv.Itoa(index) != suffix {
				continue
			}
		}
		extruders++
		sameNozzle = sameNozzle && num(obj(section)["nozzle_diameter"]) == nozzle
		sameTemperature = sameTemperature && num(obj(section)["max_temp"]) == maximum
	}
	if extruders > 0 && extruders <= 16 {
		fields["extruders"] = extruders
		if sameNozzle {
			addProfileNozzle(fields, nozzle)
		}
		if sameTemperature && validProfileTemperature(maximum) {
			limits["nozzle_max"] = maximum
		}
	}
	if len(limits) != 0 {
		fields["limits"] = limits
	}
	return fields
}

func octoProfileSuggestion(profiles Object) Object {
	var profile Object
	for _, entry := range profiles {
		candidate := obj(entry)
		if candidate["current"] != true {
			continue
		}
		if profile != nil {
			return nil
		}
		profile = candidate
	}
	if profile == nil || (profile["id"] == "_default" && strings.EqualFold(str(profile["model"]), "Generic RepRap Printer")) {
		return nil
	}
	fields := Object{}
	addProfileModel(fields, str(profile["model"]))
	volume := obj(profile["volume"])
	x, y, z := num(volume["width"]), num(volume["depth"]), num(volume["height"])
	switch str(volume["formFactor"]) {
	case "rectangular":
		fields["shape"] = "rectangle"
	case "circular":
		fields["shape"] = "circle"
		y = x
	}
	addProfileVolume(fields, x, y, z)
	switch str(volume["origin"]) {
	case "lowerleft":
		fields["origin"] = "corner"
	case "center":
		fields["origin"] = "center"
	}
	for from, to := range map[string]string{"heatedBed": "heated_bed", "heatedChamber": "heated_chamber"} {
		if value, ok := profile[from].(bool); ok {
			fields[to] = value
		}
	}
	extruder := obj(profile["extruder"])
	if n := num(extruder["count"]); n >= 1 && n <= 16 && math.Trunc(n) == n {
		fields["extruders"] = int(n)
	}
	addProfileNozzle(fields, num(extruder["nozzleDiameter"]))
	return fields
}
