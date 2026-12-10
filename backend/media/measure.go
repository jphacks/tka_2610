package media

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
)

// ValidateGLB checks the file magic and version before accepting a model.
func ValidateGLB(data []byte) error {
	if len(data) < 12 {
		return errors.New("GLB ファイルが小さすぎます")
	}
	if string(data[:4]) != "glTF" {
		return errors.New("GLB 形式ではありません")
	}
	if v := binary.LittleEndian.Uint32(data[4:]); v != 2 {
		return fmt.Errorf("未対応の GLB バージョンです: %d", v)
	}
	return nil
}

func jsonChunk(data []byte) ([]byte, error) {
	if err := ValidateGLB(data); err != nil {
		return nil, err
	}
	if len(data) < 20 {
		return nil, errors.New("GLB に JSON のチャンクがありません")
	}
	n := uint64(binary.LittleEndian.Uint32(data[12:]))
	if n > uint64(len(data)-20) {
		return nil, errors.New("GLB の JSON のチャンクが途中で切れています")
	}
	if string(data[16:20]) != "JSON" {
		return nil, errors.New("GLB の最初のチャンクが JSON ではありません")
	}
	return data[20 : 20+int(n)], nil
}

type node struct {
	Mesh                                 *int
	Children                             []int
	Matrix, Translation, Rotation, Scale []float64
}
type matrix [4][4]float64

var identity = matrix{{1, 0, 0, 0}, {0, 1, 0, 0}, {0, 0, 1, 0}, {0, 0, 0, 1}}

func (n node) transform() (matrix, error) {
	if n.Matrix != nil {
		if len(n.Matrix) != 16 {
			return matrix{}, errors.New("GLB のノードの matrix が正しくありません")
		}
		var out matrix
		for row := range 4 {
			for col := range 4 {
				out[row][col] = n.Matrix[col*4+row]
			}
		}
		return out, nil
	}
	if n.Rotation == nil {
		n.Rotation = []float64{0, 0, 0, 1}
	}
	if n.Scale == nil {
		n.Scale = []float64{1, 1, 1}
	}
	if n.Translation == nil {
		n.Translation = []float64{0, 0, 0}
	}
	if len(n.Rotation) != 4 || len(n.Scale) != 3 || len(n.Translation) != 3 {
		return matrix{}, errors.New("GLB のノードの変換が正しくありません")
	}
	x, y, z, w := n.Rotation[0], n.Rotation[1], n.Rotation[2], n.Rotation[3]
	m := matrix{{1 - 2*(y*y+z*z), 2 * (x*y - z*w), 2 * (x*z + y*w), 0}, {2 * (x*y + z*w), 1 - 2*(x*x+z*z), 2 * (y*z - x*w), 0}, {2 * (x*z - y*w), 2 * (y*z + x*w), 1 - 2*(x*x+y*y), 0}, {0, 0, 0, 1}}
	for r := range 3 {
		for c := range 3 {
			m[r][c] *= n.Scale[c]
		}
		m[r][3] = n.Translation[r]
	}
	return m, nil
}
func (a matrix) mul(b matrix) matrix {
	var out matrix
	for r := range 4 {
		for c := range 4 {
			for k := range 4 {
				out[r][c] += a[r][k] * b[k][c]
			}
		}
	}
	return out
}

type modelBounds struct {
	Scene  int
	Scenes []struct{ Nodes []int }
	Nodes  []node
	Meshes []struct {
		Primitives []struct{ Attributes map[string]int }
	}
	Accessors []struct {
		Min, Max   []float64
		Normalized bool
	}
}

// MeasureGLB measures transformed position bounds in the selected scene, in metres.
func MeasureGLB(data []byte) ([3]float64, error) {
	var size [3]float64
	chunk, err := jsonChunk(data)
	if err != nil {
		return size, err
	}
	var doc modelBounds
	if err = json.Unmarshal(chunk, &doc); err != nil {
		return size, fmt.Errorf("GLB の JSON を読めません: %w", err)
	}
	var roots []int
	if doc.Scenes == nil {
		children := make(map[int]bool)
		for _, n := range doc.Nodes {
			for _, i := range n.Children {
				children[i] = true
			}
		}
		for i := range doc.Nodes {
			if !children[i] {
				roots = append(roots, i)
			}
		}
	} else {
		if doc.Scene < 0 || doc.Scene >= len(doc.Scenes) {
			return size, errors.New("GLB に scene がありません")
		}
		roots = doc.Scenes[doc.Scene].Nodes
	}
	lo := [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}
	hi := [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	visited := make(map[int]bool)
	var visit func(int, matrix, int) error
	visit = func(i int, parent matrix, depth int) error {
		if depth > 64 {
			return errors.New("GLB のノードの入れ子が深すぎます")
		}
		if i < 0 || i >= len(doc.Nodes) {
			return fmt.Errorf("GLB にノード %d がありません", i)
		}
		if visited[i] {
			return errors.New("GLB のノードが重複しています")
		}
		visited[i] = true
		n := doc.Nodes[i]
		local, err := n.transform()
		if err != nil {
			return err
		}
		world := parent.mul(local)
		if n.Mesh != nil {
			m := *n.Mesh
			if m < 0 || m >= len(doc.Meshes) {
				return fmt.Errorf("GLB にメッシュ %d がありません", m)
			}
			for _, p := range doc.Meshes[m].Primitives {
				a, ok := p.Attributes["POSITION"]
				if !ok || a < 0 || a >= len(doc.Accessors) {
					return errors.New("GLB の primitive に POSITION がありません")
				}
				acc := doc.Accessors[a]
				if acc.Normalized {
					return errors.New("GLB の POSITION が normalized なので測れません")
				}
				if len(acc.Min) != 3 || len(acc.Max) != 3 {
					return errors.New("GLB の POSITION に min / max がありません")
				}
				for corner := range 8 {
					for axis := range 3 {
						v := world[axis][3]
						for k := range 3 {
							coord := acc.Min[k]
							if corner&(1<<k) != 0 {
								coord = acc.Max[k]
							}
							v += world[axis][k] * coord
						}
						lo[axis] = math.Min(lo[axis], v)
						hi[axis] = math.Max(hi[axis], v)
					}
				}
			}
		}
		for _, c := range n.Children {
			if err := visit(c, world, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	for _, root := range roots {
		if err := visit(root, identity, 0); err != nil {
			return size, err
		}
	}
	for i := range size {
		size[i] = hi[i] - lo[i]
		if math.IsNaN(size[i]) || math.IsInf(size[i], 0) || size[i] < 0.001 {
			return [3]float64{}, fmt.Errorf("GLB の大きさを測れません (%v)", size)
		}
	}
	return size, nil
}
