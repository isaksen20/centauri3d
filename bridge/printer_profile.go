package bridge

import (
	"errors"
	"maps"
	"math"
	"reflect"
	"strings"
	"unicode"
	"unicode/utf8"
)

// PrinterProfile describes the build volume. Drivers continue to use the
// printer's own settings and limits for movement, heating and jobs.
type PrinterProfile struct {
	Model      string             `json:"model,omitempty"`
	X          float64            `json:"x"`
	Y          float64            `json:"y"`
	Z          float64            `json:"z"`
	Shape      string             `json:"shape"`
	Origin     string             `json:"origin"`
	OriginX    float64            `json:"origin_x,omitempty"`
	OriginY    float64            `json:"origin_y,omitempty"`
	Kinematics string             `json:"kinematics,omitempty"`
	Extruders  int                `json:"extruders"`
	Nozzle     float64            `json:"nozzle"`
	HeatedBed  bool               `json:"heated_bed"`
	Chamber    bool               `json:"heated_chamber"`
	Limits     map[string]float64 `json:"limits,omitempty"`
}

func validateProfile(profile PrinterProfile) error {
	for _, size := range []float64{profile.X, profile.Y, profile.Z} {
		if math.IsNaN(size) || size < 1 || size > 3000 {
			return errors.New("Byggevolumet må være mellom 1 og 3000 mm på hver akse")
		}
	}
	switch profile.Shape {
	case "rectangle":
	case "circle":
		if profile.X != profile.Y {
			return errors.New("En rund byggeplate må ha samme mål for X og Y")
		}
	default:
		return errors.New("Velg rektangulær eller rund byggeplate")
	}
	if profile.Origin != "corner" && profile.Origin != "center" {
		return errors.New("Velg hjørne eller sentrum som nullpunkt")
	}
	for _, offset := range []float64{profile.OriginX, profile.OriginY} {
		if math.IsNaN(offset) || math.Abs(offset) > 3000 {
			return errors.New("Nullpunktforskyvningen må være mellom −3000 og 3000 mm")
		}
	}
	if profile.Extruders < 1 || profile.Extruders > 16 {
		return errors.New("Velg mellom 1 og 16 ekstrudere")
	}
	if math.IsNaN(profile.Nozzle) || profile.Nozzle < 0.05 || profile.Nozzle > 3 {
		return errors.New("Dysediameteren må være mellom 0,05 og 3 mm")
	}
	switch profile.Kinematics {
	case "", "cartesian", "corexy", "delta", "other":
	default:
		return errors.New("Velg en gyldig kinematikk")
	}
	if !validProfileModel(profile.Model) {
		return errors.New("Modellnavnet kan ha inntil 100 tegn")
	}
	for key, value := range profile.Limits {
		switch key {
		case "x_min", "x_max", "y_min", "y_max", "z_min", "z_max":
			if !(math.Abs(value) <= 10000) {
				return errors.New("Aksegrensene må være mellom −10000 og 10000 mm")
			}
		case "nozzle_max", "bed_max", "chamber_max":
			if !validProfileTemperature(value) {
				return errors.New("Temperaturgrensene må være mellom 1 og 1000 °C")
			}
		default:
			return errors.New("Ukjent grense i skriverprofilen")
		}
	}
	for _, axis := range []string{"x", "y", "z"} {
		minimum, hasMin := profile.Limits[axis+"_min"]
		maximum, hasMax := profile.Limits[axis+"_max"]
		if (hasMin || hasMax) && (!hasMin || !hasMax || maximum <= minimum) {
			return errors.New("Oppgi både minimum og maksimum for hver akse. Maksimum må være større enn minimum")
		}
	}
	return nil
}

func validProfileTemperature(value float64) bool {
	return value >= 1 && value <= 1000
}

func copyPrinterProfile(profile *PrinterProfile) *PrinterProfile {
	if profile == nil {
		return nil
	}
	next := *profile
	if len(profile.Limits) == 0 {
		next.Limits = nil
	} else {
		next.Limits = maps.Clone(profile.Limits)
	}
	return &next
}

func validProfileModel(model string) bool {
	return utf8.RuneCountInString(model) <= 100 && !strings.ContainsFunc(model, unicode.IsControl)
}

// UpdateProfile checks the live print state under the same lock as printer
// commands before replacing the saved profile of this printer.
func (h *Hub) UpdateProfile(id string, profile *PrinterProfile) (Device, error) {
	// Clients built before limits were introduced omit the field. An explicit
	// empty object clears it, while removing the whole profile still removes all fields.
	keepLimits := profile != nil && profile.Limits == nil
	if profile != nil {
		next := copyPrinterProfile(profile)
		next.Model = strings.TrimSpace(next.Model)
		if err := validateProfile(*next); err != nil {
			return Device{}, err
		}
		profile = next
	}
	current, err := h.get(id)
	if err != nil {
		return Device{}, err
	}
	current.Lock()
	d := current.Device
	if keepLimits && d.Profile != nil {
		profile.Limits = maps.Clone(d.Profile.Limits)
	}
	if reflect.DeepEqual(d.Profile, profile) {
		current.unlockPrinter()
		return public(d), nil
	}
	status, err := current.snapshot()
	if err != nil || status["state"] != "idle" {
		current.unlockPrinter()
		return Device{}, errors.New("Skriveren må svare med ledig status før profilen kan endres")
	}
	d.Profile = profile
	err = h.commitReplacement(current, &Printer{Device: d})
	current.unlockPrinter()
	if err != nil {
		return Device{}, err
	}
	current.close()
	return public(d), nil
}
