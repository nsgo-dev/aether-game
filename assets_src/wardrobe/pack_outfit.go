//go:build ignore

// pack_outfit optimizes a standalone VRoid outfit GLB exported by
// `kiln assemble -exclude hero` into a compact, hero-aligned, 512px-textured
// runtime wardrobe GLB with clean material roles (outfit_body, outfit_dress,
// outfit_shoes), baked world transform, stripped bald scalp cap, and preserved
// native J_Bip_* / J_Sec_* VRoid skeletal skinning.
package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"math"
	"os"
	"strings"
)

type gltfDoc struct {
	Asset       map[string]any   `json:"asset"`
	Scene       int              `json:"scene"`
	Scenes      []map[string]any `json:"scenes"`
	Nodes       []gltfNode       `json:"nodes"`
	Meshes      []gltfMesh       `json:"meshes"`
	Skins       []gltfSkin       `json:"skins,omitempty"`
	Materials   []map[string]any `json:"materials"`
	Textures    []map[string]any `json:"textures,omitempty"`
	Images      []map[string]any `json:"images,omitempty"`
	Samplers    []map[string]any `json:"samplers,omitempty"`
	Accessors   []gltfAccessor   `json:"accessors"`
	BufferViews []gltfBufferView `json:"bufferViews"`
	Buffers     []map[string]any `json:"buffers"`
}

type gltfNode struct {
	Name        string    `json:"name,omitempty"`
	Children    []int     `json:"children,omitempty"`
	Mesh        *int      `json:"mesh,omitempty"`
	Skin        *int      `json:"skin,omitempty"`
	Translation []float64 `json:"translation,omitempty"`
	Rotation    []float64 `json:"rotation,omitempty"`
	Scale       []float64 `json:"scale,omitempty"`
}

type gltfMesh struct {
	Name       string     `json:"name,omitempty"`
	Primitives []gltfPrim `json:"primitives"`
}

type gltfPrim struct {
	Attributes map[string]int `json:"attributes"`
	Indices    *int           `json:"indices,omitempty"`
	Material   *int           `json:"material,omitempty"`
	Mode       int            `json:"mode,omitempty"`
}

type gltfSkin struct {
	Name                string `json:"name,omitempty"`
	Joints              []int  `json:"joints"`
	Skeleton            *int   `json:"skeleton,omitempty"`
	InverseBindMatrices *int   `json:"inverseBindMatrices,omitempty"`
}

type gltfAccessor struct {
	BufferView    int       `json:"bufferView"`
	ByteOffset    int       `json:"byteOffset,omitempty"`
	ComponentType int       `json:"componentType"`
	Count         int       `json:"count"`
	Type          string    `json:"type"`
	Min           []float64 `json:"min,omitempty"`
	Max           []float64 `json:"max,omitempty"`
}

type gltfBufferView struct {
	Buffer     int `json:"buffer"`
	ByteOffset int `json:"byteOffset"`
	ByteLength int `json:"byteLength"`
	ByteStride int `json:"byteStride,omitempty"`
	Target     int `json:"target,omitempty"`
}

type mat4 [16]float64

func mat4Ident() mat4 {
	return mat4{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}
}

func mat4Mul(a, b mat4) mat4 {
	var r mat4
	for c := 0; c < 4; c++ {
		for row := 0; row < 4; row++ {
			var s float64
			for k := 0; k < 4; k++ {
				s += a[k*4+row] * b[c*4+k]
			}
			r[c*4+row] = s
		}
	}
	return r
}

func nodeLocalMat(n gltfNode) mat4 {
	tx, ty, tz := 0.0, 0.0, 0.0
	if len(n.Translation) == 3 {
		tx, ty, tz = n.Translation[0], n.Translation[1], n.Translation[2]
	}
	qx, qy, qz, qw := 0.0, 0.0, 0.0, 1.0
	if len(n.Rotation) == 4 {
		qx, qy, qz, qw = n.Rotation[0], n.Rotation[1], n.Rotation[2], n.Rotation[3]
	}
	sx, sy, sz := 1.0, 1.0, 1.0
	if len(n.Scale) == 3 {
		sx, sy, sz = n.Scale[0], n.Scale[1], n.Scale[2]
	}
	xx, yy, zz := qx*qx, qy*qy, qz*qz
	xy, xz, yz := qx*qy, qx*qz, qy*qz
	wx, wy, wz := qw*qx, qw*qy, qw*qz
	return mat4{
		(1 - 2*(yy+zz)) * sx, (2 * (xy + wz)) * sx, (2 * (xz - wy)) * sx, 0,
		(2 * (xy - wz)) * sy, (1 - 2*(xx+zz)) * sy, (2 * (yz + wx)) * sy, 0,
		(2 * (xz + wy)) * sz, (2 * (yz - wx)) * sz, (1 - 2*(xx+yy)) * sz, 0,
		tx, ty, tz, 1,
	}
}

func xformPoint(m mat4, p [3]float32) [3]float32 {
	x, y, z := float64(p[0]), float64(p[1]), float64(p[2])
	return [3]float32{
		float32(m[0]*x + m[4]*y + m[8]*z + m[12]),
		float32(m[1]*x + m[5]*y + m[9]*z + m[13]),
		float32(m[2]*x + m[6]*y + m[10]*z + m[14]),
	}
}

func xformDir(m mat4, d [3]float32) [3]float32 {
	// For uniform/axis scale + rotation, divide by axis scale squared on columns for proper normal transform.
	x, y, z := float64(d[0]), float64(d[1]), float64(d[2])
	sx := math.Hypot(math.Hypot(m[0], m[1]), m[2])
	sy := math.Hypot(math.Hypot(m[4], m[5]), m[6])
	sz := math.Hypot(math.Hypot(m[8], m[9]), m[10])
	if sx < 1e-8 {
		sx = 1
	}
	if sy < 1e-8 {
		sy = 1
	}
	if sz < 1e-8 {
		sz = 1
	}
	nx := (m[0]/(sx*sx))*x + (m[4]/(sy*sy))*y + (m[8]/(sz*sz))*z
	ny := (m[1]/(sx*sx))*x + (m[5]/(sy*sy))*y + (m[9]/(sz*sz))*z
	nz := (m[2]/(sx*sx))*x + (m[6]/(sy*sy))*y + (m[10]/(sz*sz))*z
	l := math.Sqrt(nx*nx + ny*ny + nz*nz)
	if l < 1e-8 {
		return [3]float32{0, 1, 0}
	}
	return [3]float32{float32(nx / l), float32(ny / l), float32(nz / l)}
}

func downscalePNG(raw []byte, maxDim int) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	dw, dh := sw, sh
	if sw > maxDim || sh > maxDim {
		if sw >= sh {
			dw = maxDim
			dh = max(1, sh*maxDim/sw)
		} else {
			dh = maxDim
			dw = max(1, sw*maxDim/sh)
		}
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	// Box-filtered area average downscale (sharp, zero aliasing, preserves alpha cleanly)
	for y := 0; y < dh; y++ {
		y0 := b.Min.Y + y*sh/dh
		y1 := b.Min.Y + (y+1)*sh/dh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < dw; x++ {
			x0 := b.Min.X + x*sw/dw
			x1 := b.Min.X + (x+1)*sw/dw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var rSum, gSum, bSum, aSum, wSum uint64
			var cnt uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					cr, cg, cb, ca := src.At(sx, sy).RGBA()
					a8 := uint64(ca >> 8)
					aSum += a8
					cnt++
					if a8 > 0 {
						// Premultiplied color sum prevents dark fringes on transparent lace edges!
						rSum += uint64(cr>>8) * a8
						gSum += uint64(cg>>8) * a8
						bSum += uint64(cb>>8) * a8
						wSum += a8
					}
				}
			}
			aOut := uint8(aSum / cnt)
			var rOut, gOut, bOut uint8
			if wSum > 0 {
				rOut = uint8(rSum / wSum)
				gOut = uint8(gSum / wSum)
				bOut = uint8(bSum / wSum)
			}
			dst.SetNRGBA(x, y, color.NRGBA{R: rOut, G: gOut, B: bOut, A: aOut})
		}
	}
	var out bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&out, dst); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func main() {
	inPath := flag.String("in", "", "input GLB from kiln assemble -exclude hero")
	outPath := flag.String("out", "", "output optimized outfit GLB")
	maxTex := flag.Int("tex", 512, "max texture dimension")
	neckCutY := flag.Float64("neck-cut", 1.385, "drop outfit_body triangles with any vertex Y > neck-cut (strips bald skull cap)")
	flag.Parse()
	if *inPath == "" || *outPath == "" {
		fmt.Fprintln(os.Stderr, "usage: pack_outfit -in raw.glb -out outfit.glb")
		os.Exit(1)
	}

	raw, err := os.ReadFile(*inPath)
	if err != nil {
		panic(err)
	}
	if len(raw) < 20 || binary.LittleEndian.Uint32(raw[0:4]) != 0x46546C67 {
		panic("not a GLB")
	}
	jsonLen := int(binary.LittleEndian.Uint32(raw[12:16]))
	var doc gltfDoc
	if err := json.Unmarshal(raw[20:20+jsonLen], &doc); err != nil {
		panic(err)
	}
	binStart := 20 + jsonLen
	binLen := int(binary.LittleEndian.Uint32(raw[binStart : binStart+4]))
	bin := raw[binStart+8 : binStart+8+binLen]

	// Compute world matrix of the root outfit node (node 0).
	parent := make([]int, len(doc.Nodes))
	for i := range parent {
		parent[i] = -1
	}
	for pi, n := range doc.Nodes {
		for _, ci := range n.Children {
			parent[ci] = pi
		}
	}
	worldOf := func(idx int) mat4 {
		var chain []int
		for cur := idx; cur >= 0; cur = parent[cur] {
			chain = append(chain, cur)
		}
		m := mat4Ident()
		for i := len(chain) - 1; i >= 0; i-- {
			m = mat4Mul(m, nodeLocalMat(doc.Nodes[chain[i]]))
		}
		return m
	}

	// Find the single mesh node.
	meshNodeIdx := -1
	for i, n := range doc.Nodes {
		if n.Mesh != nil {
			meshNodeIdx = i
			break
		}
	}
	if meshNodeIdx < 0 {
		panic("no mesh node")
	}
	// In glTF skinned assemblies from `kiln assemble`, the skinned mesh node sits at scene root
	// while node[0] ("outfit") carries the assembly part's pos/rot/scale transform applied via the skeleton.
	meshWorld := worldOf(0)
	srcMesh := doc.Meshes[*doc.Nodes[meshNodeIdx].Mesh]

	readAccessorBytes := func(accIdx int) ([]byte, gltfAccessor, int) {
		acc := doc.Accessors[accIdx]
		bv := doc.BufferViews[acc.BufferView]
		off := bv.ByteOffset + acc.ByteOffset
		return bin[off:], acc, bv.ByteStride
	}

	// Read shared vertex attributes from prim[0] (all prims in VRoid Body share the same vertex buffer,
	// or we read per-primitive if different).
	readVec3 := func(accIdx int) [][3]float32 {
		b, acc, stride := readAccessorBytes(accIdx)
		if stride == 0 {
			stride = 12
		}
		out := make([][3]float32, acc.Count)
		for i := 0; i < acc.Count; i++ {
			o := i * stride
			out[i] = [3]float32{
				math.Float32frombits(binary.LittleEndian.Uint32(b[o : o+4])),
				math.Float32frombits(binary.LittleEndian.Uint32(b[o+4 : o+8])),
				math.Float32frombits(binary.LittleEndian.Uint32(b[o+8 : o+12])),
			}
		}
		return out
	}
	readVec2 := func(accIdx int) [][2]float32 {
		b, acc, stride := readAccessorBytes(accIdx)
		if stride == 0 {
			stride = 8
		}
		out := make([][2]float32, acc.Count)
		for i := 0; i < acc.Count; i++ {
			o := i * stride
			out[i] = [2]float32{
				math.Float32frombits(binary.LittleEndian.Uint32(b[o : o+4])),
				math.Float32frombits(binary.LittleEndian.Uint32(b[o+4 : o+8])),
			}
		}
		return out
	}
	readVec4 := func(accIdx int) [][4]float32 {
		b, acc, stride := readAccessorBytes(accIdx)
		if stride == 0 {
			stride = 16
		}
		out := make([][4]float32, acc.Count)
		for i := 0; i < acc.Count; i++ {
			o := i * stride
			out[i] = [4]float32{
				math.Float32frombits(binary.LittleEndian.Uint32(b[o : o+4])),
				math.Float32frombits(binary.LittleEndian.Uint32(b[o+4 : o+8])),
				math.Float32frombits(binary.LittleEndian.Uint32(b[o+8 : o+12])),
				math.Float32frombits(binary.LittleEndian.Uint32(b[o+12 : o+16])),
			}
		}
		return out
	}
	readJoints := func(accIdx int) [][4]uint16 {
		b, acc, stride := readAccessorBytes(accIdx)
		out := make([][4]uint16, acc.Count)
		if acc.ComponentType == 5121 { // UNSIGNED_BYTE
			if stride == 0 {
				stride = 4
			}
			for i := 0; i < acc.Count; i++ {
				o := i * stride
				out[i] = [4]uint16{uint16(b[o]), uint16(b[o+1]), uint16(b[o+2]), uint16(b[o+3])}
			}
		} else { // UNSIGNED_SHORT
			if stride == 0 {
				stride = 8
			}
			for i := 0; i < acc.Count; i++ {
				o := i * stride
				out[i] = [4]uint16{
					binary.LittleEndian.Uint16(b[o : o+2]),
					binary.LittleEndian.Uint16(b[o+2 : o+4]),
					binary.LittleEndian.Uint16(b[o+4 : o+6]),
					binary.LittleEndian.Uint16(b[o+6 : o+8]),
				}
			}
		}
		return out
	}
	readIndices := func(accIdx int) []uint32 {
		b, acc, _ := readAccessorBytes(accIdx)
		out := make([]uint32, acc.Count)
		if acc.ComponentType == 5123 {
			for i := 0; i < acc.Count; i++ {
				out[i] = uint32(binary.LittleEndian.Uint16(b[i*2 : i*2+2]))
			}
		} else {
			for i := 0; i < acc.Count; i++ {
				out[i] = binary.LittleEndian.Uint32(b[i*4 : i*4+4])
			}
		}
		return out
	}

	// Group source primitives by baseColorTexture image index!
	// In VRoid models:
	//   - lowest maxY group (< 0.55) = outfit_shoes
	//   - tallest group (contains hands/neck) = outfit_body (clip triangles with any vertex world Y > neckCutY!)
	//   - middle group (dress/gown) = outfit_dress
	type primGroup struct {
		imgIdx int
		role   string
		pos    [][3]float32
		nrm    [][3]float32
		uv     [][2]float32
		jnt    [][4]uint16
		wgt    [][4]float32
		idx    []uint32
		maxY   float32
		minY   float32
	}
	groupsByImg := map[int]*primGroup{}
	var groupOrder []*primGroup

	getMatImgIdx := func(matIdx int) int {
		if matIdx < 0 || matIdx >= len(doc.Materials) {
			return -1
		}
		pbr, _ := doc.Materials[matIdx]["pbrMetallicRoughness"].(map[string]any)
		if pbr == nil {
			return -1
		}
		bct, _ := pbr["baseColorTexture"].(map[string]any)
		if bct == nil {
			return -1
		}
		ti := int(bct["index"].(float64))
		if ti < 0 || ti >= len(doc.Textures) {
			return -1
		}
		return int(doc.Textures[ti]["source"].(float64))
	}

	for _, p := range srcMesh.Primitives {
		if p.Material == nil || p.Indices == nil {
			continue
		}
		imgIdx := getMatImgIdx(*p.Material)
		pos := readVec3(p.Attributes["POSITION"])
		nrm := readVec3(p.Attributes["NORMAL"])
		uv := readVec2(p.Attributes["TEXCOORD_0"])
		jnt := readJoints(p.Attributes["JOINTS_0"])
		wgt := readVec4(p.Attributes["WEIGHTS_0"])
		idxs := readIndices(*p.Indices)

		// Transform positions & normals into hero world rest space!
		wPos := make([][3]float32, len(pos))
		wNrm := make([][3]float32, len(nrm))
		for i := range pos {
			wPos[i] = xformPoint(meshWorld, pos[i])
			wNrm[i] = xformDir(meshWorld, nrm[i])
		}

		g, ok := groupsByImg[imgIdx]
		if !ok {
			g = &primGroup{imgIdx: imgIdx, minY: 1e9, maxY: -1e9}
			groupsByImg[imgIdx] = g
			groupOrder = append(groupOrder, g)
		}
		// Compact only referenced vertices into g
		remap := map[uint32]uint32{}
		for t := 0; t+2 < len(idxs); t += 3 {
			i0, i1, i2 := idxs[t], idxs[t+1], idxs[t+2]
			for _, v := range [3]uint32{i0, i1, i2} {
				if wPos[v][1] < g.minY {
					g.minY = wPos[v][1]
				}
				if wPos[v][1] > g.maxY {
					g.maxY = wPos[v][1]
				}
				nv, exists := remap[v]
				if !exists {
					nv = uint32(len(g.pos))
					remap[v] = nv
					g.pos = append(g.pos, wPos[v])
					g.nrm = append(g.nrm, wNrm[v])
					g.uv = append(g.uv, uv[v])
					g.jnt = append(g.jnt, jnt[v])
					g.wgt = append(g.wgt, wgt[v])
				}
				g.idx = append(g.idx, nv)
			}
		}
	}

	// Classify groups cleanly: body (highest maxY > 1.40), shoes (lowest maxY < 0.65), dress (middle)
	for _, g := range groupOrder {
		switch {
		case g.maxY > 1.42:
			g.role = "outfit_body"
		case g.maxY < 0.65:
			g.role = "outfit_shoes"
		default:
			g.role = "outfit_dress"
		}
	}

	// On outfit_body, strip triangles above neckCutY (bald scalp cap) so hero's hair never gets poked!
	for _, g := range groupOrder {
		if g.role != "outfit_body" {
			continue
		}
		var kept []uint32
		for t := 0; t+2 < len(g.idx); t += 3 {
			i0, i1, i2 := g.idx[t], g.idx[t+1], g.idx[t+2]
			if float64(g.pos[i0][1]) > *neckCutY || float64(g.pos[i1][1]) > *neckCutY || float64(g.pos[i2][1]) > *neckCutY {
				continue
			}
			kept = append(kept, i0, i1, i2)
		}
		// Re-compact vertices so unused skull vertices are dropped
		var nPos [][3]float32
		var nNrm [][3]float32
		var nUV [][2]float32
		var nJnt [][4]uint16
		var nWgt [][4]float32
		var nIdx []uint32
		rm := map[uint32]uint32{}
		for _, old := range kept {
			nv, ok := rm[old]
			if !ok {
				nv = uint32(len(nPos))
				rm[old] = nv
				nPos = append(nPos, g.pos[old])
				nNrm = append(nNrm, g.nrm[old])
				nUV = append(nUV, g.uv[old])
				nJnt = append(nJnt, g.jnt[old])
				nWgt = append(nWgt, g.wgt[old])
			}
			nIdx = append(nIdx, nv)
		}
		g.pos, g.nrm, g.uv, g.jnt, g.wgt, g.idx = nPos, nNrm, nUV, nJnt, nWgt, nIdx
	}

	// Resolve every source skin joint index to the 18 canonical VRoid humanoid bones
	// plus 4 directional skirt spring-bone flaps (J_Sec_SkirtFront/Back/Left/Right),
	// matching pkg/toonchar/vrm_avatar.go's 25-bone rig.
	canonBones := []string{
		"J_Bip_C_Hips",
		"J_Bip_C_Spine",
		"J_Bip_C_Chest",
		"J_Bip_C_UpperChest",
		"J_Bip_C_Neck",
		"J_Bip_C_Head",
		"J_Bip_L_UpperArm",
		"J_Bip_L_LowerArm",
		"J_Bip_L_Hand",
		"J_Bip_R_UpperArm",
		"J_Bip_R_LowerArm",
		"J_Bip_R_Hand",
		"J_Bip_L_UpperLeg",
		"J_Bip_L_LowerLeg",
		"J_Bip_L_Foot",
		"J_Bip_R_UpperLeg",
		"J_Bip_R_LowerLeg",
		"J_Bip_R_Foot",
		"J_Sec_SkirtFront",
		"J_Sec_SkirtBack",
		"J_Sec_SkirtLeft",
		"J_Sec_SkirtRight",
	}
	canonIndex := map[string]uint16{}
	for i, name := range canonBones {
		canonIndex[name] = uint16(i)
	}
	nodeToCanon := make([]int, len(doc.Nodes))
	for i, n := range doc.Nodes {
		if ci, ok := canonIndex[n.Name]; ok {
			nodeToCanon[i] = int(ci)
		} else if strings.Contains(n.Name, "SkirtFront") {
			nodeToCanon[i] = 18
		} else if strings.Contains(n.Name, "SkirtBack") {
			nodeToCanon[i] = 19
		} else if strings.Contains(n.Name, "_L_SkirtSide") {
			nodeToCanon[i] = 20
		} else if strings.Contains(n.Name, "_R_SkirtSide") {
			nodeToCanon[i] = 21
		} else if strings.Contains(n.Name, "_L_TopsUpperArm") || strings.Contains(n.Name, "Roll_L_UpperArm") {
			nodeToCanon[i] = 6
		} else if strings.Contains(n.Name, "_R_TopsUpperArm") || strings.Contains(n.Name, "Roll_R_UpperArm") {
			nodeToCanon[i] = 9
		} else if strings.Contains(n.Name, "_L_UpperLeg") {
			nodeToCanon[i] = 12
		} else if strings.Contains(n.Name, "_R_UpperLeg") {
			nodeToCanon[i] = 15
		} else {
			nodeToCanon[i] = -1
		}
	}
	var skinJointToCanon []uint16
	if len(doc.Skins) > 0 {
		sk := doc.Skins[0]
		skinJointToCanon = make([]uint16, len(sk.Joints))
		for ji, nodeIdx := range sk.Joints {
			mapped := uint16(0) // default Hips
			cur := nodeIdx
			for hops := 0; cur >= 0 && cur < len(doc.Nodes) && hops < 64; hops++ {
				if c := nodeToCanon[cur]; c >= 0 {
					mapped = uint16(c)
					break
				}
				cur = parent[cur]
			}
			skinJointToCanon[ji] = mapped
		}
	}

	// Build clean output GLB with identity root + 18 canonical J_Bip_* joints (IBM = identity),
	// so both `kiln views` (rest pose 1:1) and `aether-game` (VRMAnimator) animate with zero stretch!
	var outBin bytes.Buffer
	var outBVs []gltfBufferView
	var outAccs []gltfAccessor

	appendBin := func(data []byte, target int) int {
		for outBin.Len()%4 != 0 {
			outBin.WriteByte(0)
		}
		off := outBin.Len()
		outBin.Write(data)
		idx := len(outBVs)
		outBVs = append(outBVs, gltfBufferView{
			Buffer:     0,
			ByteOffset: off,
			ByteLength: len(data),
			Target:     target,
		})
		return idx
	}

	var outImgs []map[string]any
	var outTexs []map[string]any
	var outMats []map[string]any
	var outPrims []gltfPrim

	for _, g := range groupOrder {
		if len(g.idx) == 0 {
			continue
		}
		// Remap vertex joints to the 18 canonical J_Bip_* indices and re-normalize weights.
		if len(skinJointToCanon) > 0 {
			for i := range g.jnt {
				var nj [4]uint16
				for k := 0; k < 4; k++ {
					if int(g.jnt[i][k]) < len(skinJointToCanon) {
						nj[k] = skinJointToCanon[g.jnt[i][k]]
					}
				}
				g.jnt[i] = nj
			}
		}
		// Downscale baseColor image to 512x512 PNG
		var texRef map[string]any
		if g.imgIdx >= 0 && g.imgIdx < len(doc.Images) {
			im := doc.Images[g.imgIdx]
			if bvi, ok := im["bufferView"].(float64); ok {
				bv := doc.BufferViews[int(bvi)]
				imgRaw := bin[bv.ByteOffset : bv.ByteOffset+bv.ByteLength]
				scaled, err := downscalePNG(imgRaw, *maxTex)
				if err != nil {
					panic(err)
				}
				imgBV := appendBin(scaled, 0)
				imgID := len(outImgs)
				outImgs = append(outImgs, map[string]any{
					"bufferView": imgBV,
					"mimeType":   "image/png",
				})
				texID := len(outTexs)
				outTexs = append(outTexs, map[string]any{
					"sampler": 0,
					"source":  imgID,
				})
				texRef = map[string]any{"index": texID}
			}
		}

		matID := len(outMats)
		pbr := map[string]any{
			"baseColorFactor": []float64{1, 1, 1, 1},
			"metallicFactor":  0.0,
			"roughnessFactor": 0.95,
		}
		if texRef != nil {
			pbr["baseColorTexture"] = texRef
		}
		outMats = append(outMats, map[string]any{
			"name":                 g.role,
			"pbrMetallicRoughness": pbr,
			"alphaMode":            "MASK",
			"alphaCutoff":          0.4,
			"doubleSided":          true,
		})

		// Pack POS, NRM, UV, JOINTS, WEIGHTS, INDICES
		pBuf := make([]byte, len(g.pos)*12)
		nBuf := make([]byte, len(g.nrm)*12)
		uBuf := make([]byte, len(g.uv)*8)
		jBuf := make([]byte, len(g.jnt)*8)
		wBuf := make([]byte, len(g.wgt)*16)
		minP := [3]float64{1e9, 1e9, 1e9}
		maxP := [3]float64{-1e9, -1e9, -1e9}
		for i := range g.pos {
			for k := 0; k < 3; k++ {
				v := float64(g.pos[i][k])
				if v < minP[k] {
					minP[k] = v
				}
				if v > maxP[k] {
					maxP[k] = v
				}
				binary.LittleEndian.PutUint32(pBuf[i*12+k*4:], math.Float32bits(g.pos[i][k]))
				binary.LittleEndian.PutUint32(nBuf[i*12+k*4:], math.Float32bits(g.nrm[i][k]))
			}
			binary.LittleEndian.PutUint32(uBuf[i*8:], math.Float32bits(g.uv[i][0]))
			binary.LittleEndian.PutUint32(uBuf[i*8+4:], math.Float32bits(g.uv[i][1]))
			for k := 0; k < 4; k++ {
				binary.LittleEndian.PutUint16(jBuf[i*8+k*2:], g.jnt[i][k])
				binary.LittleEndian.PutUint32(wBuf[i*16+k*4:], math.Float32bits(g.wgt[i][k]))
			}
		}
		iBuf := make([]byte, len(g.idx)*4)
		for i, id := range g.idx {
			binary.LittleEndian.PutUint32(iBuf[i*4:], id)
		}

		addAcc := func(bvIdx, compType, count int, typ string, minV, maxV []float64) int {
			id := len(outAccs)
			outAccs = append(outAccs, gltfAccessor{
				BufferView:    bvIdx,
				ComponentType: compType,
				Count:         count,
				Type:          typ,
				Min:           minV,
				Max:           maxV,
			})
			return id
		}

		pAcc := addAcc(appendBin(pBuf, 34962), 5126, len(g.pos), "VEC3", minP[:], maxP[:])
		nAcc := addAcc(appendBin(nBuf, 34962), 5126, len(g.nrm), "VEC3", nil, nil)
		uAcc := addAcc(appendBin(uBuf, 34962), 5126, len(g.uv), "VEC2", nil, nil)
		jAcc := addAcc(appendBin(jBuf, 34962), 5123, len(g.jnt), "VEC4", nil, nil)
		wAcc := addAcc(appendBin(wBuf, 34962), 5126, len(g.wgt), "VEC4", nil, nil)
		iAcc := addAcc(appendBin(iBuf, 34963), 5125, len(g.idx), "SCALAR", nil, nil)

		mID := matID
		iID := iAcc
		outPrims = append(outPrims, gltfPrim{
			Attributes: map[string]int{
				"POSITION":   pAcc,
				"NORMAL":     nAcc,
				"TEXCOORD_0": uAcc,
				"JOINTS_0":   jAcc,
				"WEIGHTS_0":  wAcc,
			},
			Indices:  &iID,
			Material: &mID,
			Mode:     4,
		})
	}

	// Emit 18 identity-rest canonical J_Bip_* joint nodes + 1 skinned mesh node with identity IBMs.
	// Node 0 = outfit mesh, Nodes 1..18 = J_Bip_C_Hips..J_Bip_R_Foot.
	meshIdx := 0
	skinIdx := 0
	outNodes := make([]gltfNode, 0, 1+len(canonBones))
	outNodes = append(outNodes, gltfNode{
		Name: "outfit",
		Mesh: &meshIdx,
		Skin: &skinIdx,
	})
	jointNodeIndices := make([]int, len(canonBones))
	for i, name := range canonBones {
		jointNodeIndices[i] = 1 + i
		outNodes = append(outNodes, gltfNode{Name: name})
	}
	ibmBuf := make([]byte, len(canonBones)*64)
	identMat := [16]float32{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}
	for i := range canonBones {
		for k := 0; k < 16; k++ {
			binary.LittleEndian.PutUint32(ibmBuf[i*64+k*4:], math.Float32bits(identMat[k]))
		}
	}
	ibmBV := appendBin(ibmBuf, 0)
	ibmAcc := len(outAccs)
	outAccs = append(outAccs, gltfAccessor{
		BufferView:    ibmBV,
		ComponentType: 5126,
		Count:         len(canonBones),
		Type:          "MAT4",
	})
	rootSceneNodes := make([]int, 1+len(canonBones))
	for i := range rootSceneNodes {
		rootSceneNodes[i] = i
	}
	outSkins := []gltfSkin{{
		Name:                "vroid_humanoid_18",
		Joints:              jointNodeIndices,
		InverseBindMatrices: &ibmAcc,
	}}

	outDoc := gltfDoc{
		Asset:     map[string]any{"version": "2.0", "generator": "kiln + aether pack_outfit"},
		Scene:     0,
		Scenes:    []map[string]any{{"nodes": rootSceneNodes}},
		Nodes:     outNodes,
		Meshes:    []gltfMesh{{Name: "outfit", Primitives: outPrims}},
		Skins:     outSkins,
		Materials: outMats,
		Textures:  outTexs,
		Images:    outImgs,
		Samplers: []map[string]any{{
			"magFilter": 9729,
			"minFilter": 9987,
			"wrapS":     10497,
			"wrapT":     10497,
		}},
		Accessors:   outAccs,
		BufferViews: outBVs,
		Buffers:     []map[string]any{{"byteLength": outBin.Len()}},
	}

	jsonBytes, err := json.Marshal(outDoc)
	if err != nil {
		panic(err)
	}
	for len(jsonBytes)%4 != 0 {
		jsonBytes = append(jsonBytes, ' ')
	}
	for outBin.Len()%4 != 0 {
		outBin.WriteByte(0)
	}

	totalLen := 12 + 8 + len(jsonBytes) + 8 + outBin.Len()
	var glb bytes.Buffer
	_ = binary.Write(&glb, binary.LittleEndian, uint32(0x46546C67))
	_ = binary.Write(&glb, binary.LittleEndian, uint32(2))
	_ = binary.Write(&glb, binary.LittleEndian, uint32(totalLen))
	_ = binary.Write(&glb, binary.LittleEndian, uint32(len(jsonBytes)))
	_ = binary.Write(&glb, binary.LittleEndian, uint32(0x4E4F534A))
	glb.Write(jsonBytes)
	_ = binary.Write(&glb, binary.LittleEndian, uint32(outBin.Len()))
	_ = binary.Write(&glb, binary.LittleEndian, uint32(0x004E4942))
	glb.Write(outBin.Bytes())

	if err := os.WriteFile(*outPath, glb.Bytes(), 0o644); err != nil {
		panic(err)
	}
	fmt.Printf("packed %s -> %s (%d KB, %d prims)\n", *inPath, *outPath, glb.Len()/1024, len(outPrims))
}
