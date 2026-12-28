package main

import (
	"archive/zip"
	"bufio"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"strconv"
	"strings"
)

type toolPoint struct{ x, y, z float64 }
type toolRole uint8

const (
	travel toolRole = iota
	modelWall
	fill
	support
	brim
)

type toolPath func(toolPoint, toolPoint, toolRole)

func extrusionRole(feature string) toolRole {
	feature = strings.ToLower(strings.TrimSpace(feature))
	switch {
	case strings.Contains(feature, "support"):
		return support
	case strings.Contains(feature, "brim"), strings.Contains(feature, "skirt"):
		return brim
	case strings.Contains(feature, "wall"), strings.Contains(feature, "overhang"):
		return modelWall
	case strings.Contains(feature, "infill"), strings.Contains(feature, "surface"), strings.Contains(feature, "gap"), strings.Contains(feature, "bridge"):
		return fill
	default:
		return travel
	}
}

func visitExtrusions(ctx context.Context, raw io.Reader, draw toolPath) error {
	lines := bufio.NewScanner(raw)
	lines.Buffer(make([]byte, 32<<10), 1<<20)
	var position toolPoint
	var extruder float64
	relativeE, relativeXYZ := false, false
	role := travel
	wiping := false
	for i := 0; lines.Scan(); i++ {
		if i%4096 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		line := strings.TrimSpace(lines.Text())
		if strings.HasPrefix(line, ";") {
			note := strings.TrimSpace(line[1:])
			switch {
			case strings.HasPrefix(note, "TYPE:"):
				role = extrusionRole(note[5:])
			case strings.HasPrefix(note, "FEATURE:"):
				role = extrusionRole(note[8:])
			case strings.HasPrefix(note, "WIPE_START"):
				wiping = true
			case strings.HasPrefix(note, "WIPE_END"):
				wiping = false
			}
			continue
		}
		command, _, _ := strings.Cut(line, ";")
		fields := strings.Fields(command)
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "M82":
			relativeE = false
		case "M83":
			relativeE = true
		case "G90":
			relativeXYZ = false
		case "G91":
			relativeXYZ = true
		case "G0", "G1", "G2", "G3", "G92":
			end := position
			var iOffset, jOffset, radius, amount float64
			hasCenter, reset := false, fields[0] == "G92"
			for _, field := range fields[1:] {
				if len(field) < 2 {
					continue
				}
				value, err := strconv.ParseFloat(field[1:], 64)
				if err != nil || math.IsNaN(value) || math.Abs(value) > 1e7 {
					continue
				}
				switch field[0] {
				case 'X':
					end.x = value
					if relativeXYZ && !reset {
						end.x += position.x
					}
				case 'Y':
					end.y = value
					if relativeXYZ && !reset {
						end.y += position.y
					}
				case 'Z':
					end.z = value
					if relativeXYZ && !reset {
						end.z += position.z
					}
				case 'E':
					amount = value
					if !relativeE {
						amount -= extruder
					}
					if reset || !relativeE {
						extruder = value
					}
				case 'I':
					iOffset = value
					hasCenter = true
				case 'J':
					jOffset = value
					hasCenter = true
				case 'R':
					radius = value
				}
			}
			arc := fields[0] == "G2" || fields[0] == "G3"
			if !reset && !wiping && role != travel && amount > 0 && (position.x != end.x || position.y != end.y || arc) {
				if arc && (hasCenter || radius != 0) {
					drawArc(draw, position, end, iOffset, jOffset, radius, hasCenter, fields[0] == "G2", role)
				} else {
					draw(position, end, role)
				}
			}
			position = end
		}
	}
	return lines.Err()
}

func drawArc(draw toolPath, start, end toolPoint, i, j, r float64, hasCenter, clockwise bool, role toolRole) {
	cx, cy := start.x+i, start.y+j
	if !hasCenter {
		dx, dy := end.x-start.x, end.y-start.y
		distance := math.Hypot(dx, dy)
		if distance == 0 || distance > 2*math.Abs(r) {
			draw(start, end, role)
			return
		}
		offset := math.Sqrt(r*r-distance*distance/4) / distance
		if clockwise != (r < 0) {
			offset = -offset
		}
		cx, cy = (start.x+end.x)/2-offset*dy, (start.y+end.y)/2+offset*dx
	}
	r = math.Hypot(start.x-cx, start.y-cy)
	a, b := math.Atan2(start.y-cy, start.x-cx), math.Atan2(end.y-cy, end.x-cx)
	delta := b - a
	if clockwise && delta >= 0 {
		delta -= 2 * math.Pi
	}
	if !clockwise && delta <= 0 {
		delta += 2 * math.Pi
	}
	count := int(math.Ceil(math.Abs(delta) * math.Max(1, math.Sqrt(r))))
	count = max(1, min(80, count))
	previous := start
	for k := 1; k < count; k++ {
		t := float64(k) / float64(count)
		sine, cosine := math.Sincos(a + delta*t)
		next := toolPoint{cx + r*cosine, cy + r*sine, start.z + (end.z-start.z)*t}
		draw(previous, next, role)
		previous = next
	}
	draw(previous, end, role)
}

func projectToolPoint(p toolPoint) toolPoint {
	return toolPoint{0.866*p.x + 0.5*p.y, 0.33*p.x - 0.57*p.y - 0.75*p.z, 0.375*p.x - 0.65*p.y + 0.658*p.z}
}

var toolColors = [...]color.RGBA{
	modelWall: {R: 255, G: 176, B: 67, A: 255}, fill: {R: 190, G: 116, B: 59, A: 255},
	support: {R: 68, G: 219, B: 143, A: 255}, brim: {R: 96, G: 162, B: 242, A: 255},
}

func renderSlicePreview(ctx context.Context, part *zip.File, dst io.Writer) error {
	visit := func(draw toolPath) error {
		raw, err := part.Open()
		if err != nil {
			return err
		}
		defer raw.Close()
		return visitExtrusions(ctx, io.LimitReader(raw, maxSliceOutput+1), draw)
	}
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	if err := visit(func(a, b toolPoint, _ toolRole) {
		for _, pt := range [2]toolPoint{projectToolPoint(a), projectToolPoint(b)} {
			minX, minY = min(minX, pt.x), min(minY, pt.y)
			maxX, maxY = max(maxX, pt.x), max(maxY, pt.y)
		}
	}); err != nil {
		return err
	}
	if math.IsInf(minX, 1) || max(maxX-minX, maxY-minY) < 1e-6 {
		return errors.New("Fant ingen utskriftsbaner")
	}
	const size = 640
	scale := float64(size-60) / max(maxX-minX, maxY-minY)
	centerX, centerY := (minX+maxX)/2, (minY+maxY)/2
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	depth := make([]float32, size*size)
	for index := range depth {
		depth[index] = -math.MaxFloat32
		x, y := index%size, index/size
		shade := uint8(min(8, (absInt(x-size/2)+absInt(y-size/2))/65))
		img.SetRGBA(x, y, color.RGBA{28 - shade, 38 - shade, 34 - shade, 255})
	}
	project := func(pt toolPoint) toolPoint {
		pt = projectToolPoint(pt)
		return toolPoint{size/2 + (pt.x-centerX)*scale, size/2 + (pt.y-centerY)*scale, pt.z}
	}
	if err := visit(func(a, b toolPoint, role toolRole) {
		a, b = project(a), project(b)
		n := max(1, int(math.Ceil(max(math.Abs(a.x-b.x), math.Abs(a.y-b.y)))))
		c := toolColors[role]
		// The nearest extruded segment wins at each pixel, including support in front of the model.
		for k := 0; k <= n; k++ {
			t := float64(k) / float64(n)
			x, y := int(a.x+(b.x-a.x)*t+0.5), int(a.y+(b.y-a.y)*t+0.5)
			z := float32(a.z + (b.z-a.z)*t)
			for _, offset := range [][2]int{{0, 0}, {1, 0}, {0, 1}} {
				px, py := x+offset[0], y+offset[1]
				if px < 0 || py < 0 || px >= size || py >= size {
					continue
				}
				at := py*size + px
				if z > depth[at] {
					depth[at] = z
					img.SetRGBA(px, py, c)
				}
			}
		}
	}); err != nil {
		return err
	}
	return png.Encode(dst, img)
}

func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
}
