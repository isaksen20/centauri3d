package main

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"centauri3d/internal/plate"
)

type sliceBed struct {
	Outline [][2]float64 `json:"outline,omitempty"`
	Model   []byte       `json:"model,omitempty"`
}

func (s *slicerState) bed(id, machine string) (sliceBed, error) {
	s.mu.Lock()
	enabled, profiles := s.config.allows(id), s.config.Profiles[id]
	s.mu.Unlock()
	if !enabled {
		return sliceBed{}, errors.New("Sliceren er deaktivert")
	}
	raw, err := resolvedProfile(profiles, "machine", machine)
	if err != nil {
		return sliceBed{}, err
	}
	bed, err := decodeBedOutline(raw)
	if err != nil {
		return sliceBed{}, err
	}
	for depth := 0; machine != "" && depth < 32 && bed.Model == nil; depth++ {
		var parent string
		for _, p := range profiles {
			if p.Type == "machine" && p.Name == machine {
				bed.Model = p.BedModel
				var fields struct{ Inherits string }
				_ = json.Unmarshal(p.Data, &fields)
				parent = fields.Inherits
				break
			}
		}
		machine = parent
	}
	return bed, nil
}

// Orca stores XY pairs as strings in its presets. Geometry exported as coordinate pairs is also accepted.
func decodeBedOutline(profile []byte) (sliceBed, error) {
	var cfg struct {
		Area   json.RawMessage `json:"printable_area"`
		Legacy json.RawMessage `json:"bed_shape"`
	}
	if err := json.Unmarshal(profile, &cfg); err != nil {
		return sliceBed{}, err
	}
	area := cfg.Area
	if len(area) == 0 || string(area) == "null" {
		area = cfg.Legacy
	}
	if len(area) == 0 {
		return sliceBed{}, nil
	}
	var points []json.RawMessage
	if err := json.Unmarshal(area, &points); err != nil {
		return sliceBed{}, err
	}
	if len(points) == 0 {
		return sliceBed{}, nil
	}
	invalid := errors.New("Orca-profilen har ugyldige koordinater for byggeplaten")
	if len(points) < 3 || len(points) > 2000 {
		return sliceBed{}, invalid
	}
	bed := sliceBed{}
	for _, point := range points {
		var xy []float64
		if err := json.Unmarshal(point, &xy); err != nil {
			var text string
			if json.Unmarshal(point, &text) != nil {
				return sliceBed{}, invalid
			}
			x, y, ok := strings.Cut(text, "x")
			a, errX := strconv.ParseFloat(strings.TrimSpace(x), 64)
			b, errY := strconv.ParseFloat(strings.TrimSpace(y), 64)
			if !ok || errX != nil || errY != nil {
				return sliceBed{}, invalid
			}
			xy = []float64{a, b}
		}
		if len(xy) != 2 || math.Abs(xy[0]) > 10000 || math.Abs(xy[1]) > 10000 ||
			math.IsNaN(xy[0]) || math.IsNaN(xy[1]) {
			return sliceBed{}, invalid
		}
		bed.Outline = append(bed.Outline, [2]float64{xy[0], xy[1]})
	}
	return bed, nil
}

func preparePlacement(dir, model string, p plate.Placement, args *[]string) error {
	placed, err := os.Create(filepath.Join(dir, "placed.stl"))
	if err != nil {
		return err
	}
	if err = errors.Join(plate.WritePlaced(model, placed, p), placed.Close()); err != nil {
		return err
	}
	// Orca translates the mesh by these plate coordinates. Rotation is baked into the mesh
	// because assembling explicit placements does not support CLI rotation flags.
	type object struct {
		Path      string    `json:"path"`
		Count     int       `json:"count"`
		Filaments []int     `json:"filaments"`
		X         []float64 `json:"pos_x"`
		Y         []float64 `json:"pos_y"`
	}
	type buildPlate struct {
		Name    string   `json:"plate_name"`
		Arrange bool     `json:"need_arrange"`
		Objects []object `json:"objects"`
	}
	config := struct {
		Plates []buildPlate `json:"plates"`
	}{
		[]buildPlate{{Name: "Centauri3D", Objects: []object{{Path: "/work/placed.stl", Count: 1, Filaments: []int{1}, X: []float64{p.X}, Y: []float64{p.Y}}}}},
	}
	if err := writeJSONFile(filepath.Join(dir, "placement.json"), config); err != nil {
		return err
	}
	*args = append(*args, "--load-assemble-list", "/work/placement.json")
	return nil
}
