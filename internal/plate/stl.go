// Package plate reads STL geometry and applies the shared build-plate coordinates.
package plate

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
)

type Point [3]float64
type Triangle [3]Point

type Bounds struct{ Min, Max Point }

func (b *Bounds) Include(v Point) {
	for i := range v {
		b.Min[i] = math.Min(b.Min[i], v[i])
		b.Max[i] = math.Max(b.Max[i], v[i])
	}
}

func EmptyBounds() Bounds {
	return Bounds{Point{math.Inf(1), math.Inf(1), math.Inf(1)}, Point{math.Inf(-1), math.Inf(-1), math.Inf(-1)}}
}

func (b Bounds) Center() Point {
	return Point{(b.Min[0] + b.Max[0]) / 2, (b.Min[1] + b.Max[1]) / 2, (b.Min[2] + b.Max[2]) / 2}
}

type Placement struct {
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Rotation Point   `json:"rotation"`
}

func (p Placement) Valid() bool {
	for _, value := range []float64{p.X, p.Y, p.Rotation[0], p.Rotation[1], p.Rotation[2]} {
		if math.IsNaN(value) || math.Abs(value) > 10000 {
			return false
		}
	}
	return true
}

// Orient applies X, then Y, then Z rotation around the original bounding-box center.
func (p Placement) Orient(center Point) func(Point) Point {
	sx, cx := math.Sincos(p.Rotation[0] * math.Pi / 180)
	sy, cy := math.Sincos(p.Rotation[1] * math.Pi / 180)
	sz, cz := math.Sincos(p.Rotation[2] * math.Pi / 180)
	return func(v Point) Point {
		x, y, z := v[0]-center[0], v[1]-center[1], v[2]-center[2]
		y, z = y*cx-z*sx, y*sx+z*cx
		x, z = x*cy+z*sy, -x*sy+z*cy
		return Point{x*cz - y*sz, x*sz + y*cz, z}
	}
}

var errSTL = errors.New("Ugyldig eller for stor STL-modell")

const maxTriangles = 2000000

// Read visits binary or ASCII STL triangles without loading the complete model in memory.
func Read(filename string, visit func(Triangle)) (int, Bounds, error) {
	bounds := EmptyBounds()
	f, err := os.Open(filename)
	if err != nil {
		return 0, bounds, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return 0, bounds, err
	}
	var header [84]byte
	_, headErr := io.ReadFull(f, header[:])
	count := int(binary.LittleEndian.Uint32(header[80:]))
	reader := bufio.NewReaderSize(f, 64<<10)
	seen := 0
	add := func(tri Triangle) bool {
		seen++
		if seen > maxTriangles {
			return false
		}
		for _, v := range tri {
			for _, n := range v {
				if math.IsNaN(n) || math.Abs(n) > 1e6 {
					return false
				}
			}
			bounds.Include(v)
		}
		if visit != nil {
			visit(tri)
		}
		return true
	}
	if headErr == nil && info.Size() == 84+50*int64(count) {
		var record [50]byte
		for i := 0; i < count; i++ {
			if _, err = io.ReadFull(reader, record[:]); err != nil {
				return 0, bounds, errSTL
			}
			var tri Triangle
			for j := 0; j < 9; j++ {
				tri[j/3][j%3] = float64(math.Float32frombits(binary.LittleEndian.Uint32(record[12+j*4:])))
			}
			if !add(tri) {
				return 0, bounds, errSTL
			}
		}
	} else {
		if _, err = f.Seek(0, 0); err != nil {
			return 0, bounds, err
		}
		reader.Reset(f)
		scanner := bufio.NewScanner(reader)
		var tri Triangle
		vertex := 0
		for scanner.Scan() {
			line := strings.Fields(scanner.Text())
			if len(line) == 0 || line[0] != "vertex" {
				continue
			}
			if len(line) != 4 {
				return 0, bounds, errSTL
			}
			for i := 0; i < 3; i++ {
				tri[vertex][i], err = strconv.ParseFloat(line[i+1], 32)
				if err != nil {
					return 0, bounds, errSTL
				}
			}
			vertex++
			if vertex == 3 {
				if !add(tri) {
					return 0, bounds, errSTL
				}
				vertex = 0
			}
		}
		if scanner.Err() != nil || vertex != 0 {
			return 0, bounds, errSTL
		}
	}
	if seen == 0 {
		return 0, bounds, errSTL
	}
	return seen, bounds, nil
}

func (t Triangle) Normal() Point {
	a, b, c := t[0], t[1], t[2]
	x, y, z := b[0]-a[0], b[1]-a[1], b[2]-a[2]
	u, v, w := c[0]-a[0], c[1]-a[1], c[2]-a[2]
	n := Point{y*w - z*v, z*u - x*w, x*v - y*u}
	length := math.Sqrt(n[0]*n[0] + n[1]*n[1] + n[2]*n[2])
	if length != 0 {
		for i := range n {
			n[i] /= length
		}
	}
	return n
}

// WritePlaced outputs the rotated instance with its lowest point on the build plate.
func WritePlaced(input string, output io.Writer, placement Placement) error {
	count, bounds, err := Read(input, nil)
	if err != nil {
		return err
	}
	orient := placement.Orient(bounds.Center())
	rotated := EmptyBounds()
	_, _, err = Read(input, func(t Triangle) {
		for _, v := range t {
			rotated.Include(orient(v))
		}
	})
	if err != nil {
		return err
	}
	out := bufio.NewWriter(output)
	var header [84]byte
	binary.LittleEndian.PutUint32(header[80:], uint32(count))
	if _, err = out.Write(header[:]); err != nil {
		return err
	}
	var writeErr error
	_, _, err = Read(input, func(t Triangle) {
		if writeErr != nil {
			return
		}
		for i, v := range t {
			t[i] = orient(v)
			t[i][2] -= rotated.Min[2]
		}
		points := [4]Point{t.Normal(), t[0], t[1], t[2]}
		var record [50]byte
		for i, v := range points {
			for j, n := range v {
				binary.LittleEndian.PutUint32(record[(3*i+j)*4:], math.Float32bits(float32(n)))
			}
		}
		_, writeErr = out.Write(record[:])
	})
	return errors.Join(err, writeErr, out.Flush())
}
