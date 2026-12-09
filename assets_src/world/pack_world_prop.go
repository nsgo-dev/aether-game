//go:build ignore

// pack_world_prop takes any CC0 glTF/GLB world prop (via `kiln assemble` into a raw GLB),
// bakes all node transforms, grounds minY=0, centers XZ=0, scales to a target height,
// merges primitives by material, and compresses embedded baseColor textures cleanly to 512px PNG.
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

type gDoc struct {
	Asset       map[string]any   `json:"asset"`
	Scene       int              `json:"scene"`
	Scenes      []map[string]any `json:"scenes"`
	Nodes       []gNode          `json:"nodes"`
	Meshes      []gMesh          `json:"meshes"`
	Materials   []map[string]any `json:"materials"`
	Textures    []map[string]any `json:"textures,omitempty"`
	Images      []map[string]any `json:"images,omitempty"`
	Samplers    []map[string]any `json:"samplers,omitempty"`
	Accessors   []gAccessor      `json:"accessors"`
	BufferViews []gBV            `json:"bufferViews"`
	Buffers     []map[string]any `json:"buffers"`
}

type gNode struct {
	Name        string    `json:"name,omitempty"`
	Children    []int     `json:"children,omitempty"`
	Mesh        *int      `json:"mesh,omitempty"`
	Translation []float64 `json:"translation,omitempty"`
	Rotation    []float64 `json:"rotation,omitempty"`
	Scale       []float64 `json:"scale,omitempty"`
	Matrix      []float64 `json:"matrix,omitempty"`
}

type gMesh struct {
	Name       string  `json:"name,omitempty"`
	Primitives []gPrim `json:"primitives"`
}

type gPrim struct {
	Attributes map[string]int `json:"attributes"`
	Indices    *int           `json:"indices,omitempty"`
	Material   *int           `json:"material,omitempty"`
	Mode       int            `json:"mode,omitempty"`
}

type gAccessor struct {
	BufferView    int       `json:"bufferView"`
	ByteOffset    int       `json:"byteOffset,omitempty"`
	ComponentType int       `json:"componentType"`
	Count         int       `json:"count"`
	Type          string    `json:"type"`
	Min           []float64 `json:"min,omitempty"`
	Max           []float64 `json:"max,omitempty"`
}

type gBV struct {
	Buffer     int `json:"buffer"`
	ByteOffset int `json:"byteOffset"`
	ByteLength int `json:"byteLength"`
	ByteStride int `json:"byteStride,omitempty"`
	Target     int `json:"target,omitempty"`
}

type m4 [16]float64

func m4Ident() m4 { return m4{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1} }
func m4Mul(a, b m4) m4 {
	var r m4
	for c := range 4 {
		for row := range 4 {
			var s float64
			for k := range 4 {
				s += a[k*4+row] * b[c*4+k]
			}
			r[c*4+row] = s
		}
	}
	return r
}
func nodeM4(n gNode) m4 {
	if len(n.Matrix) == 16 {
		var r m4
		copy(r[:], n.Matrix)
		return r
	}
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
	return m4{
		(1 - 2*(yy+zz)) * sx, (2 * (xy + wz)) * sx, (2 * (xz - wy)) * sx, 0,
		(2 * (xy - wz)) * sy, (1 - 2*(xx+zz)) * sy, (2 * (yz + wx)) * sy, 0,
		(2 * (xz + wy)) * sz, (2 * (yz - wx)) * sz, (1 - 2*(xx+yy)) * sz, 0,
		tx, ty, tz, 1,
	}
}
func xfPt(m m4, p [3]float32) [3]float32 {
	x, y, z := float64(p[0]), float64(p[1]), float64(p[2])
	return [3]float32{
		float32(m[0]*x + m[4]*y + m[8]*z + m[12]),
		float32(m[1]*x + m[5]*y + m[9]*z + m[13]),
		float32(m[2]*x + m[6]*y + m[10]*z + m[14]),
	}
}
func xfDir(m m4, d [3]float32) [3]float32 {
	x, y, z := float64(d[0]), float64(d[1]), float64(d[2])
	nx := m[0]*x + m[4]*y + m[8]*z
	ny := m[1]*x + m[5]*y + m[9]*z
	nz := m[2]*x + m[6]*y + m[10]*z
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
	inPath := flag.String("in", "", "input raw GLB")
	outPath := flag.String("out", "", "output compact grounded GLB")
	maxTex := flag.Int("tex", 512, "max texture size")
	targetH := flag.Float64("height", 0, "normalize height to meters (0 = keep native scale)")
	exclude := flag.String("exclude", "", "comma-separated node name substrings to skip")
	flag.Parse()
	if *inPath == "" || *outPath == "" {
		fmt.Fprintln(os.Stderr, "usage: pack_world_prop -in raw.glb -out prop.glb [-height 4.0]")
		os.Exit(1)
	}
	raw, err := os.ReadFile(*inPath)
	if err != nil {
		panic(err)
	}
	jsonLen := int(binary.LittleEndian.Uint32(raw[12:16]))
	var doc gDoc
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
	worldOf := func(idx int) m4 {
		var chain []int
		for cur := idx; cur >= 0; cur = parent[cur] {
			chain = append(chain, cur)
		}
		m := m4Ident()
		for i := len(chain) - 1; i >= 0; i-- {
			m = m4Mul(m, nodeM4(doc.Nodes[chain[i]]))
		}
		return m
	}

	readAcc := func(ai int) ([]byte, gAccessor, int) {
		acc := doc.Accessors[ai]
		bv := doc.BufferViews[acc.BufferView]
		return bin[bv.ByteOffset+acc.ByteOffset:], acc, bv.ByteStride
	}
	readV3 := func(ai int) [][3]float32 {
		b, acc, s := readAcc(ai)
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
	readV2 := func(ai int) [][2]float32 {
		b, acc, s := readAcc(ai)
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
	readIdx := func(ai int) []uint32 {
		b, acc, _ := readAcc(ai)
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

	type batch struct {
		srcMat int
		pos    [][3]float32
		nrm    [][3]float32
		uv     [][2]float32
		idx    []uint32
	}
	batches := map[int]*batch{}
	var order []*batch
	gMin := [3]float64{1e9, 1e9, 1e9}
	gMax := [3]float64{-1e9, -1e9, -1e9}

	var excl []string
	if *exclude != "" {
		for _, s := range strings.Split(*exclude, ",") {
			if t := strings.ToLower(strings.TrimSpace(s)); t != "" {
				excl = append(excl, t)
			}
		}
	}
	isExcluded := func(idx int) bool {
		for cur := idx; cur >= 0; cur = parent[cur] {
			ln := strings.ToLower(doc.Nodes[cur].Name)
			for _, sub := range excl {
				if strings.Contains(ln, sub) {
					return true
				}
			}
		}
		return false
	}

	for ni, n := range doc.Nodes {
		if n.Mesh == nil || isExcluded(ni) {
			continue
		}
		wm := worldOf(ni)
		mesh := doc.Meshes[*n.Mesh]
		for _, p := range mesh.Primitives {
			mi := -1
			if p.Material != nil {
				mi = *p.Material
			}
			b, ok := batches[mi]
			if !ok {
				b = &batch{srcMat: mi}
				batches[mi] = b
				order = append(order, b)
			}
			pos := readV3(p.Attributes["POSITION"])
			var nrm [][3]float32
			if na, ok := p.Attributes["NORMAL"]; ok {
				nrm = readV3(na)
			}
			var uv [][2]float32
			if ua, ok := p.Attributes["TEXCOORD_0"]; ok {
				uv = readV2(ua)
			}
			var idxs []uint32
			if p.Indices != nil {
				idxs = readIdx(*p.Indices)
			} else {
				idxs = make([]uint32, len(pos))
				for i := range pos {
					idxs[i] = uint32(i)
				}
			}
			base := uint32(len(b.pos))
			for i, pt := range pos {
				wp := xfPt(wm, pt)
				for k := range 3 {
					if float64(wp[k]) < gMin[k] {
						gMin[k] = float64(wp[k])
					}
					if float64(wp[k]) > gMax[k] {
						gMax[k] = float64(wp[k])
					}
				}
				b.pos = append(b.pos, wp)
				if i < len(nrm) {
					b.nrm = append(b.nrm, xfDir(wm, nrm[i]))
				} else {
					b.nrm = append(b.nrm, [3]float32{0, 1, 0})
				}
				if i < len(uv) {
					b.uv = append(b.uv, uv[i])
				} else {
					b.uv = append(b.uv, [2]float32{})
				}
			}
			for _, id := range idxs {
				b.idx = append(b.idx, base+id)
			}
		}
	}

	cx := (gMin[0] + gMax[0]) * 0.5
	cz := (gMin[2] + gMax[2]) * 0.5
	minY := gMin[1]
	h := gMax[1] - gMin[1]
	sc := 1.0
	if *targetH > 0 && h > 1e-4 {
		sc = *targetH / h
	}

	var outBin bytes.Buffer
	var outBVs []gBV
	var outAccs []gAccessor
	appendBin := func(data []byte, target int) int {
		for outBin.Len()%4 != 0 {
			outBin.WriteByte(0)
		}
		off := outBin.Len()
		outBin.Write(data)
		id := len(outBVs)
		outBVs = append(outBVs, gBV{Buffer: 0, ByteOffset: off, ByteLength: len(data), Target: target})
		return id
	}

	var outImgs, outTexs, outMats []map[string]any
	srcImgToTex := map[int]int{}
	var outPrims []gPrim

	for _, b := range order {
		if len(b.idx) == 0 {
			continue
		}
		matID := len(outMats)
		matDef := map[string]any{
			"name": fmt.Sprintf("mat_%d", matID),
			"pbrMetallicRoughness": map[string]any{
				"baseColorFactor": []float64{1, 1, 1, 1},
				"metallicFactor":  0.0,
				"roughnessFactor": 0.9,
			},
			"doubleSided": true,
		}
		if b.srcMat >= 0 && b.srcMat < len(doc.Materials) {
			sm := doc.Materials[b.srcMat]
			if nm, ok := sm["name"].(string); ok && nm != "" {
				matDef["name"] = nm
			}
			if am, ok := sm["alphaMode"].(string); ok && am != "" {
				matDef["alphaMode"] = am
			}
			if ac, ok := sm["alphaCutoff"].(float64); ok {
				matDef["alphaCutoff"] = ac
			}
			if spbr, ok := sm["pbrMetallicRoughness"].(map[string]any); ok {
				pbr := matDef["pbrMetallicRoughness"].(map[string]any)
				if bcf, ok := spbr["baseColorFactor"]; ok {
					pbr["baseColorFactor"] = bcf
				}
				if bct, ok := spbr["baseColorTexture"].(map[string]any); ok {
					ti := int(bct["index"].(float64))
					srcImg := int(doc.Textures[ti]["source"].(float64))
					ot, exists := srcImgToTex[srcImg]
					if !exists {
						im := doc.Images[srcImg]
						bvi := int(im["bufferView"].(float64))
						bv := doc.BufferViews[bvi]
						scaled, err := downscalePNG(bin[bv.ByteOffset:bv.ByteOffset+bv.ByteLength], *maxTex)
						if err != nil {
							panic(err)
						}
						imgID := len(outImgs)
						outImgs = append(outImgs, map[string]any{"bufferView": appendBin(scaled, 0), "mimeType": "image/png"})
						ot = len(outTexs)
						outTexs = append(outTexs, map[string]any{"sampler": 0, "source": imgID})
						srcImgToTex[srcImg] = ot
					}
					pbr["baseColorTexture"] = map[string]any{"index": ot}
				}
			}
		}
		outMats = append(outMats, matDef)

		pBuf := make([]byte, len(b.pos)*12)
		nBuf := make([]byte, len(b.nrm)*12)
		uBuf := make([]byte, len(b.uv)*8)
		minP := [3]float64{1e9, 1e9, 1e9}
		maxP := [3]float64{-1e9, -1e9, -1e9}
		for i := range b.pos {
			p := [3]float32{
				float32((float64(b.pos[i][0]) - cx) * sc),
				float32((float64(b.pos[i][1]) - minY) * sc),
				float32((float64(b.pos[i][2]) - cz) * sc),
			}
			for k := range 3 {
				if float64(p[k]) < minP[k] {
					minP[k] = float64(p[k])
				}
				if float64(p[k]) > maxP[k] {
					maxP[k] = float64(p[k])
				}
				binary.LittleEndian.PutUint32(pBuf[i*12+k*4:], math.Float32bits(p[k]))
				binary.LittleEndian.PutUint32(nBuf[i*12+k*4:], math.Float32bits(b.nrm[i][k]))
			}
			binary.LittleEndian.PutUint32(uBuf[i*8:], math.Float32bits(b.uv[i][0]))
			binary.LittleEndian.PutUint32(uBuf[i*8+4:], math.Float32bits(b.uv[i][1]))
		}
		iBuf := make([]byte, len(b.idx)*4)
		for i, id := range b.idx {
			binary.LittleEndian.PutUint32(iBuf[i*4:], id)
		}
		addAcc := func(bv, ct, cnt int, typ string, mn, mx []float64) int {
			id := len(outAccs)
			outAccs = append(outAccs, gAccessor{BufferView: bv, ComponentType: ct, Count: cnt, Type: typ, Min: mn, Max: mx})
			return id
		}
		pAcc := addAcc(appendBin(pBuf, 34962), 5126, len(b.pos), "VEC3", minP[:], maxP[:])
		nAcc := addAcc(appendBin(nBuf, 34962), 5126, len(b.nrm), "VEC3", nil, nil)
		uAcc := addAcc(appendBin(uBuf, 34962), 5126, len(b.uv), "VEC2", nil, nil)
		iAcc := addAcc(appendBin(iBuf, 34963), 5125, len(b.idx), "SCALAR", nil, nil)
		mID := matID
		iID := iAcc
		outPrims = append(outPrims, gPrim{
			Attributes: map[string]int{"POSITION": pAcc, "NORMAL": nAcc, "TEXCOORD_0": uAcc},
			Indices:    &iID,
			Material:   &mID,
			Mode:       4,
		})
	}

	m0 := 0
	outDoc := gDoc{
		Asset:       map[string]any{"version": "2.0", "generator": "aether pack_world_prop"},
		Scene:       0,
		Scenes:      []map[string]any{{"nodes": []int{0}}},
		Nodes:       []gNode{{Name: "prop", Mesh: &m0}},
		Meshes:      []gMesh{{Name: "prop", Primitives: outPrims}},
		Materials:   outMats,
		Textures:    outTexs,
		Images:      outImgs,
		Samplers:    []map[string]any{{"magFilter": 9729, "minFilter": 9987, "wrapS": 10497, "wrapT": 10497}},
		Accessors:   outAccs,
		BufferViews: outBVs,
		Buffers:     []map[string]any{{"byteLength": outBin.Len()}},
	}
	jb, _ := json.Marshal(outDoc)
	for len(jb)%4 != 0 {
		jb = append(jb, ' ')
	}
	for outBin.Len()%4 != 0 {
		outBin.WriteByte(0)
	}
	tot := 12 + 8 + len(jb) + 8 + outBin.Len()
	var glb bytes.Buffer
	_ = binary.Write(&glb, binary.LittleEndian, uint32(0x46546C67))
	_ = binary.Write(&glb, binary.LittleEndian, uint32(2))
	_ = binary.Write(&glb, binary.LittleEndian, uint32(tot))
	_ = binary.Write(&glb, binary.LittleEndian, uint32(len(jb)))
	_ = binary.Write(&glb, binary.LittleEndian, uint32(0x4E4F534A))
	glb.Write(jb)
	_ = binary.Write(&glb, binary.LittleEndian, uint32(outBin.Len()))
	_ = binary.Write(&glb, binary.LittleEndian, uint32(0x004E4942))
	glb.Write(outBin.Bytes())
	if err := os.WriteFile(*outPath, glb.Bytes(), 0o644); err != nil {
		panic(err)
	}
	fmt.Printf("packed prop %s -> %s (%d KB, %d prims, %d imgs)\n", *inPath, *outPath, glb.Len()/1024, len(outPrims), len(outImgs))
}
