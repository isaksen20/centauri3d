package mobile

import (
	"encoding/binary"
	"errors"
	"math"
	"slices"

	"centauri3d/internal/plate"
)

// ModelMesh returns bounds followed by solid triangle vertices and normals, as little-endian floats.
func ModelMesh(filename string) ([]byte, error) {
	count, bounds, err := plate.Read(filename, nil)
	if err != nil {
		return nil, err
	}
	const maxFaces = 160000
	for cells := 128; ; cells /= 2 {
		data := make([]byte, 0, 24+min(maxFaces, count)*72)
		appendPoint := func(p plate.Point) {
			for _, n := range p {
				data = binary.LittleEndian.AppendUint32(data, math.Float32bits(float32(n)))
			}
		}
		appendFace := func(t plate.Triangle) {
			normal := t.Normal()
			if normal == (plate.Point{}) {
				return
			}
			for _, point := range t {
				appendPoint(point)
				appendPoint(normal)
			}
		}
		appendPoint(bounds.Min)
		appendPoint(bounds.Max)
		if count <= maxFaces {
			_, _, err = plate.Read(filename, appendFace)
			return data, err
		}
		// Cluster shared vertices together. Removing every Nth face leaves visible holes.
		extent := max(bounds.Max[0]-bounds.Min[0], bounds.Max[1]-bounds.Min[1], bounds.Max[2]-bounds.Min[2])
		if extent == 0 {
			break
		}
		step := extent / float64(cells)
		seen := make(map[[3]uint32]struct{})
		_, _, err = plate.Read(filename, func(t plate.Triangle) {
			if len(seen) > maxFaces {
				return
			}
			var key [3]uint32
			for i := range t {
				for axis := range t[i] {
					cell := uint32(math.Round((t[i][axis] - bounds.Min[axis]) / step))
					key[i] |= cell << (axis * 8)
					t[i][axis] = bounds.Min[axis] + float64(cell)*step
				}
			}
			slices.Sort(key[:])
			if key[0] == key[1] || key[1] == key[2] {
				return
			}
			if _, exists := seen[key]; exists {
				return
			}
			seen[key] = struct{}{}
			appendFace(t)
		})
		if err != nil {
			return nil, err
		}
		if len(seen) <= maxFaces && len(data) > 24 {
			return data, nil
		}
		if cells <= 8 {
			break
		}
	}
	return nil, errors.New("Kunne ikke vise STL-modellens overflate")
}
