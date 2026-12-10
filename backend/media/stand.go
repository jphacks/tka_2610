package media

import (
	"bytes"
	"encoding/binary"
	"math"
)

type vec3 [3]float32
type vec2 [2]float32
type meshPart struct {
	positions, normals []vec3
	uv                 []vec2
	indices            []uint16
	material           int
}

func (p *meshPart) vertex(pos, n vec3, uv vec2) {
	p.positions = append(p.positions, pos)
	p.normals = append(p.normals, n)
	p.uv = append(p.uv, uv)
}

var faceUV = [4]vec2{{0, 1}, {1, 1}, {1, 0}, {0, 0}}

func (p *meshPart) quad(vertices [4]vec3, n vec3, uv [4]vec2) {
	b := uint16(len(p.positions))
	for i, v := range vertices {
		p.vertex(v, n, uv[i])
	}
	p.indices = append(p.indices, b, b+1, b+2, b, b+2, b+3)
}

func panel(x0, x1, y0, y1, z0, z1 float32) meshPart {
	p := meshPart{material: 1}
	p.quad([4]vec3{{x0, y0, z1}, {x1, y0, z1}, {x1, y1, z1}, {x0, y1, z1}}, vec3{0, 0, 1}, faceUV)
	p.quad([4]vec3{{x1, y0, z0}, {x0, y0, z0}, {x0, y1, z0}, {x1, y1, z0}}, vec3{0, 0, -1}, faceUV)
	p.quad([4]vec3{{x1, y0, z1}, {x1, y0, z0}, {x1, y1, z0}, {x1, y1, z1}}, vec3{1, 0, 0}, faceUV)
	p.quad([4]vec3{{x0, y0, z0}, {x0, y0, z1}, {x0, y1, z1}, {x0, y1, z0}}, vec3{-1, 0, 0}, faceUV)
	p.quad([4]vec3{{x0, y1, z1}, {x1, y1, z1}, {x1, y1, z0}, {x0, y1, z0}}, vec3{0, 1, 0}, faceUV)
	p.quad([4]vec3{{x0, y0, z0}, {x1, y0, z0}, {x1, y0, z1}, {x0, y0, z1}}, vec3{0, -1, 0}, faceUV)
	return p
}

func standBase(radiusX float32) meshPart {
	const segments = 48
	const radiusZ, height = .22, .05
	p := meshPart{material: 2}
	ring := func(i int) (float32, float32) {
		angle := 2 * math.Pi * float64(i) / segments
		return float32(math.Cos(angle)), float32(math.Sin(angle))
	}
	for i := 0; i <= segments; i++ {
		c, s := ring(i)
		nx, nz := c/radiusX, s/radiusZ
		length := float32(math.Sqrt(float64(nx*nx + nz*nz)))
		n := vec3{nx / length, 0, nz / length}
		p.vertex(vec3{radiusX * c, 0, radiusZ * s}, n, vec2{float32(i) / segments, 1})
		p.vertex(vec3{radiusX * c, height, radiusZ * s}, n, vec2{float32(i) / segments, 0})
	}
	for i := range uint16(segments) {
		b := 2 * i
		p.indices = append(p.indices, b, b+3, b+2, b, b+1, b+3)
	}
	center := uint16(len(p.positions))
	up := vec3{0, 1, 0}
	p.vertex(vec3{0, height, 0}, up, vec2{.5, .5})
	for i := 0; i <= segments; i++ {
		c, s := ring(i)
		p.vertex(vec3{radiusX * c, height, radiusZ * s}, up, vec2{.5 + c*.5, .5 + s*.5})
	}
	for i := range uint16(segments) {
		r := center + 1 + i
		p.indices = append(p.indices, center, r+1, r)
	}
	return p
}

func standParts(width, height int) []meshPart {
	aspect := max(float32(.25), min(float32(4), float32(max(1, width))/float32(max(1, height))))
	w, h := min(float32(1), aspect), min(float32(1), 1/aspect)
	x0, x1, y0, y1 := -w/2, w/2, float32(.06), float32(.06)+h
	front, back := meshPart{}, meshPart{}
	front.quad([4]vec3{{x0, y0, .013}, {x1, y0, .013}, {x1, y1, .013}, {x0, y1, .013}}, vec3{0, 0, 1}, faceUV)
	back.quad([4]vec3{{x1, y0, -.013}, {x0, y0, -.013}, {x0, y1, -.013}, {x1, y1, -.013}}, vec3{0, 0, -1}, [4]vec2{{1, 1}, {0, 1}, {0, 0}, {1, 0}})
	return []meshPart{standBase(max(float32(.28), w/2+.08)), panel(x0-.035, x1+.035, .025, y1+.035, -.012, .012), front, back}
}

func standModel(texture []byte, w, h int) ([]byte, error) {
	var bin []byte
	var views, accessors, primitives []object
	addView := func(b []byte, target int) int {
		bin = pad4(bin, 0)
		v := object{"buffer": 0, "byteOffset": len(bin), "byteLength": len(b)}
		if target != 0 {
			v["target"] = target
		}
		bin = append(bin, b...)
		views = append(views, v)
		return len(views) - 1
	}
	addAccessor := func(data any, count, component, target int, kind string, bounds ...vec3) (int, error) {
		var b bytes.Buffer
		if err := binary.Write(&b, binary.LittleEndian, data); err != nil {
			return 0, err
		}
		a := object{"bufferView": addView(b.Bytes(), target), "componentType": component, "count": count, "type": kind}
		if len(bounds) > 0 {
			a["min"], a["max"] = bounds[0], bounds[1]
		}
		accessors = append(accessors, a)
		return len(accessors) - 1, nil
	}
	for _, p := range standParts(w, h) {
		low, high := p.positions[0], p.positions[0]
		for _, v := range p.positions {
			for i := range v {
				low[i] = min(low[i], v[i])
				high[i] = max(high[i], v[i])
			}
		}
		pos, err := addAccessor(p.positions, len(p.positions), 5126, 34962, "VEC3", low, high)
		if err != nil {
			return nil, err
		}
		norm, err := addAccessor(p.normals, len(p.normals), 5126, 34962, "VEC3")
		if err != nil {
			return nil, err
		}
		uv, err := addAccessor(p.uv, len(p.uv), 5126, 34962, "VEC2")
		if err != nil {
			return nil, err
		}
		indices, err := addAccessor(p.indices, len(p.indices), 5123, 34963, "SCALAR")
		if err != nil {
			return nil, err
		}
		primitives = append(primitives, object{"attributes": object{"POSITION": pos, "NORMAL": norm, "TEXCOORD_0": uv}, "indices": indices, "material": p.material})
	}
	imageView := addView(texture, 0)
	bin = pad4(bin, 0)
	materials := []object{
		{"name": "Artwork", "pbrMetallicRoughness": object{"baseColorTexture": object{"index": 0}, "metallicFactor": 0, "roughnessFactor": .85}},
		{"name": "Acrylic", "pbrMetallicRoughness": object{"baseColorFactor": [4]float64{.96, .97, .98, 1}, "metallicFactor": 0, "roughnessFactor": .15}},
		{"name": "StandBase", "pbrMetallicRoughness": object{"baseColorFactor": [4]float64{.93, .86, .78, 1}, "metallicFactor": 0, "roughnessFactor": .35}},
	}
	doc := object{
		"asset": object{"version": "2.0", "generator": "memory-museum-backend"}, "scene": 0, "scenes": []object{{"nodes": []int{0}}},
		"nodes": []object{{"name": "Artwork_stand", "mesh": 0}}, "meshes": []object{{"name": "Artwork", "primitives": primitives}},
		"materials": materials, "textures": []object{{"source": 0, "sampler": 0}}, "samplers": []object{sampler},
		"images": []object{{"bufferView": imageView, "mimeType": "image/jpeg"}}, "accessors": accessors, "bufferViews": views, "buffers": []object{{"byteLength": len(bin)}},
	}
	return marshalGLB(doc, bin)
}
