package bridge

import (
	"errors"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

// PrinterProfile describes the build volume. Drivers continue to use the
// printer's own settings and limits for movement, heating and jobs.
type PrinterProfile struct {
	Model      string  `json:"model,omitempty"`
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	Z          float64 `json:"z"`
	Shape      string  `json:"shape"`
	Origin     string  `json:"origin"`
	OriginX    float64 `json:"origin_x,omitempty"`
	OriginY    float64 `json:"origin_y,omitempty"`
	Kinematics string  `json:"kinematics,omitempty"`
	Extruders  int     `json:"extruders"`
	Nozzle     float64 `json:"nozzle"`
	HeatedBed  bool    `json:"heated_bed"`
	Chamber    bool    `json:"heated_chamber"`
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
	return nil
}

func validProfileModel(model string) bool {
	return utf8.RuneCountInString(model) <= 100 && !strings.ContainsFunc(model, unicode.IsControl)
}

// UpdateProfile checks the live print state under the same lock as printer
// commands before replacing the saved profile of this printer.
func (h *Hub) UpdateProfile(id string, profile *PrinterProfile) (Device, error) {
	if profile != nil {
		next := *profile
		next.Model = strings.TrimSpace(next.Model)
		if err := validateProfile(next); err != nil {
			return Device{}, err
		}
		profile = &next
	}
	current, err := h.get(id)
	if err != nil {
		return Device{}, err
	}
	current.Lock()
	d := current.Device
	if (d.Profile == nil && profile == nil) || (d.Profile != nil && profile != nil && *d.Profile == *profile) {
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
