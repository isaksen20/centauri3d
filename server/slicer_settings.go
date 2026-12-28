package main

import (
	"errors"
	"strconv"
)

type printOverrides struct {
	Support *bool  `json:"support"`
	Brim    *bool  `json:"brim"`
	Walls   *int   `json:"walls"`
	Top     *int   `json:"top"`
	Bottom  *int   `json:"bottom"`
	Infill  *int   `json:"infill"`
	Pattern string `json:"pattern"`
}

func (p printOverrides) arguments() ([]string, error) {
	var args []string
	if p.Support != nil {
		value := "0"
		if *p.Support {
			value = "1"
		}
		args = append(args, "--enable-support="+value)
	}
	if p.Brim != nil {
		value := "no_brim"
		if *p.Brim {
			value = "outer_only"
		}
		args = append(args, "--brim-type", value)
	}
	for _, field := range []struct {
		option string
		value  *int
	}{
		{"--wall-loops", p.Walls}, {"--top-shell-layers", p.Top}, {"--bottom-shell-layers", p.Bottom},
	} {
		if field.value == nil {
			continue
		}
		if *field.value < 0 || *field.value > 50 {
			return nil, errors.New("Velg mellom 0 og 50 vegger og lag")
		}
		args = append(args, field.option, strconv.Itoa(*field.value))
	}
	if p.Infill != nil {
		if *p.Infill < 0 || *p.Infill > 100 {
			return nil, errors.New("Fyllgrad må være mellom 0 og 100 prosent")
		}
		args = append(args, "--sparse-infill-density", strconv.Itoa(*p.Infill)+"%")
	}
	switch p.Pattern {
	case "":
	case "rectilinear", "grid", "triangles", "cubic", "gyroid", "honeycomb", "lightning", "adaptivecubic", "crosshatch":
		args = append(args, "--sparse-infill-pattern", p.Pattern)
	default:
		return nil, errors.New("Ukjent fyllmønster")
	}
	return args, nil
}
