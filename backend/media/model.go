package media

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"math"

	"memoria/static/frames"
)

// OakFrameGenerator identifies the current version of generated frame models.
const OakFrameGenerator = "memoria oak frame v2"

// StyleForCategory returns the generated model kind for an artwork category.
func StyleForCategory(category string) string {
	if category == "craft" {
		return "stand"
	}
	return "frame"
}

// BuildArtworkGLB embeds a JPEG into a frame or stand.
func BuildArtworkGLB(texture []byte, width, height int, style string) ([]byte, error) {
	switch style {
	case "frame":
		return frameModel(texture, width, height)
	case "stand":
		return standModel(texture, width, height)
	default:
		return nil, fmt.Errorf("unknown model style %q", style)
	}
}

// Generator reads the generating program recorded in a glTF asset.
func Generator(data []byte) string {
	chunk, err := jsonChunk(data)
	if err != nil {
		return ""
	}
	var meta struct{ Asset struct{ Generator string } }
	if json.Unmarshal(chunk, &meta) != nil {
		return ""
	}
	return meta.Asset.Generator
}

type object = map[string]any

func pad4(b []byte, pad byte) []byte {
	for len(b)%4 != 0 {
		b = append(b, pad)
	}
	return b
}

func marshalGLB(doc object, bin []byte) ([]byte, error) {
	j, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	j = pad4(j, ' ')
	bin = pad4(bin, 0)
	out := make([]byte, 0, 28+len(j)+len(bin))
	out = append(out, "glTF"...)
	out = binary.LittleEndian.AppendUint32(out, 2)
	out = binary.LittleEndian.AppendUint32(out, uint32(28+len(j)+len(bin)))
	out = binary.LittleEndian.AppendUint32(out, uint32(len(j)))
	out = append(out, "JSON"...)
	out = append(out, j...)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(bin)))
	out = append(out, "BIN\x00"...)
	out = append(out, bin...)
	return out, nil
}

func cropTexture(b []byte, aspect float64) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return b, nil
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	cw, ch := w, h
	if float64(w)/float64(h) > aspect {
		cw = max(1, min(w, int(math.Round(float64(h)*aspect))))
	} else {
		ch = max(1, min(h, int(math.Round(float64(w)/aspect))))
	}
	if cw == w && ch == h {
		return b, nil
	}
	x, y := (w-cw)/2, (h-ch)/2
	sub, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok {
		return nil, errors.New("画像を切り抜けません")
	}
	return encodeJPEG(sub.SubImage(image.Rect(x, y, x+cw, y+ch)), 85)
}

var sampler = object{"magFilter": 9729, "minFilter": 9987, "wrapS": 33071, "wrapT": 33071}

func frameModel(photo []byte, w, h int) ([]byte, error) {
	type frame struct {
		aspect float64
		file   string
	}
	choices := []frame{{2.0 / 3, "portrait"}, {1, "square"}, {1.5, "landscape"}}
	aspect := math.Log(float64(max(w, 1)) / float64(max(h, 1)))
	chosen := choices[0]
	for _, f := range choices[1:] {
		if math.Abs(math.Log(f.aspect)-aspect) < math.Abs(math.Log(chosen.aspect)-aspect) {
			chosen = f
		}
	}
	data, err := frames.Templates.ReadFile("oak_frame_" + chosen.file + ".glb")
	if err != nil {
		return nil, err
	}
	chunk, err := jsonChunk(data)
	if err != nil {
		return nil, err
	}
	var doc object
	if err := json.Unmarshal(chunk, &doc); err != nil {
		return nil, err
	}
	binAt := 20 + len(chunk)
	if len(data) < binAt+8 || string(data[binAt+4:binAt+8]) != "BIN\x00" {
		return nil, errors.New("額縁 GLB に BIN のチャンクがありません")
	}
	bin := bytes.Clone(data[binAt+8:])
	bin = pad4(bin, 0)
	photo, err = cropTexture(photo, chosen.aspect)
	if err != nil {
		return nil, err
	}
	offset := len(bin)
	bin = pad4(append(bin, photo...), 0)
	// These arrays are part of the three embedded templates, whose other glTF fields are preserved.
	push := func(key string, item object) int {
		list := doc[key].([]any)
		doc[key] = append(list, item)
		return len(list)
	}
	view := push("bufferViews", object{"buffer": 0, "byteOffset": offset, "byteLength": len(photo)})
	img := push("images", object{"name": "Photo", "bufferView": view, "mimeType": "image/jpeg"})
	texture := push("textures", object{"source": img, "sampler": push("samplers", sampler)})
	doc["buffers"].([]any)[0].(object)["byteLength"] = len(bin)
	nodes := doc["nodes"].([]any)
	primitive := func(name string) (object, error) {
		for _, v := range nodes {
			n := v.(object)
			if n["name"] == name {
				mesh := doc["meshes"].([]any)[int(n["mesh"].(float64))].(object)
				return mesh["primitives"].([]any)[0].(object), nil
			}
		}
		return nil, fmt.Errorf("額縁のノード %s がありません", name)
	}
	face, err := primitive("Photo_Surface")
	if err != nil {
		return nil, err
	}
	mat := doc["materials"].([]any)[int(face["material"].(float64))].(object)
	mat["pbrMetallicRoughness"].(object)["baseColorTexture"] = object{"index": texture}
	body, err := primitive("Frame_Body")
	if err != nil {
		return nil, err
	}
	idx := int(body["attributes"].(object)["POSITION"].(float64))
	bounds := doc["accessors"].([]any)[idx].(object)
	low, high := bounds["min"].([]any), bounds["max"].([]any)
	center := func(i int) float64 { return (low[i].(float64) + high[i].(float64)) / 2 }
	scene := doc["scenes"].([]any)[int(doc["scene"].(float64))].(object)
	root := push("nodes", object{"name": "Artwork_frame", "translation": [3]float64{-center(0), -low[1].(float64), -center(2)}, "children": scene["nodes"]})
	scene["nodes"] = []int{root}
	doc["asset"].(object)["generator"] = OakFrameGenerator
	return marshalGLB(doc, bin)
}
