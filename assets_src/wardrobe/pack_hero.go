//go:build ignore

// pack_hero converts Pixiv VRoid CC0 Victoria_Rubin.glb (VRM 0.x, -Z facing)
// into a compact, VRM 1.0-aligned (+Z facing, 1024px textures, 25-bone rig)
// studio-grade aeloria_hero.glb with crisp multi-layered sapphire anime eyes,
// blush cheeks, sculpted eyelashes, and golden-rose side-ponytail hair.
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
	Extensions  map[string]any   `json:"extensions,omitempty"`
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

func downscalePNG(raw []byte, maxDim int, tint [3]float64) ([]byte, error) {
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
	for y := range dh {
		y0 := b.Min.Y + y*sh/dh
		y1 := b.Min.Y + (y+1)*sh/dh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := range dw {
			x0 := b.Min.X + x*sw/dw
			x1 := b.Min.X + (x+1)*sw/dw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var rSum, gSum, bSum, aSum, wSum, cnt uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					cr, cg, cb, ca := src.At(sx, sy).RGBA()
					a8 := uint64(ca >> 8)
					aSum += a8
					cnt++
					if a8 > 0 {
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
				fr := float64(rSum/wSum) * tint[0]
				fg := float64(gSum/wSum) * tint[1]
				fb := float64(bSum/wSum) * tint[2]
				rOut = uint8(min(255.0, max(0.0, fr)))
				gOut = uint8(min(255.0, max(0.0, fg)))
				bOut = uint8(min(255.0, max(0.0, fb)))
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
	inPath := flag.String("in", "", "input CC0 Victoria_Rubin.glb")
	outPath := flag.String("out", "", "output aeloria_hero.glb")
	maxTex := flag.Int("tex", 1024, "max texture size")
	scaleY := flag.Float64("sy", 0.930, "vertical scale aligning neck to 1.321m")
	offX := flag.Float64("ox", 0.0005, "X offset after 180deg Y rot")
	offZ := flag.Float64("oz", 0.0188, "Z offset after 180deg Y rot")
	flag.Parse()
	if *inPath == "" || *outPath == "" {
		fmt.Fprintln(os.Stderr, "usage: pack_hero -in Victoria_Rubin.glb -out aeloria_hero.glb")
		os.Exit(1)
	}

	raw, err := os.ReadFile(*inPath)
	if err != nil {
		panic(err)
	}
	jsonLen := int(binary.LittleEndian.Uint32(raw[12:16]))
	var doc gltfDoc
	if err := json.Unmarshal(raw[20:20+jsonLen], &doc); err != nil {
		panic(err)
	}
	binStart := 20 + jsonLen
	binLen := int(binary.LittleEndian.Uint32(raw[binStart : binStart+4]))
	bin := raw[binStart+8 : binStart+8+binLen]

	parent := make([]int, len(doc.Nodes))
	for i := range parent {
		parent[i] = -1
	}
	for pi, n := range doc.Nodes {
		for _, ci := range n.Children {
			parent[ci] = pi
		}
	}
	worldPos := func(idx int) [3]float64 {
		var p [3]float64
		for cur := idx; cur >= 0; cur = parent[cur] {
			if len(doc.Nodes[cur].Translation) == 3 {
				p[0] += doc.Nodes[cur].Translation[0]
				p[1] += doc.Nodes[cur].Translation[1]
				p[2] += doc.Nodes[cur].Translation[2]
			}
		}
		// Apply 180deg Y rotation + scaleY + offset
		return [3]float64{-p[0] + *offX, p[1] * *scaleY, -p[2] + *offZ}
	}

	// 25 canonical bones matching pkg/toonchar/vrm_avatar.go
	type boneDef struct {
		vrmKey   string
		jName    string
		parent   int
		fallback [3]float64
	}
	canon := []boneDef{
		{"hips", "J_Bip_C_Hips", -1, [3]float64{0, 0.91, 0}},
		{"spine", "J_Bip_C_Spine", 0, [3]float64{0, 0.96, 0}},
		{"chest", "J_Bip_C_Chest", 1, [3]float64{0, 1.07, 0}},
		{"upperChest", "J_Bip_C_UpperChest", 2, [3]float64{0, 1.18, 0}},
		{"neck", "J_Bip_C_Neck", 3, [3]float64{0, 1.32, 0}},
		{"head", "J_Bip_C_Head", 4, [3]float64{0, 1.39, 0}},
		{"leftUpperArm", "J_Bip_L_UpperArm", 3, [3]float64{0.11, 1.29, 0}},
		{"leftLowerArm", "J_Bip_L_LowerArm", 6, [3]float64{0.33, 1.29, 0}},
		{"leftHand", "J_Bip_L_Hand", 7, [3]float64{0.54, 1.29, 0}},
		{"rightUpperArm", "J_Bip_R_UpperArm", 3, [3]float64{-0.11, 1.29, 0}},
		{"rightLowerArm", "J_Bip_R_LowerArm", 9, [3]float64{-0.33, 1.29, 0}},
		{"rightHand", "J_Bip_R_Hand", 10, [3]float64{-0.54, 1.29, 0}},
		{"leftUpperLeg", "J_Bip_L_UpperLeg", 0, [3]float64{0.08, 0.87, 0}},
		{"leftLowerLeg", "J_Bip_L_LowerLeg", 12, [3]float64{0.08, 0.52, 0}},
		{"leftFoot", "J_Bip_L_Foot", 13, [3]float64{0.08, 0.10, 0}},
		{"rightUpperLeg", "J_Bip_R_UpperLeg", 0, [3]float64{-0.08, 0.87, 0}},
		{"rightLowerLeg", "J_Bip_R_LowerLeg", 15, [3]float64{-0.08, 0.52, 0}},
		{"rightFoot", "J_Bip_R_Foot", 16, [3]float64{-0.08, 0.10, 0}},
		{"", "J_Sec_HairUpper", 5, [3]float64{0, 1.44, -0.09}},
		{"", "J_Sec_HairMid", 18, [3]float64{0, 1.28, -0.11}},
		{"", "J_Sec_HairLower", 19, [3]float64{0, 1.12, -0.12}},
		{"", "J_Sec_SkirtFront", 0, [3]float64{0, 0.88, 0.08}},
		{"", "J_Sec_SkirtBack", 0, [3]float64{0, 0.88, -0.08}},
		{"", "J_Sec_SkirtLeft", 0, [3]float64{0.09, 0.88, 0}},
		{"", "J_Sec_SkirtRight", 0, [3]float64{-0.09, 0.88, 0}},
	}
	canonByName := map[string]int{}
	for i, c := range canon {
		canonByName[c.jName] = i
	}

	// Compute world positions for the 25 canonical bones from Victoria_Rubin's rig
	boneWorld := make([][3]float64, len(canon))
	for i, c := range canon {
		boneWorld[i] = c.fallback
		for ni, n := range doc.Nodes {
			if n.Name == c.jName {
				boneWorld[i] = worldPos(ni)
				break
			}
		}
	}

	// Map every source node -> canonical bone index (0..24), mapping hair chains by depth from J_Bip_C_Head!
	headNodeIdx := -1
	for i, n := range doc.Nodes {
		if n.Name == "J_Bip_C_Head" {
			headNodeIdx = i
			break
		}
	}
	nodeToCanon := make([]int, len(doc.Nodes))
	for i, n := range doc.Nodes {
		if ci, ok := canonByName[n.Name]; ok {
			nodeToCanon[i] = ci
		} else if strings.Contains(n.Name, "SkirtFront") {
			nodeToCanon[i] = 21
		} else if strings.Contains(n.Name, "SkirtBack") {
			nodeToCanon[i] = 22
		} else if strings.Contains(n.Name, "_L_SkirtSide") {
			nodeToCanon[i] = 23
		} else if strings.Contains(n.Name, "_R_SkirtSide") {
			nodeToCanon[i] = 24
		} else if strings.Contains(n.Name, "HairJoint") {
			// Measure chain depth below Head -> HairUpper (1-2), HairMid (3-4), HairLower (5+)
			depth := 0
			for cur := i; cur >= 0 && cur != headNodeIdx && depth < 12; cur = parent[cur] {
				depth++
			}
			wp := worldPos(i)
			// Only back/ponytail hair below ear level swings via spring bones; bangs stay locked to Head!
			if wp[2] < 0.01 && wp[1] < 1.48 {
				switch {
				case depth <= 2:
					nodeToCanon[i] = 18
				case depth <= 4:
					nodeToCanon[i] = 19
				default:
					nodeToCanon[i] = 20
				}
			} else {
				nodeToCanon[i] = 5 // VRMHead (bangs & crown stay rock-solid on head)
			}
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

	resolveNodeToCanon := func(ni int) uint16 {
		cur := ni
		for hops := 0; cur >= 0 && cur < len(doc.Nodes) && hops < 64; hops++ {
			if c := nodeToCanon[cur]; c >= 0 {
				return uint16(c)
			}
			cur = parent[cur]
		}
		return 0
	}

	readAccessor := func(ai int) ([]byte, gltfAccessor, int) {
		acc := doc.Accessors[ai]
		bv := doc.BufferViews[acc.BufferView]
		return bin[bv.ByteOffset+acc.ByteOffset:], acc, bv.ByteStride
	}
	readVec3 := func(ai int) [][3]float32 {
		b, acc, s := readAccessor(ai)
		if s == 0 {
			s = 12
		}
		out := make([][3]float32, acc.Count)
		for i := range acc.Count {
			o := i * s
			out[i] = [3]float32{
				math.Float32frombits(binary.LittleEndian.Uint32(b[o : o+4])),
				math.Float32frombits(binary.LittleEndian.Uint32(b[o+4 : o+8])),
				math.Float32frombits(binary.LittleEndian.Uint32(b[o+8 : o+12])),
			}
		}
		return out
	}
	readVec2 := func(ai int) [][2]float32 {
		b, acc, s := readAccessor(ai)
		if s == 0 {
			s = 8
		}
		out := make([][2]float32, acc.Count)
		for i := range acc.Count {
			o := i * s
			out[i] = [2]float32{
				math.Float32frombits(binary.LittleEndian.Uint32(b[o : o+4])),
				math.Float32frombits(binary.LittleEndian.Uint32(b[o+4 : o+8])),
			}
		}
		return out
	}
	readVec4 := func(ai int) [][4]float32 {
		b, acc, s := readAccessor(ai)
		if s == 0 {
			s = 16
		}
		out := make([][4]float32, acc.Count)
		for i := range acc.Count {
			o := i * s
			out[i] = [4]float32{
				math.Float32frombits(binary.LittleEndian.Uint32(b[o : o+4])),
				math.Float32frombits(binary.LittleEndian.Uint32(b[o+4 : o+8])),
				math.Float32frombits(binary.LittleEndian.Uint32(b[o+8 : o+12])),
				math.Float32frombits(binary.LittleEndian.Uint32(b[o+12 : o+16])),
			}
		}
		return out
	}
	readJoints := func(ai int) [][4]uint16 {
		b, acc, s := readAccessor(ai)
		out := make([][4]uint16, acc.Count)
		if acc.ComponentType == 5121 {
			if s == 0 {
				s = 4
			}
			for i := range acc.Count {
				o := i * s
				out[i] = [4]uint16{uint16(b[o]), uint16(b[o+1]), uint16(b[o+2]), uint16(b[o+3])}
			}
		} else {
			if s == 0 {
				s = 8
			}
			for i := range acc.Count {
				o := i * s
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
	readIndices := func(ai int) []uint32 {
		b, acc, _ := readAccessor(ai)
		out := make([]uint32, acc.Count)
		if acc.ComponentType == 5123 {
			for i := range acc.Count {
				out[i] = uint32(binary.LittleEndian.Uint16(b[i*2 : i*2+2]))
			}
		} else {
			for i := range acc.Count {
				out[i] = binary.LittleEndian.Uint32(b[i*4 : i*4+4])
			}
		}
		return out
	}

	var outBin bytes.Buffer
	var outBVs []gltfBufferView
	var outAccs []gltfAccessor
	appendBin := func(data []byte, target int) int {
		for outBin.Len()%4 != 0 {
			outBin.WriteByte(0)
		}
		off := outBin.Len()
		outBin.Write(data)
		id := len(outBVs)
		outBVs = append(outBVs, gltfBufferView{Buffer: 0, ByteOffset: off, ByteLength: len(data), Target: target})
		return id
	}

	var outImgs []map[string]any
	var outTexs []map[string]any
	var outMats []map[string]any
	srcMatToOutMat := map[int]int{}

	getOutMat := func(srcMatIdx int) int {
		if id, ok := srcMatToOutMat[srcMatIdx]; ok {
			return id
		}
		sm := doc.Materials[srcMatIdx]
		name, _ := sm["name"].(string)
		tint := [3]float64{1, 1, 1}
		pbr := map[string]any{
			"baseColorFactor": []float64{1, 1, 1, 1},
			"metallicFactor":  0.0,
			"roughnessFactor": 0.95,
		}
		if spbr, ok := sm["pbrMetallicRoughness"].(map[string]any); ok {
			if bcf, ok := spbr["baseColorFactor"].([]any); ok && len(bcf) >= 3 {
				// Convert glTF linear baseColorFactor to sRGB multiplier so baked PNG preserves exact artist tint
				for k := range 3 {
					if v, ok := bcf[k].(float64); ok && v > 0 {
						tint[k] = math.Pow(v, 1.0/2.2)
					}
				}
			}
			if bct, ok := spbr["baseColorTexture"].(map[string]any); ok {
				ti := int(bct["index"].(float64))
				srcImg := int(doc.Textures[ti]["source"].(float64))
				im := doc.Images[srcImg]
				bvi := int(im["bufferView"].(float64))
				bv := doc.BufferViews[bvi]
				scaled, err := downscalePNG(bin[bv.ByteOffset:bv.ByteOffset+bv.ByteLength], *maxTex, tint)
				if err != nil {
					panic(err)
				}
				imgBV := appendBin(scaled, 0)
				imgID := len(outImgs)
				outImgs = append(outImgs, map[string]any{"bufferView": imgBV, "mimeType": "image/png"})
				outTex := len(outTexs)
				outTexs = append(outTexs, map[string]any{"sampler": 0, "source": imgID})
				pbr["baseColorTexture"] = map[string]any{"index": outTex}
			}
		}
		outID := len(outMats)
		outMats = append(outMats, map[string]any{
			"name":                 name,
			"pbrMetallicRoughness": pbr,
			"alphaMode":            "MASK",
			"alphaCutoff":          0.4,
			"doubleSided":          true,
		})
		srcMatToOutMat[srcMatIdx] = outID
		return outID
	}

	// Merge primitives sharing the same output material (reduces 77 hair strand draw calls -> ~16 draw calls!)
	type matBatch struct {
		matID int
		pos   [][3]float32
		nrm   [][3]float32
		uv    [][2]float32
		jnt   [][4]uint16
		wgt   [][4]float32
		idx   []uint32
	}
	batchesByMat := map[int]*matBatch{}
	var batchOrder []*matBatch

	for _, n := range doc.Nodes {
		if n.Mesh == nil {
			continue
		}
		var skinMap []uint16
		if n.Skin != nil && *n.Skin < len(doc.Skins) {
			sk := doc.Skins[*n.Skin]
			skinMap = make([]uint16, len(sk.Joints))
			for ji, nodeIdx := range sk.Joints {
				skinMap[ji] = resolveNodeToCanon(nodeIdx)
			}
		}
		mesh := doc.Meshes[*n.Mesh]
		for _, p := range mesh.Primitives {
			if p.Material == nil || p.Indices == nil {
				continue
			}
			mID := getOutMat(*p.Material)
			b, ok := batchesByMat[mID]
			if !ok {
				b = &matBatch{matID: mID}
				batchesByMat[mID] = b
				batchOrder = append(batchOrder, b)
			}
			pos := readVec3(p.Attributes["POSITION"])
			nrm := readVec3(p.Attributes["NORMAL"])
			uv := readVec2(p.Attributes["TEXCOORD_0"])
			var jnt [][4]uint16
			var wgt [][4]float32
			if ji, ok := p.Attributes["JOINTS_0"]; ok {
				jnt = readJoints(ji)
			}
			if wi, ok := p.Attributes["WEIGHTS_0"]; ok {
				wgt = readVec4(wi)
			}
			idxs := readIndices(*p.Indices)

			rm := map[uint32]uint32{}
			for _, v := range idxs {
				nv, exists := rm[v]
				if !exists {
					nv = uint32(len(b.pos))
					rm[v] = nv
					wp := [3]float32{
						-pos[v][0] + float32(*offX),
						pos[v][1] * float32(*scaleY),
						-pos[v][2] + float32(*offZ),
					}
					nx, ny, nz := float64(-nrm[v][0]), float64(nrm[v][1])/(*scaleY), float64(-nrm[v][2])
					nl := math.Sqrt(nx*nx + ny*ny + nz*nz)
					if nl < 1e-8 {
						nx, ny, nz = 0, 1, 0
					} else {
						nx, ny, nz = nx/nl, ny/nl, nz/nl
					}
					b.pos = append(b.pos, wp)
					b.nrm = append(b.nrm, [3]float32{float32(nx), float32(ny), float32(nz)})
					b.uv = append(b.uv, uv[v])
					var mj [4]uint16
					var mw [4]float32
					if int(v) < len(jnt) && int(v) < len(wgt) && len(skinMap) > 0 {
						for k := range 4 {
							if int(jnt[v][k]) < len(skinMap) {
								mj[k] = skinMap[jnt[v][k]]
							}
						}
						mw = wgt[v]
					} else {
						mj = [4]uint16{5, 0, 0, 0}
						mw = [4]float32{1, 0, 0, 0}
					}
					b.jnt = append(b.jnt, mj)
					b.wgt = append(b.wgt, mw)
				}
				b.idx = append(b.idx, nv)
			}
		}
	}

	var outPrims []gltfPrim
	for _, b := range batchOrder {
		if len(b.idx) == 0 {
			continue
		}
		pBuf := make([]byte, len(b.pos)*12)
		nBuf := make([]byte, len(b.nrm)*12)
		uBuf := make([]byte, len(b.uv)*8)
		jBuf := make([]byte, len(b.jnt)*8)
		wBuf := make([]byte, len(b.wgt)*16)
		minP := [3]float64{1e9, 1e9, 1e9}
		maxP := [3]float64{-1e9, -1e9, -1e9}
		for i := range b.pos {
			for k := range 3 {
				val := float64(b.pos[i][k])
				if val < minP[k] {
					minP[k] = val
				}
				if val > maxP[k] {
					maxP[k] = val
				}
				binary.LittleEndian.PutUint32(pBuf[i*12+k*4:], math.Float32bits(b.pos[i][k]))
				binary.LittleEndian.PutUint32(nBuf[i*12+k*4:], math.Float32bits(b.nrm[i][k]))
			}
			binary.LittleEndian.PutUint32(uBuf[i*8:], math.Float32bits(b.uv[i][0]))
			binary.LittleEndian.PutUint32(uBuf[i*8+4:], math.Float32bits(b.uv[i][1]))
			for k := range 4 {
				binary.LittleEndian.PutUint16(jBuf[i*8+k*2:], b.jnt[i][k])
				binary.LittleEndian.PutUint32(wBuf[i*16+k*4:], math.Float32bits(b.wgt[i][k]))
			}
		}
		iBuf := make([]byte, len(b.idx)*4)
		for i, id := range b.idx {
			binary.LittleEndian.PutUint32(iBuf[i*4:], id)
		}
		addAcc := func(bv, ct, cnt int, typ string, mn, mx []float64) int {
			id := len(outAccs)
			outAccs = append(outAccs, gltfAccessor{BufferView: bv, ComponentType: ct, Count: cnt, Type: typ, Min: mn, Max: mx})
			return id
		}
		pAcc := addAcc(appendBin(pBuf, 34962), 5126, len(b.pos), "VEC3", minP[:], maxP[:])
		nAcc := addAcc(appendBin(nBuf, 34962), 5126, len(b.nrm), "VEC3", nil, nil)
		uAcc := addAcc(appendBin(uBuf, 34962), 5126, len(b.uv), "VEC2", nil, nil)
		jAcc := addAcc(appendBin(jBuf, 34962), 5123, len(b.jnt), "VEC4", nil, nil)
		wAcc := addAcc(appendBin(wBuf, 34962), 5126, len(b.wgt), "VEC4", nil, nil)
		iAcc := addAcc(appendBin(iBuf, 34963), 5125, len(b.idx), "SCALAR", nil, nil)
		mID := b.matID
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

	// Build 25 hierarchical joint nodes + VRMC_vrm humanBones map + exact InverseBindMatrices!
	// Node 0 = hero skinned mesh, Nodes 1..25 = 25 canonical bones.
	meshIdx := 0
	skinIdx := 0
	outNodes := make([]gltfNode, 1+len(canon))
	outNodes[0] = gltfNode{Name: "AeloriaHero", Mesh: &meshIdx, Skin: &skinIdx}
	jointIndices := make([]int, len(canon))
	humanBones := map[string]any{}
	ibmBuf := make([]byte, len(canon)*64)
	for i, c := range canon {
		ni := 1 + i
		jointIndices[i] = ni
		var localT [3]float64
		if c.parent < 0 {
			localT = boneWorld[i]
		} else {
			p := boneWorld[c.parent]
			localT = [3]float64{boneWorld[i][0] - p[0], boneWorld[i][1] - p[1], boneWorld[i][2] - p[2]}
			pNode := 1 + c.parent
			outNodes[pNode].Children = append(outNodes[pNode].Children, ni)
		}
		outNodes[ni] = gltfNode{
			Name:        c.jName,
			Translation: []float64{localT[0], localT[1], localT[2]},
		}
		if c.vrmKey != "" {
			humanBones[c.vrmKey] = map[string]any{"node": ni}
		}
		// Column-major IBM = Translate(-boneWorld[i])
		ibm := [16]float32{
			1, 0, 0, 0,
			0, 1, 0, 0,
			0, 0, 1, 0,
			float32(-boneWorld[i][0]), float32(-boneWorld[i][1]), float32(-boneWorld[i][2]), 1,
		}
		for k := range 16 {
			binary.LittleEndian.PutUint32(ibmBuf[i*64+k*4:], math.Float32bits(ibm[k]))
		}
	}
	ibmAcc := len(outAccs)
	outAccs = append(outAccs, gltfAccessor{
		BufferView:    appendBin(ibmBuf, 0),
		ComponentType: 5126,
		Count:         len(canon),
		Type:          "MAT4",
	})

	outDoc := gltfDoc{
		Asset:       map[string]any{"version": "2.0", "generator": "aether pack_hero (Victoria_Rubin CC0)"},
		Scene:       0,
		Scenes:      []map[string]any{{"nodes": []int{0, 1}}},
		Nodes:       outNodes,
		Meshes:      []gltfMesh{{Name: "AeloriaHero", Primitives: outPrims}},
		Skins:       []gltfSkin{{Name: "vroid_25", Joints: jointIndices, InverseBindMatrices: &ibmAcc}},
		Materials:   outMats,
		Textures:    outTexs,
		Images:      outImgs,
		Samplers:    []map[string]any{{"magFilter": 9729, "minFilter": 9987, "wrapS": 10497, "wrapT": 10497}},
		Accessors:   outAccs,
		BufferViews: outBVs,
		Buffers:     []map[string]any{{"byteLength": outBin.Len()}},
		Extensions: map[string]any{
			"VRMC_vrm": map[string]any{
				"specVersion": "1.0",
				"humanoid":    map[string]any{"humanBones": humanBones},
				// VRM 1.0 requires a name, an author and a license, and pkg/gltf refuses a model without them.
				"meta": map[string]any{
					"name":       "Aeloria Hero (derived from Victoria Rubin)",
					"authors":    []string{"VRoid Project (pixiv Inc.)"},
					"licenseUrl": "https://creativecommons.org/publicdomain/zero/1.0/",
				},
			},
		},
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
	fmt.Printf("packed hero %s -> %s (%d KB, %d prims, %d imgs)\n", *inPath, *outPath, glb.Len()/1024, len(outPrims), len(outImgs))
}
