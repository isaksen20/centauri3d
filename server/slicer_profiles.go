package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"path"
	"sort"
	"strings"
)

const profileLimit = 12 << 20

type slicerProfile struct {
	Name     string          `json:"name"`
	Type     string          `json:"type"`
	Data     json.RawMessage `json:"data,omitempty"`
	BedModel []byte          `json:"bed_model,omitempty"`
}

func readSlicerProfiles(name string, input io.Reader) ([]slicerProfile, error) {
	data, err := io.ReadAll(io.LimitReader(input, profileLimit+1))
	if err != nil || len(data) > profileLimit {
		return nil, errors.New("Profilfilen er for stor eller kunne ikke leses")
	}

	var profiles []slicerProfile
	add := func(raw []byte, fallbackType string) error {
		var p struct{ Name, Type, From string }
		if json.Unmarshal(raw, &p) != nil {
			return errors.New("Ugyldig profil i Orca-eksporten")
		}
		if p.Type == "" && fallbackType != "" {
			// Older Orca exports identify the preset by its archive folder.
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
				return errors.New("Ugyldig profil i Orca-eksporten")
			}
			p.Type = fallbackType
			fields["type"], _ = json.Marshal(p.Type)
			var err error
			raw, err = json.Marshal(fields)
			if err != nil {
				return err
			}
		}
		switch p.Type {
		case "machine", "process", "filament":
		default:
			return nil // Bundle manifests and printer model metadata are separate from presets.
		}
		if p.Name == "" || len(p.Name) > 256 || (p.From != "system" && p.From != "user" && p.From != "User") {
			return errors.New("Orca-profilen mangler navn eller gyldig opphav")
		}
		profiles = append(profiles, slicerProfile{Name: p.Name, Type: p.Type, Data: raw})
		return nil
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".json":
		err = add(data, "")
	case ".zip", ".orca_printer", ".orca_filament", ".orca_filaments":
		var archive *zip.Reader
		archive, err = zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil || len(archive.File) > 1024 {
			return nil, errors.New("Ugyldig eller for stor Orca-profilpakke")
		}
		remaining := int64(profileLimit)
		assets := make(map[string]string)
		entries := make(map[string]*zip.File, len(archive.File))
		machines := make(map[string]int)
		for _, entry := range archive.File {
			if !entry.Mode().IsRegular() {
				continue
			}
			entries[entry.Name] = entry
			if !strings.EqualFold(path.Ext(entry.Name), ".json") {
				continue
			}
			if entry.UncompressedSize64 > uint64(remaining) {
				return nil, errors.New("Orca-profilpakken er for stor etter utpakking")
			}
			reader, openErr := entry.Open()
			if openErr != nil {
				return nil, openErr
			}
			raw, readErr := io.ReadAll(io.LimitReader(reader, remaining+1))
			reader.Close()
			if readErr != nil || int64(len(raw)) > remaining {
				return nil, errors.New("Kunne ikke lese Orca-profilpakken")
			}
			remaining -= int64(len(raw))
			var fallbackType string
			switch strings.ToLower(path.Base(path.Dir(entry.Name))) {
			case "printer", "machine":
				fallbackType = "machine"
			case "process":
				fallbackType = "process"
			case "filament":
				fallbackType = "filament"
			}
			if path.Base(entry.Name) == "bundle_structure.json" {
				var manifest struct {
					Assets map[string]struct {
						Model string `json:"bed_custom_model"`
					} `json:"printer_asset"`
				}
				if json.Unmarshal(raw, &manifest) == nil {
					for preset, asset := range manifest.Assets {
						assets[preset] = asset.Model
					}
				}
				continue
			}
			before := len(profiles)
			if err = add(raw, fallbackType); err != nil {
				return nil, err
			}
			if len(profiles) > before && profiles[before].Type == "machine" {
				machines[entry.Name] = before
			}
		}
		for preset, index := range machines {
			model := assets[preset]
			entry := entries[model]
			if entry == nil || !strings.EqualFold(path.Ext(model), ".stl") {
				continue
			}
			if entry.UncompressedSize64 > uint64(remaining) {
				return nil, errors.New("Orca-profilpakken er for stor etter utpakking")
			}
			reader, err := entry.Open()
			if err != nil {
				return nil, err
			}
			data, err := io.ReadAll(io.LimitReader(reader, remaining+1))
			reader.Close()
			if err != nil || int64(len(data)) > remaining {
				return nil, errors.New("Kunne ikke lese byggeplaten")
			}
			remaining -= int64(len(data))
			profiles[index].BedModel = data
		}
	default:
		return nil, errors.New("Velg en profilfil eksportert fra OrcaSlicer")
	}
	if err != nil {
		return nil, err
	}
	if len(profiles) == 0 {
		return nil, errors.New("Fant ingen skriver-, prosess- eller filamentprofiler i eksporten")
	}
	return profiles, nil
}

func profileKey(kind, name string) string { return kind + "\x00" + name }

func mergeProfiles(previous, incoming []slicerProfile) ([]slicerProfile, error) {
	byName := make(map[string]slicerProfile, len(previous)+len(incoming))
	for _, profile := range incoming {
		key := profileKey(profile.Type, profile.Name)
		if old, exists := byName[key]; exists && (!bytes.Equal(old.Data, profile.Data) || !bytes.Equal(old.BedModel, profile.BedModel)) {
			return nil, errors.New("Eksporten inneholder ulike profiler med samme navn og type")
		}
		byName[key] = profile
	}
	for _, profile := range previous {
		key := profileKey(profile.Type, profile.Name)
		if fresh, exists := byName[key]; !exists {
			byName[key] = profile
		} else if bytes.Equal(fresh.Data, profile.Data) && len(fresh.BedModel) == 0 {
			byName[key] = profile
		}
	}
	next := make([]slicerProfile, 0, len(byName))
	total := 0
	for _, profile := range byName {
		total += len(profile.Data) + len(profile.BedModel)
		next = append(next, profile)
	}
	if total > profileLimit || len(next) > 400 {
		return nil, errors.New("Profillageret har nådd grensen")
	}
	sort.Slice(next, func(i, j int) bool {
		return profileKey(next[i].Type, next[i].Name) < profileKey(next[j].Type, next[j].Name)
	})
	return next, nil
}

func resolvedProfile(profiles []slicerProfile, kind, name string) ([]byte, error) {
	index := make(map[string]slicerProfile, len(profiles))
	for _, profile := range profiles {
		if profile.Type == kind {
			index[profile.Name] = profile
		}
	}
	var resolve func(string, int) (map[string]json.RawMessage, error)
	resolve = func(name string, depth int) (map[string]json.RawMessage, error) {
		p, found := index[name]
		if !found || depth >= 32 {
			return nil, errors.New("Ukjent Orca-profil eller en sirkel i profilarven")
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(p.Data, &fields); err != nil {
			return nil, err
		}
		var parent string
		_ = json.Unmarshal(fields["inherits"], &parent)
		if _, imported := index[parent]; !imported {
			return fields, nil // Orca resolves remaining system inheritance using its own bundled presets.
		}
		merged, err := resolve(parent, depth+1)
		if err != nil {
			return nil, err
		}
		delete(fields, "inherits")
		for key, value := range fields {
			merged[key] = value
		}
		return merged, nil
	}
	data, err := resolve(name, 0)
	if err != nil {
		return nil, err
	}
	return json.Marshal(data)
}
