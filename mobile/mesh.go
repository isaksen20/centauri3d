package mobile

import (
	"encoding/binary"
	"math"

	"centauri3d/internal/plate"
)

// ModelMesh returns bounds followed by sampled vertices and face normals, as little-endian floats.
func ModelMesh(filename string) ([]byte, error) {
	count, bounds, err := plate.Read(filename, nil)
	if err != nil {
		return nil, err
	}
	const maxPreviewTriangles = 90000
	step := (count + maxPreviewTriangles - 1) / maxPreviewTriangles
	data := make([]byte, 0, 24+((count+step-1)/step)*72)
	appendPoint := func(p plate.Point) {
		for _, n := range p {
			data = binary.LittleEndian.AppendUint32(data, math.Float32bits(float32(n)))
		}
	}
	appendPoint(bounds.Min)
	appendPoint(bounds.Max)
	i := 0
	_, _, err = plate.Read(filename, func(t plate.Triangle) {
		if i%step == 0 {
			n := t.Normal()
			for _, v := range t {
				appendPoint(v)
				appendPoint(n)
			}
		}
		i++
	})
	return data, err
}
