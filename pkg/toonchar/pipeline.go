// Package toonchar implements cel-shaded skeletal character rendering with
// inverted-hull skinned outlines, anime face SDF shadow maps, procedural anime
// character rigs, and anim3d.SpringBones hair/cape secondary motion.
//
// Workaround tracking: NSGo Game's pkg/render3d/toon.go does not yet provide
// skinned toon/outline pipelines or face SDF shading; see
// https://github.com/nsgo-dev/nsgo-game/issues/3636. Once upstream ships
// ToonSkinnedWGSL, Renderer can delegate directly to pkg/render3d.
package toonchar

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

const (
	// SkinGroup is the @group(3) bind slot reserved for render3d.GPUSkinPalette.
	// Groups 0..2 match render3d.CameraGroup, ToonMaterialGroup, and ToonSceneGroup,
	// fitting inside WebGPU / WebGL 2's guaranteed 4 bind groups.
	SkinGroup = 3

	// sceneUniformSize is 6 vec4<f32> = 96 bytes.
	sceneUniformSize = 6 * 16
)

const skinnedHeaderWGSL = render3d.CameraWGSL + `
struct ToonMaterialUniform {
	base_color: vec4<f32>,
	shadow_bands: vec4<f32>,
	spec_color_pow: vec4<f32>,
	thresholds: vec4<f32>,
	rim_outline: vec4<f32>,
	outline_color: vec4<f32>,
	flags: vec4<f32>,
}

struct SkinnedToonSceneUniform {
	to_light: vec4<f32>,
	light_color: vec4<f32>,
	ambient_color: vec4<f32>,
	head_forward: vec4<f32>,
	head_right: vec4<f32>,
	face_params: vec4<f32>,
}

// One VRMJointCount block per instance. Regular meshes always use instance zero.
const vrm_joint_count: u32 = 25u;
struct SkinPalette {
	joints: array<mat4x4<f32>, 128>,
}

@group(1) @binding(0) var<uniform> material: ToonMaterialUniform;
@group(1) @binding(1) var base_tex: texture_2d<f32>;
@group(1) @binding(2) var base_samp: sampler;
@group(1) @binding(3) var ramp_tex: texture_2d<f32>;
@group(1) @binding(4) var ramp_samp: sampler;

@group(2) @binding(0) var<uniform> scene: SkinnedToonSceneUniform;
@group(3) @binding(0) var<uniform> skin: SkinPalette;

struct SkinnedVertexIn {
	@location(0) pos: vec3<f32>,
	@location(1) normal: vec3<f32>,
	@location(2) uv: vec2<f32>,
	@location(3) joints: vec4<u32>,
	@location(4) weights: vec4<f32>,
}

fn skin_position(pos: vec3<f32>, joints: vec4<u32>, weights: vec4<f32>) -> vec3<f32> {
	let p = vec4<f32>(pos, 1.0);
	let blended = (skin.joints[joints.x] * p) * weights.x
		+ (skin.joints[joints.y] * p) * weights.y
		+ (skin.joints[joints.z] * p) * weights.z
		+ (skin.joints[joints.w] * p) * weights.w;
	return blended.xyz;
}

fn skin_normal(normal: vec3<f32>, joints: vec4<u32>, weights: vec4<f32>) -> vec3<f32> {
	let n = vec4<f32>(normal, 0.0);
	let blended = (skin.joints[joints.x] * n).xyz * weights.x
		+ (skin.joints[joints.y] * n).xyz * weights.y
		+ (skin.joints[joints.z] * n).xyz * weights.z
		+ (skin.joints[joints.w] * n).xyz * weights.w;
	let len_sq = dot(blended, blended);
	if (len_sq > 1e-12) {
		return normalize(blended);
	}
	return vec3<f32>(0.0, 1.0, 0.0);
}
`

// Plain 8-bit targets store display bytes directly. sRGB attachments encode on write and floating-point targets retain linear values.
func filmicWGSL(format gpu.TextureFormat) string {
	switch format {
	case gpu.FormatRGBA8Unorm, gpu.FormatBGRA8Unorm:
		return srgbChannelWGSL + filmicHeadWGSL + `return vec3<f32>(toon_srgb(mapped.r), toon_srgb(mapped.g), toon_srgb(mapped.b));
}
`
	default:
		return linearFilmicWGSL
	}
}

// Match render3d.LinearToSRGBChannel without importing LightWGSL's group 1 bindings.
const srgbChannelWGSL = `
fn toon_srgb(c: f32) -> f32 {
	if (c <= 0.0031308) {
		return 12.92 * c;
	}
	return 1.055 * pow(c, 1.0 / 2.4) - 0.055;
}
`

const filmicHeadWGSL = `
fn soft_filmic(x: vec3<f32>) -> vec3<f32> {
	// Gentle shoulder keeping sunlit pastel anime tones bright without harsh white clipping.
	let a = x * (x + vec3<f32>(0.0245786)) - vec3<f32>(0.000090537);
	let b = x * (0.983729 * x + vec3<f32>(0.4329510)) + vec3<f32>(0.238081);
	let mapped = clamp(a / b, vec3<f32>(0.0), vec3<f32>(1.0));
`

const linearFilmicWGSL = filmicHeadWGSL + `return mapped;
}
`

// SkinnedToonWGSL shades skinned meshes with cel bands, stepped specular, Fresnel rim lighting and optional face shadows for linear output.
const SkinnedToonWGSL = linearFilmicWGSL + skinnedBodyWGSL

// Standalone shaders use the builtin. Renderer uses an instance-stepped attribute so backends that emulate firstInstance by shifting vertex buffers also select the correct pose.
const builtinSlot = "@builtin(instance_index) instance: u32"
const paletteSlot = "@location(5) instance: u32"
const skinnedBodyWGSL = toonStart + builtinSlot + toonEnd
const toonStart = skinnedHeaderWGSL + `
struct SkinnedToonOut {
	@builtin(position) clip: vec4<f32>,
	@location(0) world_pos: vec3<f32>,
	@location(1) world_normal: vec3<f32>,
	@location(2) uv: vec2<f32>,
}

fn toon_smoothstep(edge0: f32, edge1: f32, x: f32) -> f32 {
	let denom = max(edge1 - edge0, 0.00001);
	let t = clamp((x - edge0) / denom, 0.0, 1.0);
	return t * t * (3.0 - 2.0 * t);
}

fn toon_quantize_band(ndl: f32, bands: f32, smoothness: f32) -> f32 {
	let c = clamp(ndl, 0.0, 1.0);
	let n = max(bands, 2.0);
	let x = c * n;
	if (smoothness <= 0.00001) {
		let idx = min(floor(x), n - 1.0);
		return idx / (n - 1.0);
	}
	let w = min(smoothness, 0.5);
	let k = clamp(floor(x + 0.5), 1.0, n - 1.0);
	let t = toon_smoothstep(k - w, k + w, x);
	return (k - 1.0 + t) / (n - 1.0);
}

@vertex
fn vs_main(in: SkinnedVertexIn, `
const toonEnd = `) -> SkinnedToonOut {
	var out: SkinnedToonOut;
	let joints = in.joints + vec4<u32>(instance * vrm_joint_count);
	let world = skin_position(in.pos, joints, in.weights);
	out.clip = camera.view_proj * vec4<f32>(world, 1.0);
	out.world_pos = world;
	out.world_normal = skin_normal(in.normal, joints, in.weights);
	out.uv = in.uv;
	return out;
}

@fragment
fn fs_main(in: SkinnedToonOut) -> @location(0) vec4<f32> {
	let texel = textureSample(base_tex, base_samp, in.uv);
	let albedo = material.base_color * texel;
	if (albedo.a < 0.35) {
		discard;
	}

	let n_len = length(in.world_normal);
	var n = vec3<f32>(0.0, 1.0, 0.0);
	if (n_len > 0.00001) {
		n = in.world_normal / n_len;
	}

	// scene.to_light.xyz is pre-normalized on CPU in Renderer.Draw.
	let l = scene.to_light.xyz;

	let to_eye = camera.eye.xyz - in.world_pos * camera.eye.w;
	let v_len = length(to_eye);
	var v = vec3<f32>(0.0, 0.0, 1.0);
	if (v_len > 0.00001) {
		v = to_eye / v_len;
	}

	let ndl = clamp(dot(n, l), 0.0, 1.0);

	// Uniform-branch diffuse shading: skip unused face SDF texture fetch & 3x vector
	// normalizations on non-SDF body/hair/VRM-face fragments (95%+ of character pixels).
	var diffuse_tint: vec3<f32>;
	if (scene.face_params.x > 1.5) {
		// Soft dimensional anime face shading for VRM textured faces & eyes:
		// keeps cheeks and eyes luminous while giving the nose bridge & jaw subtle 3D warmth.
		let signed_ndl = dot(n, l);
		let soft_ndl = mix(0.82, 1.0, toon_smoothstep(-0.25, 0.72, signed_ndl));
		diffuse_tint = mix(material.shadow_bands.xyz, vec3<f32>(1.0, 1.0, 1.0), soft_ndl);
	} else if (scene.face_params.x > 0.5) {
		// Evaluate face SDF map symmetrically using horizontal light angle relative to head forward/right.
		let f_xz_raw = vec2<f32>(scene.head_forward.x, scene.head_forward.z);
		let r_xz_raw = vec2<f32>(scene.head_right.x, scene.head_right.z);
		let l_xz_raw = vec2<f32>(l.x, l.z);
		var f_xz = vec2<f32>(0.0, 1.0);
		if (length(f_xz_raw) > 0.0001) { f_xz = normalize(f_xz_raw); }
		var r_xz = vec2<f32>(1.0, 0.0);
		if (length(r_xz_raw) > 0.0001) { r_xz = normalize(r_xz_raw); }
		var l_xz = vec2<f32>(0.0, 1.0);
		if (length(l_xz_raw) > 0.0001) { l_xz = normalize(l_xz_raw); }

		let front_dot = dot(f_xz, l_xz);
		let right_dot = dot(r_xz, l_xz);
		var sdf_uv = in.uv;
		if (right_dot > 0.0) {
			sdf_uv = vec2<f32>(1.0 - in.uv.x, in.uv.y);
		}
		let sdf_sample = textureSample(ramp_tex, ramp_samp, sdf_uv).r;
		let light_ratio = 0.5 - 0.5 * front_dot;
		let soft = max(scene.face_params.y, 0.02);
		let face_lit = toon_smoothstep(light_ratio - soft, light_ratio + soft, sdf_sample);
		diffuse_tint = mix(material.shadow_bands.xyz, vec3<f32>(1.0, 1.0, 1.0), face_lit);
	} else if (material.flags.x > 0.5) {
		diffuse_tint = textureSample(ramp_tex, ramp_samp, vec2<f32>(ndl, 0.5)).rgb;
	} else {
		let band = toon_quantize_band(ndl, material.shadow_bands.w, material.thresholds.x);
		diffuse_tint = mix(material.shadow_bands.xyz, vec3<f32>(1.0, 1.0, 1.0), band);
	}

	let lit_diffuse = albedo.rgb * (diffuse_tint * scene.light_color.xyz + scene.ambient_color.xyz);

	var lit_spec = vec3<f32>(0.0, 0.0, 0.0);
	let want_spec = scene.face_params.x <= 0.5 && ndl > 0.0;
	let want_hair = scene.face_params.z > 0.5 && ndl > 0.0;
	if (want_spec || want_hair) {
		let half_sum = l + v;
		let half_len = length(half_sum);
		if (half_len > 0.00001) {
			let h = half_sum / half_len;
			let ndh = max(dot(n, h), 0.0);
			if (want_spec && ndh > 0.0) {
				let spec_raw = pow(ndh, material.spec_color_pow.w);
				let spec_thresh = material.thresholds.y;
				let spec_smooth = material.thresholds.z;
				var spec_factor: f32 = 0.0;
				if (spec_smooth <= 0.00001) {
					if (spec_raw >= spec_thresh) {
						spec_factor = 1.0;
					}
				} else {
					spec_factor = toon_smoothstep(spec_thresh - spec_smooth, spec_thresh + spec_smooth, spec_raw);
				}
				lit_spec = material.spec_color_pow.xyz * scene.light_color.xyz * spec_factor;
			}
			if (want_hair) {
				// Crisp narrow anime hair Angel-Ring silk highlight band across strands.
				let ring = toon_smoothstep(0.32, 0.72, 1.0 - abs(h.y - 0.19) * 7.8) * toon_smoothstep(0.42, 0.78, ndh);
				let tint_hi = albedo.rgb * 0.72 + vec3<f32>(0.28, 0.27, 0.25);
				lit_spec = lit_spec + tint_hi * scene.light_color.xyz * ring * 0.28;
			}
		}
	}

	let ndv = clamp(dot(n, v), 0.0, 1.0);
	let fresnel = 1.0 - ndv;
	let rim_thresh = material.thresholds.w;
	let rim_smooth = material.flags.z;
	var rim_factor: f32 = 0.0;
	if (rim_smooth <= 0.00001) {
		if (fresnel >= rim_thresh) {
			rim_factor = 1.0;
		}
	} else {
		rim_factor = toon_smoothstep(rim_thresh - rim_smooth, rim_thresh + rim_smooth, fresnel);
	}
	let lit_rim = material.rim_outline.xyz * rim_factor;

	let raw = max(lit_diffuse + lit_spec + lit_rim, vec3<f32>(0.0));
	return vec4<f32>(soft_filmic(raw), albedo.a);
}
`

// SkinnedToonOutlineWGSL extrudes skinned vertices outward along their skinned
// world-space or clip-space normals for anime inverted-hull outlines.
const SkinnedToonOutlineWGSL = outlineStart + builtinSlot + outlineEnd
const outlineStart = skinnedHeaderWGSL + `
struct SkinnedOutlineOut {
	@builtin(position) clip: vec4<f32>,
	@location(0) color: vec4<f32>,
	@location(1) uv: vec2<f32>,
}

@vertex
fn vs_outline(in: SkinnedVertexIn, `
const outlineEnd = `) -> SkinnedOutlineOut {
	var out: SkinnedOutlineOut;
	let joints = in.joints + vec4<u32>(instance * vrm_joint_count);
	let world_pos = skin_position(in.pos, joints, in.weights);
	let world_n = skin_normal(in.normal, joints, in.weights);
	let width = material.rim_outline.w;
	if (material.flags.y > 0.5) {
		let base_clip = camera.view_proj * vec4<f32>(world_pos, 1.0);
		let clip_n = (camera.view_proj * vec4<f32>(world_n, 0.0)).xy;
		var aspect = 1.0;
		if (abs(camera.proj[0][0]) > 0.00001) {
			aspect = abs(camera.proj[1][1] / camera.proj[0][0]);
		}
		let screen_n = vec2<f32>(clip_n.x * aspect, clip_n.y);
		let sn_len = length(screen_n);
		var offset = vec2<f32>(0.0, 0.0);
		if (sn_len > 0.00001) {
			let dir = screen_n / sn_len;
			offset = vec2<f32>(dir.x / aspect, dir.y) * (width * base_clip.w);
		}
		out.clip = vec4<f32>(base_clip.xy + offset, base_clip.z, base_clip.w);
	} else {
		let extruded = world_pos + world_n * width;
		out.clip = camera.view_proj * vec4<f32>(extruded, 1.0);
	}
	out.color = material.outline_color;
	out.uv = in.uv;
	return out;
}

@fragment
fn fs_outline(in: SkinnedOutlineOut) -> @location(0) vec4<f32> {
	let texel = textureSample(base_tex, base_samp, in.uv);
	if (texel.a * material.base_color.a < 0.35) {
		discard;
	}
	return in.color;
}
`

// Draw describes one skinned cel-shaded mesh submission.
type Draw struct {
	Mesh        *render3d.GPUSkinnedMesh
	Material    *render3d.GPUToonMaterial
	SkinPalette *render3d.GPUSkinPalette
	// VRMInstances uses consecutive VRMJointCount blocks from SkinPalette. Zero keeps the ordinary single-mesh path.
	VRMInstances uint32
	// VRMFirst selects the first pose in a shared palette, including for single draws.
	VRMFirst uint32
	// FaceSDF switches the fragment shader to anime face SDF shadow mapping,
	// reading the SDF threshold texture from Material's RampTexture slot.
	FaceSDF     bool
	FaceSoft    float32
	FlatFace    bool
	HairHalo    bool // Enables anime hair Angel-Ring glossy highlight band
	HeadForward math3d.Vec3
	HeadRight   math3d.Vec3
}

// RendererOptions configures NewRenderer.
type RendererOptions struct {
	Label           string
	CameraLayout    *gpu.BindGroupLayout
	ColorFormat     gpu.TextureFormat
	DepthFormat     gpu.TextureFormat
	SampleCount     int // 1 (default) or 4 for MSAA
	InitialCapacity int
	Retained        bool
}

// Renderer owns the skinned toon and skinned outline pipelines and per-draw
// dynamic scene uniform buffer.
type Renderer struct {
	cx       *core.Scope
	label    string
	retained bool

	matLayout   *gpu.BindGroupLayout
	sceneLayout *gpu.BindGroupLayout
	skinLayout  *gpu.BindGroupLayout

	toonPipe    *gpu.Pipeline
	outlinePipe *gpu.Pipeline
	poseSlots   *gpu.Buffer

	sceneStride uint32
	sceneCap    int
	sceneBuf    *gpu.Buffer
	sceneGroup  *gpu.BindGroup
	staging     []byte
	slotIndices []int
	cursor      int
	drawCalls   int
}

// NewRenderer creates the skinned toon and outline GPU pipelines scoped to cx.
func NewRenderer(cx *core.Scope, dev *gpu.Device, opts RendererOptions) (*Renderer, error) {
	if dev == nil {
		return nil, gpu.Error{Code: gpu.ErrDeviceLost, Message: "toonchar: nil device"}
	}
	if opts.CameraLayout == nil || !opts.CameraLayout.Valid() {
		return nil, gpu.Error{Code: gpu.ErrInvalidDescriptor, Message: "toonchar: invalid camera layout"}
	}
	label := opts.Label
	if label == "" {
		label = "toonchar"
	}
	colorFmt := opts.ColorFormat
	if colorFmt == gpu.FormatUndefined {
		colorFmt = dev.SurfaceFormat()
	}

	matLayout, err := render3d.ToonMaterialBindingLayout(cx, dev)
	if err != nil {
		return nil, fmt.Errorf("toonchar: material layout: %w", err)
	}
	sceneLayout, err := dev.CreateBindGroupLayoutDesc(cx, gpu.BindGroupLayoutDesc{
		Label: label + ".scene.layout",
		Entries: []gpu.BindGroupLayoutEntry{{
			Binding:          0,
			Visibility:       gpu.StageVertex | gpu.StageFragment,
			Type:             gpu.BindingUniform,
			HasDynamicOffset: true,
		}},
	})
	if err != nil {
		return nil, fmt.Errorf("toonchar: scene layout: %w", err)
	}
	skinLayout, err := dev.CreateBindGroupLayoutDesc(cx, gpu.BindGroupLayoutDesc{
		Label: label + ".skin.layout",
		Entries: []gpu.BindGroupLayoutEntry{{
			Binding:    0,
			Visibility: gpu.StageVertex,
			Type:       gpu.BindingUniform,
		}},
	})
	if err != nil {
		return nil, fmt.Errorf("toonchar: skin layout: %w", err)
	}

	toonMod, err := gpu.CompileWGSL(filmicWGSL(colorFmt) + toonStart + paletteSlot + toonEnd)
	if err != nil {
		return nil, fmt.Errorf("toonchar: compile SkinnedToonWGSL: %w", err)
	}
	outlineMod, err := gpu.CompileWGSL(outlineStart + paletteSlot + outlineEnd)
	if err != nil {
		return nil, fmt.Errorf("toonchar: compile SkinnedToonOutlineWGSL: %w", err)
	}

	layouts := []*gpu.BindGroupLayout{opts.CameraLayout, matLayout, sceneLayout, skinLayout}
	var depth *gpu.DepthStencilState
	if opts.DepthFormat != gpu.FormatUndefined {
		depth = &gpu.DepthStencilState{
			Format:       opts.DepthFormat,
			DepthWrite:   true,
			DepthCompare: gpu.CompareLess,
		}
	}

	sampleCount := opts.SampleCount
	if sampleCount <= 0 {
		sampleCount = 1
	}

	vertexLayouts := []gpu.VertexBufferLayout{render3d.SkinnedVertexLayout(), {
		Stride: 4, StepMode: gpu.StepInstance, Attributes: []gpu.VertexAttribute{{Location: 5, Format: gpu.VertexUint32}},
	}}
	toonPipe, err := dev.CreatePipeline(cx, gpu.PipelineDesc{
		Label:         label + ".toon",
		Vertex:        gpu.ShaderStage{Module: toonMod, EntryPoint: "vs_main"},
		Fragment:      gpu.ShaderStage{Module: toonMod, EntryPoint: "fs_main"},
		Layouts:       layouts,
		VertexBuffers: vertexLayouts,
		Primitive:     gpu.PrimitiveState{Topology: gpu.TopologyTriangleList, FrontFace: gpu.FrontCCW, CullMode: gpu.CullNone},
		DepthStencil:  depth,
		Targets:       []gpu.ColorTargetState{{Format: colorFmt, WriteMask: gpu.ColorWriteAll}},
		SampleCount:   sampleCount,
		Retained:      opts.Retained,
	})
	if err != nil {
		return nil, fmt.Errorf("toonchar: create toon pipeline: %w", err)
	}

	outlinePipe, err := dev.CreatePipeline(cx, gpu.PipelineDesc{
		Label:         label + ".outline",
		Vertex:        gpu.ShaderStage{Module: outlineMod, EntryPoint: "vs_outline"},
		Fragment:      gpu.ShaderStage{Module: outlineMod, EntryPoint: "fs_outline"},
		Layouts:       layouts,
		VertexBuffers: vertexLayouts,
		Primitive:     gpu.PrimitiveState{Topology: gpu.TopologyTriangleList, FrontFace: gpu.FrontCCW, CullMode: gpu.CullFront},
		DepthStencil:  depth,
		Targets:       []gpu.ColorTargetState{{Format: colorFmt, WriteMask: gpu.ColorWriteAll}},
		SampleCount:   sampleCount,
		Retained:      opts.Retained,
	})
	if err != nil {
		return nil, fmt.Errorf("toonchar: create outline pipeline: %w", err)
	}

	align := dev.Limits().MinUniformBufferAlignment
	if align == 0 {
		align = 256
	}
	stride := alignUp(sceneUniformSize, align)
	capSlots := opts.InitialCapacity
	if capSlots <= 0 {
		capSlots = 64
	}

	var slots [4 * (render3d.MaxSkinJoints / VRMJointCount)]byte
	for i := range len(slots) / 4 {
		binary.LittleEndian.PutUint32(slots[4*i:], uint32(i))
	}
	poseSlots, err := dev.CreateBuffer(cx, gpu.BufferDesc{Label: label + ".poses", Usage: gpu.UsageVertex, Data: slots[:], Retained: opts.Retained})
	if err != nil {
		return nil, fmt.Errorf("toonchar: create pose slots: %w", err)
	}
	r := &Renderer{
		poseSlots:   poseSlots,
		cx:          cx,
		label:       label,
		retained:    opts.Retained,
		matLayout:   matLayout,
		sceneLayout: sceneLayout,
		skinLayout:  skinLayout,
		toonPipe:    toonPipe,
		outlinePipe: outlinePipe,
		sceneStride: stride,
	}
	if err := r.ensureSceneCapacity(dev, capSlots); err != nil {
		return nil, err
	}
	return r, nil
}

// MaterialLayout returns the @group(1) layout shared with render3d.GPUToonMaterial.
func (r *Renderer) MaterialLayout() *gpu.BindGroupLayout { return r.matLayout }

// SkinLayout returns the @group(3) layout matching render3d.GPUSkinPalette.
func (r *Renderer) SkinLayout() *gpu.BindGroupLayout { return r.skinLayout }

// NewMaterial uploads a render3d.GPUToonMaterial compatible with this renderer.
func (r *Renderer) NewMaterial(cx *core.Scope, dev *gpu.Device, defaults *render3d.MaterialDefaults, mat render3d.ToonMaterial, label string) (*render3d.GPUToonMaterial, error) {
	return render3d.NewGPUToonMaterial(cx, dev, defaults, mat, render3d.ToonMaterialOptions{
		Label:    label,
		Layout:   r.matLayout,
		Retained: r.retained,
	})
}

// Valid reports whether the renderer's GPU pipelines remain live.
func (r *Renderer) Valid() bool {
	return r != nil && r.toonPipe != nil && r.toonPipe.Valid() && r.outlinePipe != nil && r.outlinePipe.Valid() && r.poseSlots.Valid()
}

// DrawCalls counts both outline and surface commands since Begin.
func (r *Renderer) DrawCalls() int { return r.drawCalls }

func (r *Renderer) drawMesh(pass *gpu.RenderPass, d *Draw) {
	if !d.Mesh.Valid() {
		return
	}
	r.drawCalls++
	if d.VRMInstances <= 1 && d.VRMFirst == 0 {
		d.Mesh.Draw(pass)
		return
	}
	d.Mesh.Bind(pass)
	if d.Mesh.Indexed() {
		pass.DrawIndexedInstanced(d.Mesh.IndexCount(), max(1, d.VRMInstances), 0, 0, d.VRMFirst)
	} else {
		pass.DrawInstanced(d.Mesh.VertexCount(), max(1, d.VRMInstances), 0, d.VRMFirst)
	}
}

// Begin resets the per-frame dynamic scene slot cursor.
func (r *Renderer) Begin() {
	r.cursor = 0
	r.drawCalls = 0
}

// Draw submits skinned outline and cel-shaded draws into pass.
func (r *Renderer) Draw(dev *gpu.Device, pass *gpu.RenderPass, camGroup *gpu.BindGroup, light render3d.ToonLight, draws ...Draw) error {
	if len(draws) == 0 {
		return nil
	}
	if !r.Valid() {
		return gpu.Error{Code: gpu.ErrDeviceLost, Message: "toonchar: renderer not valid"}
	}
	toLight := light.Key.Direction.Scale(-1).Norm()
	lightColor := light.Key.Color.Scale(light.Key.Intensity)
	ambient := light.Ambient.Color.Scale(light.Ambient.Intensity)

	// Deduplicate identical scene uniforms across character sub-meshes so we upload
	// minimal bytes and avoid redundant SetBindGroup(ToonSceneGroup, dynOff) calls
	// that trigger full bind-group re-binding on macOS Metal (https://github.com/nsgo-dev/nsgo/issues/3646).
	type sceneKey struct {
		faceFlag float32
		faceSoft float32
		hairHalo float32
		fwd      math3d.Vec3
		right    math3d.Vec3
	}
	if cap(r.slotIndices) < len(draws) {
		r.slotIndices = make([]int, len(draws))
	}
	slotIdx := r.slotIndices[:len(draws)]
	var uniqueKeys [16]sceneKey
	uniqueLen := 0
	var extraKeys []sceneKey
	findOrAdd := func(k sceneKey) int {
		for j := 0; j < uniqueLen; j++ {
			if uniqueKeys[j] == k {
				return j
			}
		}
		for j := range extraKeys {
			if extraKeys[j] == k {
				return len(uniqueKeys) + j
			}
		}
		if uniqueLen < len(uniqueKeys) {
			idx := uniqueLen
			uniqueKeys[uniqueLen] = k
			uniqueLen++
			return idx
		}
		idx := len(uniqueKeys) + len(extraKeys)
		extraKeys = append(extraKeys, k)
		return idx
	}

	for i := range draws {
		d := &draws[i]
		if d.VRMInstances > 1 || d.VRMFirst != 0 {
			const limit = render3d.MaxSkinJoints / VRMJointCount
			n := max(1, d.VRMInstances)
			if d.VRMFirst >= limit || n > limit-d.VRMFirst || d.Mesh == nil || d.Mesh.JointCount() != VRMJointCount || d.SkinPalette == nil || d.SkinPalette.JointCount() < int(d.VRMFirst+n)*VRMJointCount {
				return fmt.Errorf("toonchar: invalid VRM palette for %d instances starting at %d", n, d.VRMFirst)
			}
		}
		fwd := d.HeadForward
		if fwd == (math3d.Vec3{}) {
			fwd = math3d.Vec3{Z: 1}
		}
		right := d.HeadRight
		if right == (math3d.Vec3{}) {
			right = math3d.Vec3{X: 1}
		}
		var faceFlag float32
		if d.FlatFace {
			faceFlag = 2
		} else if d.FaceSDF {
			faceFlag = 1
		}
		faceSoft := d.FaceSoft
		if faceSoft <= 0 {
			faceSoft = 0.06
		}
		var hairHaloFlag float32
		if d.HairHalo {
			hairHaloFlag = 1
		}
		slotIdx[i] = findOrAdd(sceneKey{
			faceFlag: faceFlag,
			faceSoft: faceSoft,
			hairHalo: hairHaloFlag,
			fwd:      fwd,
			right:    right,
		})
	}

	numUnique := uniqueLen + len(extraKeys)
	need := r.cursor + numUnique
	if err := r.ensureSceneCapacity(dev, need); err != nil {
		return err
	}

	startSlot := r.cursor
	byteStart := uint64(startSlot) * uint64(r.sceneStride)
	totalBytes := numUnique * int(r.sceneStride)
	if cap(r.staging) < totalBytes {
		r.staging = make([]byte, totalBytes)
	}
	buf := r.staging[:totalBytes]

	writeKey := func(idx int, k sceneKey) {
		off := idx * int(r.sceneStride)
		putVec4(buf[off+0:], toLight.X, toLight.Y, toLight.Z, 0)
		putVec4(buf[off+16:], lightColor.X, lightColor.Y, lightColor.Z, 0)
		putVec4(buf[off+32:], ambient.X, ambient.Y, ambient.Z, 0)
		putVec4(buf[off+48:], k.fwd.X, k.fwd.Y, k.fwd.Z, 0)
		putVec4(buf[off+64:], k.right.X, k.right.Y, k.right.Z, 0)
		putVec4(buf[off+80:], k.faceFlag, k.faceSoft, k.hairHalo, 0)
	}
	for j := 0; j < uniqueLen; j++ {
		writeKey(j, uniqueKeys[j])
	}
	for j, k := range extraKeys {
		writeKey(len(uniqueKeys)+j, k)
	}
	dev.WriteBuffer(r.sceneBuf, byteStart, buf)
	r.cursor = need

	// Pass 1: skinned inverted-hull outlines.
	// SkinnedToonOutlineWGSL never reads @group(2) scene uniforms, so bind it once
	// at startSlot instead of switching dynamic offsets across characters/sub-meshes.
	pass.SetPipeline(r.outlinePipe)
	pass.SetVertexBuffer(1, r.poseSlots, 0)
	pass.SetBindGroup(render3d.CameraGroup, camGroup)
	pass.SetBindGroup(render3d.ToonSceneGroup, r.sceneGroup, uint32(startSlot)*r.sceneStride)
	var lastMat *render3d.GPUToonMaterial
	var lastPal *render3d.GPUSkinPalette
	for i := range draws {
		d := &draws[i]
		if d.Mesh == nil || d.Material == nil || d.SkinPalette == nil || !d.Material.HasOutline() {
			continue
		}
		if d.Material != lastMat {
			d.Material.Bind(pass)
			lastMat = d.Material
		}
		if d.SkinPalette != lastPal {
			pass.SetBindGroup(SkinGroup, d.SkinPalette.BindGroup())
			lastPal = d.SkinPalette
		}
		r.drawMesh(pass, d)
	}

	// Pass 2: skinned cel-shaded surfaces (and face SDF surfaces).
	pass.SetPipeline(r.toonPipe)
	pass.SetVertexBuffer(1, r.poseSlots, 0)
	pass.SetBindGroup(render3d.CameraGroup, camGroup)
	lastMat = nil
	lastPal = nil
	lastDynOff := ^uint32(0)
	for i := range draws {
		d := &draws[i]
		if d.Mesh == nil || d.Material == nil || d.SkinPalette == nil {
			continue
		}
		dynOff := uint32(startSlot+slotIdx[i]) * r.sceneStride
		if d.Material != lastMat {
			d.Material.Bind(pass)
			lastMat = d.Material
		}
		if dynOff != lastDynOff {
			pass.SetBindGroup(render3d.ToonSceneGroup, r.sceneGroup, dynOff)
			lastDynOff = dynOff
		}
		if d.SkinPalette != lastPal {
			pass.SetBindGroup(SkinGroup, d.SkinPalette.BindGroup())
			lastPal = d.SkinPalette
		}
		r.drawMesh(pass, d)
	}
	return nil
}

func (r *Renderer) ensureSceneCapacity(dev *gpu.Device, need int) error {
	if need <= r.sceneCap && r.sceneBuf != nil && r.sceneBuf.Valid() {
		return nil
	}
	newCap := max(need, r.sceneCap*2, 32)
	buf, err := dev.CreateBuffer(r.cx, gpu.BufferDesc{
		Label:    r.label + ".scene.buf",
		Size:     uint64(newCap) * uint64(r.sceneStride),
		Usage:    gpu.UsageUniform | gpu.UsageCopyDst,
		Retained: r.retained,
	})
	if err != nil {
		return err
	}
	group, err := dev.CreateBindGroupDesc(r.cx, gpu.BindGroupDesc{
		Label:  r.label + ".scene.group",
		Layout: r.sceneLayout,
		Entries: []gpu.BindGroupEntry{{
			Binding: 0,
			Buffer:  buf,
			Offset:  0,
			Size:    sceneUniformSize,
		}},
	})
	if err != nil {
		_ = buf.Close()
		return err
	}
	r.sceneBuf = buf
	r.sceneGroup = group
	r.sceneCap = newCap
	return nil
}

func alignUp(v, align uint32) uint32 {
	return ((v + align - 1) / align) * align
}

func putVec4(dst []byte, x, y, z, w float32) {
	binary.LittleEndian.PutUint32(dst[0:4], math.Float32bits(x))
	binary.LittleEndian.PutUint32(dst[4:8], math.Float32bits(y))
	binary.LittleEndian.PutUint32(dst[8:12], math.Float32bits(z))
	binary.LittleEndian.PutUint32(dst[12:16], math.Float32bits(w))
}
