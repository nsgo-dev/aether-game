package toonchar

import (
	"cmp"
	"encoding/binary"
	"fmt"
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

// EnvBlendMode selects the rasterizer blend pipeline for an EnvDraw.
type EnvBlendMode uint8

const (
	EnvOpaque EnvBlendMode = iota
	EnvAlpha
	EnvAdditive
)

// EnvMaterialDesc defines a stylized painterly environment or VFX surface.
type EnvMaterialDesc struct {
	BaseColor    [4]float32
	BaseTexture  *render3d.GPUTexture
	BaseSampler  *render3d.GPUSampler
	ShadowColor  [3]float32
	RampTexture  *render3d.GPUTexture
	RimColor     [3]float32
	RimPower     float32
	Emissive     float32 // 0 = fully lit, 1 = self-illuminated unlit glow
	FogStrength  float32 // 1 = full aerial perspective, 0 = ignore distance fog
	WindSway     float32 // world-space horizontal sway amplitude for foliage/grass
	SpecStrength float32 // specular highlight intensity (0 for matte stone/grass)
	UVScroll     [2]float32
	Lake         bool    // World-space lake ripples with stable shoreline coverage.
	LeafAtlas    bool    // Root-to-tip shading and flex for the nine botanical panels.
	CraftAtlas   bool    // Project tiled local-space materials from the landscape atlas.
	BiomeSplat   bool    // enable 4-biome world-space terrain splatting (Windrise/Dragonfrost/Amber/Wetlands)
	AlphaCutoff  float32 // optional alpha cutout threshold for double-sided foliage leaf cards (e.g. 0.42)
}

// EnvMaterial is a GPU-bound painterly environment material.
type EnvMaterial struct {
	id      uint32
	unlit   bool
	uniform *gpu.Buffer
	group   *gpu.BindGroup
}

// Valid reports whether the material holds live GPU resources.
func (m *EnvMaterial) Valid() bool {
	return m != nil && m.uniform != nil && m.uniform.Valid() && m.group != nil && m.group.Valid()
}

// EnvSceneAtmosphere configures sunlit Windrise hemisphere lighting and aerial perspective.
type EnvSceneAtmosphere struct {
	// PointLights are shared by the environment passes between calls to Begin. They contribute diffuse light without extra shadow passes.
	PointLights   []render3d.PointLight
	SunDirection  math3d.Vec3 // direction light travels (from sun toward scene)
	SunColor      [3]float32
	SunIntensity  float32
	SkyAmbient    [3]float32
	GroundAmbient [3]float32
	FogColor      [3]float32
	FogSunColor   [3]float32
	FogDensity    float32
	Focus         math3d.Vec3 // Orbit target for foliage visibility.
	FogStart      float32
	Time          float32
}

// EnvDraw describes one environment, architecture, foliage, boss, or VFX draw call.
type EnvDraw struct {
	Mesh        *render3d.GPUMesh
	Material    *EnvMaterial
	Transform   math3d.Mat4
	Normal      math3d.Mat4
	HasNormal   bool
	CastsShadow bool
	Blend       EnvBlendMode
}

// EnvRendererOptions configures NewEnvRenderer.
type EnvRendererOptions struct {
	Label           string
	CameraLayout    *gpu.BindGroupLayout
	ShadowLayout    *gpu.BindGroupLayout // optional @group(3) DirectionalShadowMap layout
	ColorFormat     gpu.TextureFormat
	DepthFormat     gpu.TextureFormat
	InitialCapacity int
	Retained        bool
}

const (
	envMatUniformSize   = 5 * 16  // 5 vec4 = 80 bytes
	envSceneUniformSize = 15 * 16 // 2 mat4 (8 vec4) + 7 vec4 = 240 bytes
	envPointLightBytes  = 32      // position/inverse range squared and linear intensity
)

const envWGSL = render3d.CameraWGSL + render3d.ShadowWGSL + `
struct EnvMaterialUniform {
	base_color: vec4<f32>,
	shadow_color: vec4<f32>,
	rim_color_pow: vec4<f32>,
	params: vec4<f32>,      // x=emissive, y=fog_strength, z=wind_sway, w=spec_strength
	uv_scroll: vec4<f32>,   // xy=uv scroll speed
}

struct EnvSceneUniform {
	model: mat4x4<f32>,
	normal_mat: mat4x4<f32>,
	to_light: vec4<f32>,       // xyz=unit dir to sun, w=time
	light_color: vec4<f32>,    // xyz=sun rgb * intensity, w=point light count
	ambient_sky: vec4<f32>,    // xyz=upper hemisphere sky fill
	ambient_ground: vec4<f32>, // xyz=lower hemisphere bounce fill
	fog_color: vec4<f32>,      // xyz=aerial perspective azure mist, w=density
	focus: vec4<f32>,
	fog_sun: vec4<f32>,        // xyz=sun-direction warm scatter mist, w=fog_start
}

@group(1) @binding(0) var<uniform> mat: EnvMaterialUniform;
@group(1) @binding(1) var base_tex: texture_2d<f32>;
@group(1) @binding(2) var base_samp: sampler;
@group(1) @binding(3) var ramp_tex: texture_2d<f32>;
@group(1) @binding(4) var ramp_samp: sampler;

@group(2) @binding(0) var<uniform> scene: EnvSceneUniform;

struct EnvPointLight {
	position_inv_range_sq: vec4<f32>,
	radiance: vec4<f32>,
}
struct EnvPointLights {
	items: array<EnvPointLight, 16>,
}
@group(2) @binding(1) var<uniform> local_lights: EnvPointLights;

fn local_irradiance(pos: vec3<f32>, normal: vec3<f32>) -> vec3<f32> {
	var light = vec3<f32>(0.0);
	let count = u32(scene.light_color.w);
	for (var i: u32 = 0u; i < count; i = i + 1u) {
		let source = local_lights.items[i];
		let delta = source.position_inv_range_sq.xyz - pos;
		let d2 = dot(delta, delta);
		let t = d2 * source.position_inv_range_sq.w;
		if (t < 1.0) {
			// Window inverse-square falloff at the light range. A finite core softens highlights on the lamp housing.
			let fade = 1.0 - t*t;
			let cosine = max(dot(normal, delta) / sqrt(max(d2, 0.0001)), 0.0);
			light += source.radiance.rgb * (cosine * fade * fade / (d2 + 0.65));
		}
	}
	return light;
}

struct VertexIn {
	@location(0) pos: vec3<f32>,
	@location(1) normal: vec3<f32>,
	@location(2) uv: vec2<f32>,
}

struct VertexOut {
	@builtin(position) clip: vec4<f32>,
	@location(0) world_pos: vec3<f32>,
	@location(1) world_normal: vec3<f32>,
	@location(2) uv: vec2<f32>,
	@location(3) visibility: f32,
}

@vertex
fn vs_main(in: VertexIn) -> VertexOut {
	return env_vertex(in, scene.model);
}

@vertex
fn vs_instance(in: VertexIn, @location(3) c0: vec4<f32>, @location(4) c1: vec4<f32>, @location(5) c2: vec4<f32>, @location(6) c3: vec4<f32>) -> VertexOut {
	return env_vertex(in, mat4x4<f32>(c0, c1, c2, c3));
}

fn env_vertex(in: VertexIn, model: mat4x4<f32>) -> VertexOut {
	var out: VertexOut;
	var world = (model * vec4<f32>(in.pos, 1.0)).xyz;
	let sway = mat.params.z;
	if (sway > 0.0001) {
		let t = scene.to_light.w;
		var weight = clamp(in.pos.y * 0.45, 0.0, 1.2);
		if (mat.uv_scroll.z == 4.0) {
			// The root sits at the bottom of each panel even on a hanging branch.
			let tip = 1.0 - fract(in.uv.y * 3.0);
			let gust = sin(t * 1.13 + world.x*.71 + world.z*.29);
			weight = tip * (.64 + .35*gust + .23*sin(t*4.3 + world.y*1.6));
		}
		let phase = t * 2.1 + world.x * 0.35 + world.z * 0.28;
		world.x = world.x + sin(phase) * sway * weight;
		world.z = world.z + cos(phase * 0.85) * sway * 0.6 * weight;
	}
	out.clip = camera.view_proj * vec4<f32>(world, 1.0);
	out.world_pos = world;
	out.visibility = clamp(length(in.normal),0.0,1.0);
	out.world_normal = normalize((scene.normal_mat * vec4<f32>(in.normal, 0.0)).xyz);
	out.uv = in.uv + mat.uv_scroll.xy * scene.to_light.w;
	return out;
}

// Mirror the painted surfaces within each inset cell. Use unwrapped gradients so the tile boundaries never select a coarse mip.
fn surface(uv: vec2<f32>, cell: vec2<f32>, grid: f32, du: vec2<f32>, dv: vec2<f32>) -> vec3<f32> {
	let tiled = 1.0 - abs(fract(uv * 0.5) * 2.0 - 1.0);
	let coord = (cell + 0.04 + tiled * 0.92) / grid;
	return textureSampleGrad(base_tex, base_samp, coord, du/grid, dv/grid).rgb;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	var texel = textureSample(base_tex, base_samp, in.uv);
	let du = dpdx(in.uv);
	let dv = dpdy(in.uv);
	if (mat.uv_scroll.z == 2.0 && in.uv.x > 1.0) {
		let tile = floor(in.uv.x / 64.0);
		let coord = vec2<f32>(in.uv.x - (tile + 0.5)*64.0, in.uv.y);
		let cell = vec2<f32>(tile % 5.0, floor(tile / 5.0));
		var painted: vec3<f32>;
		let detail = 1.0 - smoothstep(0.004, 0.021, max(length(du),length(dv)));
		if (tile == 15.0) {
			// Preserve the whole painted falcon, including the tips of its tail.
			painted = textureSampleGrad(base_tex, base_samp, (cell + 0.003 + clamp(coord, vec2<f32>(0.0), vec2<f32>(1.0))*0.994) / 5.0, du/5.0, dv/5.0).rgb;
		} else {
			painted = surface(coord, cell, 5.0, du, dv);
		}
		if (detail > 0.0 && tile != 15.0 && tile != 21.0) {
			let relief = surface(coord + vec2<f32>(0.002,0.004),cell,5.0,du,dv);
			let bevel = clamp(dot(painted-relief,vec3<f32>(0.27,0.56,0.17)),-0.24,0.24);
			painted *= 1.0 + detail*bevel*1.21;
		}
		var finish = painted * 0.88 + vec3<f32>(0.035,0.037,0.051);
		if (tile==1.0) {finish=painted*0.85+vec3<f32>(0.092,0.041,0.028);}
		if (tile==2.0) {finish=mix(painted,vec3<f32>(0.97,0.92,0.84),0.64);}
		if (tile==3.0) {finish=painted*0.79+vec3<f32>(0.27,0.027,0.019);}
		if (tile == 21.0) {finish = mix(painted, vec3<f32>(0.94, 0.822, 0.638), 0.54);}
		if (tile==14.0) {
			let grain = dot(painted, vec3<f32>(.5,.36,.14));
			finish = vec3<f32>(.024,.115,.52) + grain*vec3<f32>(.17,.64,1.36);
		}
		if (tile==9.0) {finish=painted*0.77+vec3<f32>(0.139,0.15,0.168);}
		texel = vec4<f32>(finish, 1.0);
	}
	let terrain_uv = (in.world_pos.xz + 0.27*sin(in.world_pos.zx*.63)) / 6.7;
	let dx = dpdx(terrain_uv);
	let dz = dpdy(terrain_uv);
	if (mat.uv_scroll.z == 3.0) {
		let ripple = in.world_pos.xz * vec2<f32>(0.88,3.4);
		let t = scene.to_light.w;
		let wave = sin(ripple.y+0.62*t+1.91*sin(ripple.x+0.33*t)) + 0.51*sin(ripple.y*2.39-t+sin(ripple.x*3.4));
		let glint = smoothstep(1.34,1.51,wave);
		let lake = mix(vec3<f32>(.018,.27,.36),vec3<f32>(.036,.68,.63),texel.g);
		texel = vec4<f32>(lake + vec3<f32>(.46,.58,.59)*glint + .049*wave,texel.a);
	}
	var albedo = texel * mat.base_color;
	if (mat.uv_scroll.z == 2.0) {
		let cove = 1.0 - in.visibility;
		albedo = vec4<f32>(albedo.rgb*(vec3<f32>(1.0) - vec3<f32>(.87,.81,.69)*cove),albedo.a);
	}
	if (mat.uv_scroll.z == 4.0) {
		let tip = 1.0 - fract(in.uv.y*3.0);
		let foliage = mix(vec3<f32>(.56,.63,.76),vec3<f32>(1.17,1.11,.99),smoothstep(.06,.92,tip));
		albedo = vec4<f32>(albedo.rgb*foliage,albedo.a);
	}
	let alpha_cut = max(0.015, mat.uv_scroll.w);
	if (mat.uv_scroll.w > 0.0) {
		// Open a tapered sightline between the orbit camera and the player. The alpha test progressively thins leaves at the edge.
		let ray = scene.focus.xyz - camera.eye.xyz;
		let offset = in.world_pos - camera.eye.xyz;
		let t = clamp(dot(offset,ray) / max(dot(ray,ray),0.001),0.0,1.0);
		let clearance = mix(3.6,0.84,t);
		let visible = smoothstep(clearance,clearance+1.25,length(offset-t*ray));
		albedo.a *= visible * smoothstep(2.3,4.1,length(offset));
	}
	if (albedo.a < alpha_cut) {
		discard;
	}

	// Masked foliage writes opaque depth. Keep partial alpha out of the composited framebuffer.
	if (mat.uv_scroll.w > 0.0) {albedo.a=1.0;}
	var n = vec3<f32>(0.0, 1.0, 0.0);
	let need_lighting = mat.params.x < 0.995;
	let need_biome = mat.uv_scroll.z == 1.0;
	if (need_lighting || need_biome) {
		n = normalize(in.world_normal);
	}
	var shadow_tint = mat.shadow_color.rgb;
	if (need_biome) {
		let wx = in.world_pos.x;
		let wz = in.world_pos.z;
		let wy = in.world_pos.y;
		let d_center = length(vec2<f32>(wx, wz));
		let outer = smoothstep(55.0, 115.0, d_center);
		let ww = outer * smoothstep(65.0, 135.0, wz);
		let wa = outer * smoothstep(55.0, 130.0, wx) * (1.0 - ww);
		let garden = 1.0 - smoothstep(20.0, 49.0, distance(in.world_pos.xz, vec2<f32>(0.0,-231.0)));
		let wf = outer * (1.0 - min(smoothstep(-128.0,-30.0,wx),smoothstep(-145.0,-55.0,wz)));
		let snow = min(wf,1.0) * (1.0 - wa - ww) * (1.0 - garden);
		let wg = max(0.0,1.0 - snow - wa - ww);
		let turf = surface(terrain_uv, vec2<f32>(0,0),3.0,dx,dz);
		var bio_rgb = turf * wg;
		if (garden > 0.0) {
			let blossoms = surface(terrain_uv, vec2<f32>(0,1),3.0,dx,dz);
			bio_rgb = mix(bio_rgb,blossoms, garden * (0.75 + 0.23*sin(wx*0.77+wz*0.52)));
		}
		if (snow > 0.0) { bio_rgb += snow * surface(terrain_uv, vec2<f32>(1,0),3.0,dx,dz); }
		if (wa > 0.0) { bio_rgb += wa * surface(terrain_uv, vec2<f32>(2,0),3.0,dx,dz); }
		if (ww > 0.0) {
			let wet = surface(terrain_uv, vec2<f32>(2,2),3.0,dx,dz);
			let shore = surface(terrain_uv, vec2<f32>(2,1),3.0,dx,dz);
			let plaza = 1.0 - smoothstep(9.0, 27.0, distance(in.world_pos.xz, vec2<f32>(-197,220)));
			bio_rgb += ww * mix(wet,shore,max(plaza,1.0-smoothstep(0.1,0.48,wy)));
		}
		let slope = 1.0-smoothstep(0.59,0.92,abs(n.y));
		if (slope > 0.0) {
			let rockUV = vec2<f32>(wx + wz, -wy)/10.0;
			let rock = surface(rockUV,vec2<f32>(step(0.5,wa),2.0),3.0,dx,dz);
			bio_rgb = mix(bio_rgb,rock,slope);
		}
		bio_rgb *= 0.94 + 0.09*sin(wx*0.52 + wy)*sin(wz*0.33) + 0.07*sin(wx*0.24-wz*0.28);
		let trail = abs(wx + 235.0 - 1.55*sin((wz+115.0)*.26));
		let path = (1.0-smoothstep(1.25,2.7,trail+turf.r)) * (1.0-smoothstep(11.0,16.0,abs(wz+124.0)));
		let road = smoothstep(0.31,0.78,in.uv.x - turf.g*.25)*smoothstep(13.0,18.0,d_center);
		if (road>0.0) {
			let paving = surface(terrain_uv*1.8,vec2<f32>(2,1),3.0,dx*1.8,dz*1.8);
			bio_rgb=mix(bio_rgb,paving,road*.72);
		}
		if (path>0.0) {bio_rgb=mix(bio_rgb,surface(terrain_uv*2.0,vec2<f32>(1,1),3.0,dx*2.0,dz*2.0)+0.16,path*.75);}
		// Break up large mirrored repeats with a rotated, finer pass of the local surface.
		let close = 1.0-smoothstep(8.0,36.0,distance(camera.eye.xyz,in.world_pos));
		if (close>0.0) {
			let small = mat2x2<f32>(vec2<f32>(2.80,-1.49),vec2<f32>(1.49,2.80));
			var tile = vec2<f32>(0,0);
			var coverage = wg;
			if (ww>.5) { tile = vec2<f32>(2,2); coverage = ww; }
			if (snow>.5) { tile = vec2<f32>(1,0); coverage = snow; }
			if (wa>.5) { tile = vec2<f32>(2,0); coverage = wa; }
			if (garden>.5) { tile = vec2<f32>(0,1); coverage = garden; } else { coverage *= 1.0-garden; }
			if (road>.5) { tile = vec2<f32>(2,1); coverage = road; } else { coverage *= 1.0-road; }
			let fine = surface(small*terrain_uv + vec2<f32>(.31,.19),tile,3.0,small*dx,small*dz);
			bio_rgb = mix(bio_rgb, fine, close*.25*(1.0-slope)*smoothstep(.5,.88,coverage));
		}
		albedo = vec4<f32>(bio_rgb*.86 + vec3<f32>(.046,.051,.059), albedo.a);
		shadow_tint = mat.shadow_color.rgb * wg + vec3<f32>(0.54, 0.66, 0.88) * snow + vec3<f32>(0.56, 0.36, 0.32) * wa + vec3<f32>(0.34, 0.58, 0.64) * ww;
	}

	// Fast-path pure emissive unlit VFX (soft shadows, glow motes, wind rings, telegraphs):
	// skip 3x3 PCF shadow map sampling, ramp lookup, hemisphere, specular, Fresnel rim,
	// and view-vector length when distance fog is also disabled.
	var shaded = albedo.rgb * (1.0 + mat.params.x * 0.35);
	let need_fog = mat.params.y > 0.001 && scene.fog_color.w > 0.00001;
	// scene.to_light.xyz is pre-normalized on CPU in EnvRenderer.Draw.
	let l = scene.to_light.xyz;
	var dist: f32 = 0.0;
	var v = vec3<f32>(0.0, 0.0, 1.0);
	if (need_lighting || need_fog) {
		let to_eye = camera.eye.xyz - in.world_pos * camera.eye.w;
		dist = length(to_eye);
		if (dist > 0.0001) {
			v = to_eye / dist;
		}
	}
	if (need_lighting) {
		// The ramp colors the terminator. Apply PCF visibility to direct light
		// separately so even a flat part of the ramp receives cast shadows.
		let ndl_raw = dot(n, l);
		let shadow_vis = sample_directional_shadow(in.world_pos, n);
		let half_lambert = clamp(ndl_raw * 0.5 + 0.5, 0.0, 1.0);
		let ramp = textureSample(ramp_tex, ramp_samp, vec2<f32>(half_lambert, 0.5)).rgb;
		let shadow_blend = mix(shadow_tint, vec3<f32>(1.0), ramp);

		// Hemisphere sky + meadow ground bounce ambient light.
		let hemi = mix(scene.ambient_ground.rgb, scene.ambient_sky.rgb, clamp(n.y * 0.5 + 0.5, 0.0, 1.0));
		let lit_diff = albedo.rgb * (shadow_blend * scene.light_color.rgb * shadow_vis + hemi + local_irradiance(in.world_pos, n));

		// Optional soft stepped specular highlight (masked by directional shadow visibility).
		var lit_spec = vec3<f32>(0.0);
		if (mat.params.w > 0.001 && ndl_raw > 0.0 && shadow_vis > 0.35) {
			let h = normalize(l + v);
			let ndh = max(dot(n, h), 0.0);
			let sp = pow(ndh, 36.0);
			let sp_step = smoothstep(0.32, 0.48, sp);
			lit_spec = scene.light_color.rgb * (mat.params.w * sp_step * shadow_vis);
		}

		// Subtle sunlit Fresnel rim highlight.
		var lit_rim = vec3<f32>(0.0);
		if (mat.rim_color_pow.w > 0.001) {
			let fresnel = pow(1.0 - clamp(dot(n, v), 0.0, 1.0), mat.rim_color_pow.w);
			let sun_mask = clamp(ndl_raw * 0.5 + 0.6, 0.0, 1.0);
			lit_rim = mat.rim_color_pow.rgb * (fresnel * sun_mask);
		}

		shaded = mix(lit_diff + lit_spec + lit_rim, shaded, clamp(mat.params.x, 0.0, 1.0));
	}

	// Aerial perspective distance mist with warm sun-direction scattering.
	var final_rgb = shaded;
	if (need_fog) {
		let fog_dist = max(0.0, dist - scene.fog_sun.w);
		let fog_f = (1.0 - exp(-fog_dist * scene.fog_color.w)) * mat.params.y;
		let sun_align = pow(max(dot(-v, l), 0.0), 5.0);
		let fog_col = mix(scene.fog_color.rgb, scene.fog_sun.rgb, sun_align * 0.65);
		final_rgb = mix(shaded, fog_col, clamp(fog_f, 0.0, 0.92));
	}

	return vec4<f32>(soft_filmic(final_rgb), albedo.a);
}
`

// EnvRenderer renders opaque, alpha-blended, and additive stylized anime world
// geometry with aerial perspective fog, hemisphere lighting, and vertex wind sway.
type EnvRenderer struct {
	cx       *core.Scope
	label    string
	retained bool

	matLayout   *gpu.BindGroupLayout
	sceneLayout *gpu.BindGroupLayout
	clampSamp   *gpu.Sampler

	opaquePipe    *gpu.Pipeline
	alphaPipe     *gpu.Pipeline
	additivePipe  *gpu.Pipeline
	instancePipe  *gpu.Pipeline
	instances     *render3d.InstanceBuffer
	models        []math3d.Mat4
	runs          []uint32
	additiveCalls int

	sceneStride uint32
	sceneCap    int
	sceneBuf    *gpu.Buffer
	lightBuf    *gpu.Buffer
	lightCount  int
	lightData   [render3d.MaxPointLights * envPointLightBytes]byte
	sceneGroup  *gpu.BindGroup
	staging     []byte
	slotIndices []int
	drawOrder   []int
	cursor      int
	nextMatID   uint32
}

// NewEnvRenderer creates the three-pass stylized environment & VFX renderer.
func NewEnvRenderer(cx *core.Scope, dev *gpu.Device, opts EnvRendererOptions) (*EnvRenderer, error) {
	if dev == nil {
		return nil, gpu.Error{Code: gpu.ErrDeviceLost, Message: "toonchar.env: nil device"}
	}
	label := opts.Label
	if label == "" {
		label = "aether.env"
	}
	colorFmt := opts.ColorFormat
	if colorFmt == gpu.FormatUndefined {
		colorFmt = dev.SurfaceFormat()
	}

	matLayout, err := dev.CreateBindGroupLayoutDesc(cx, gpu.BindGroupLayoutDesc{
		Label: label + ".mat.layout",
		Entries: []gpu.BindGroupLayoutEntry{
			{Binding: 0, Visibility: gpu.StageVertex | gpu.StageFragment, Type: gpu.BindingUniform},
			{Binding: 1, Visibility: gpu.StageFragment, Type: gpu.BindingTexture},
			{Binding: 2, Visibility: gpu.StageFragment, Type: gpu.BindingSampler},
			{Binding: 3, Visibility: gpu.StageFragment, Type: gpu.BindingTexture},
			{Binding: 4, Visibility: gpu.StageFragment, Type: gpu.BindingSampler},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("toonchar.env: mat layout: %w", err)
	}
	sceneLayout, err := dev.CreateBindGroupLayoutDesc(cx, gpu.BindGroupLayoutDesc{
		Label: label + ".scene.layout",
		Entries: []gpu.BindGroupLayoutEntry{{
			Binding:          0,
			Visibility:       gpu.StageVertex | gpu.StageFragment,
			Type:             gpu.BindingUniform,
			HasDynamicOffset: true,
		}, {
			Binding:    1,
			Visibility: gpu.StageFragment,
			Type:       gpu.BindingUniform,
		}},
	})
	if err != nil {
		return nil, fmt.Errorf("toonchar.env: scene layout: %w", err)
	}
	clampSamp, err := dev.CreateSampler(cx, gpu.SamplerDesc{
		Label:     label + ".ramp.samp",
		AddressU:  gpu.AddressClampToEdge,
		AddressV:  gpu.AddressClampToEdge,
		MagFilter: gpu.FilterLinear,
		MinFilter: gpu.FilterLinear,
		Retained:  opts.Retained,
	})
	if err != nil {
		return nil, fmt.Errorf("toonchar.env: ramp sampler: %w", err)
	}

	mod, err := gpu.CompileWGSL(filmicWGSL(colorFmt) + envWGSL)
	if err != nil {
		return nil, fmt.Errorf("toonchar.env: compile WGSL: %w", err)
	}
	if opts.ShadowLayout == nil || !opts.ShadowLayout.Valid() {
		return nil, gpu.Error{Code: gpu.ErrInvalidDescriptor, Message: "toonchar.env: ShadowLayout is required"}
	}
	layouts := []*gpu.BindGroupLayout{opts.CameraLayout, matLayout, sceneLayout, opts.ShadowLayout}

	var depthWriteOn, depthWriteOff *gpu.DepthStencilState
	if opts.DepthFormat != gpu.FormatUndefined {
		depthWriteOn = &gpu.DepthStencilState{
			Format:       opts.DepthFormat,
			DepthWrite:   true,
			DepthCompare: gpu.CompareLess,
		}
		depthWriteOff = &gpu.DepthStencilState{
			Format:       opts.DepthFormat,
			DepthWrite:   false,
			DepthCompare: gpu.CompareLess,
		}
	}

	opaquePipe, err := dev.CreatePipeline(cx, gpu.PipelineDesc{
		Label:         label + ".opaque",
		Vertex:        gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"},
		Fragment:      gpu.ShaderStage{Module: mod, EntryPoint: "fs_main"},
		Layouts:       layouts,
		VertexBuffers: []gpu.VertexBufferLayout{render3d.MeshVertexLayout()},
		Primitive:     gpu.PrimitiveState{Topology: gpu.TopologyTriangleList, FrontFace: gpu.FrontCCW, CullMode: gpu.CullNone},
		DepthStencil:  depthWriteOn,
		Targets:       []gpu.ColorTargetState{{Format: colorFmt, WriteMask: gpu.ColorWriteAll}},
		Retained:      opts.Retained,
	})
	if err != nil {
		return nil, fmt.Errorf("toonchar.env: opaque pipeline: %w", err)
	}

	alphaPipe, err := dev.CreatePipeline(cx, gpu.PipelineDesc{
		Label:         label + ".alpha",
		Vertex:        gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"},
		Fragment:      gpu.ShaderStage{Module: mod, EntryPoint: "fs_main"},
		Layouts:       layouts,
		VertexBuffers: []gpu.VertexBufferLayout{render3d.MeshVertexLayout()},
		Primitive:     gpu.PrimitiveState{Topology: gpu.TopologyTriangleList, FrontFace: gpu.FrontCCW, CullMode: gpu.CullNone},
		DepthStencil:  depthWriteOff,
		Targets:       []gpu.ColorTargetState{{Format: colorFmt, Blend: gpu.BlendAlpha(), WriteMask: gpu.ColorWriteAll}},
		Retained:      opts.Retained,
	})
	if err != nil {
		return nil, fmt.Errorf("toonchar.env: alpha pipeline: %w", err)
	}

	additiveDesc := gpu.PipelineDesc{
		Label:         label + ".additive",
		Vertex:        gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"},
		Fragment:      gpu.ShaderStage{Module: mod, EntryPoint: "fs_main"},
		Layouts:       layouts,
		VertexBuffers: []gpu.VertexBufferLayout{render3d.MeshVertexLayout()},
		Primitive:     gpu.PrimitiveState{Topology: gpu.TopologyTriangleList, FrontFace: gpu.FrontCCW, CullMode: gpu.CullNone},
		DepthStencil:  depthWriteOff,
		Targets:       []gpu.ColorTargetState{{Format: colorFmt, Blend: gpu.BlendAdditive(), WriteMask: gpu.ColorWriteAll}},
		Retained:      opts.Retained,
	}
	additivePipe, err := dev.CreatePipeline(cx, additiveDesc)
	if err != nil {
		return nil, fmt.Errorf("toonchar.env: additive pipeline: %w", err)
	}

	additiveDesc.Label += ".instances"
	additiveDesc.Vertex.EntryPoint = "vs_instance"
	additiveDesc.VertexBuffers = []gpu.VertexBufferLayout{render3d.MeshVertexLayout(), render3d.InstancedMeshLayout()}
	instancePipe, err := dev.CreatePipeline(cx, additiveDesc)
	if err != nil {
		return nil, fmt.Errorf("toonchar.env: instanced pipeline: %w", err)
	}

	align := dev.Limits().MinUniformBufferAlignment
	if align == 0 {
		align = 256
	}
	stride := alignUp(envSceneUniformSize, align)
	capSlots := opts.InitialCapacity
	if capSlots <= 0 {
		capSlots = 256
	}

	// One shared block avoids duplicating the lights in every object's dynamic uniform.
	lightBuf, err := dev.CreateBuffer(cx, gpu.BufferDesc{
		Label: label + ".lights", Size: render3d.MaxPointLights * envPointLightBytes,
		Usage: gpu.UsageUniform | gpu.UsageCopyDst, Retained: opts.Retained,
	})
	if err != nil {
		return nil, fmt.Errorf("toonchar.env: light buffer: %w", err)
	}
	r := &EnvRenderer{
		lightBuf:     lightBuf,
		cx:           cx,
		label:        label,
		retained:     opts.Retained,
		matLayout:    matLayout,
		sceneLayout:  sceneLayout,
		clampSamp:    clampSamp,
		opaquePipe:   opaquePipe,
		alphaPipe:    alphaPipe,
		additivePipe: additivePipe,
		instancePipe: instancePipe,
		sceneStride:  stride,
	}
	if err := r.ensureSceneCapacity(dev, capSlots); err != nil {
		return nil, err
	}
	return r, nil
}

// Valid reports whether the environment renderer owns live GPU resources.
func (r *EnvRenderer) Valid() bool {
	return r != nil && r.opaquePipe != nil && r.opaquePipe.Valid()
}

// NewMaterial creates a GPU-bound stylized environment/VFX material.
func (r *EnvRenderer) NewMaterial(cx *core.Scope, dev *gpu.Device, defaults *render3d.MaterialDefaults, desc EnvMaterialDesc, label string) (*EnvMaterial, error) {
	buf := make([]byte, envMatUniformSize)
	putVec4(buf[0:], desc.BaseColor[0], desc.BaseColor[1], desc.BaseColor[2], desc.BaseColor[3])
	putVec4(buf[16:], desc.ShadowColor[0], desc.ShadowColor[1], desc.ShadowColor[2], 1)
	putVec4(buf[32:], desc.RimColor[0], desc.RimColor[1], desc.RimColor[2], desc.RimPower)
	putVec4(buf[48:], desc.Emissive, desc.FogStrength, desc.WindSway, desc.SpecStrength)
	biomeFlag := float32(0)
	if desc.BiomeSplat {
		biomeFlag = 1
	} else if desc.CraftAtlas {
		biomeFlag = 2
	} else if desc.LeafAtlas {
		biomeFlag = 4
	} else if desc.Lake {
		biomeFlag = 3
	}
	putVec4(buf[64:], desc.UVScroll[0], desc.UVScroll[1], biomeFlag, desc.AlphaCutoff)

	uBuf, err := dev.CreateBuffer(cx, gpu.BufferDesc{
		Label:    label + ".u",
		Size:     uint64(len(buf)),
		Usage:    gpu.UsageUniform | gpu.UsageCopyDst,
		Data:     buf,
		Retained: r.retained,
	})
	if err != nil {
		return nil, fmt.Errorf("toonchar.env: material buffer %s: %w", label, err)
	}
	baseTex := defaults.WhiteSRGB().Texture()
	if desc.BaseTexture != nil && desc.BaseTexture.Valid() {
		baseTex = desc.BaseTexture.Texture()
	}
	baseSamp := defaults.Sampler().Sampler()
	if desc.BaseSampler != nil && desc.BaseSampler.Valid() {
		baseSamp = desc.BaseSampler.Sampler()
	}
	rampTex := defaults.WhiteSRGB().Texture()
	if desc.RampTexture != nil && desc.RampTexture.Valid() {
		rampTex = desc.RampTexture.Texture()
	}
	group, err := dev.CreateBindGroupDesc(cx, gpu.BindGroupDesc{
		Label:  label + ".bg",
		Layout: r.matLayout,
		Entries: []gpu.BindGroupEntry{
			{Binding: 0, Buffer: uBuf, Size: uint64(len(buf))},
			{Binding: 1, Texture: baseTex},
			{Binding: 2, Sampler: baseSamp},
			{Binding: 3, Texture: rampTex},
			{Binding: 4, Sampler: r.clampSamp},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("toonchar.env: material bind group %s: %w", label, err)
	}
	r.nextMatID++
	return &EnvMaterial{id: r.nextMatID, unlit: desc.Emissive >= 0.995, uniform: uBuf, group: group}, nil
}

// Begin resets the per-frame dynamic uniform cursor and additive draw count.
func (r *EnvRenderer) Begin() {
	r.cursor = 0
	r.additiveCalls = 0
}

// AdditiveDrawCalls returns the number of draw commands issued since Begin, including non-instanced draws.
func (r *EnvRenderer) AdditiveDrawCalls() int { return r.additiveCalls }

// Only translation may differ for lit instances sharing a computed normal matrix.
func shareEnvNormals(a, b *EnvDraw) bool {
	if a.HasNormal || b.HasNormal {
		return a.HasNormal && b.HasNormal && a.Normal == b.Normal
	}
	return a.Material.unlit || [12]float32(a.Transform[:12]) == [12]float32(b.Transform[:12])
}

// Compact adjacent draws in material order. Each run keeps the first draw's scene uniform.
func (r *EnvRenderer) batchAdditive(dev *gpu.Device, draws []EnvDraw, order []int) ([]int, error) {
	r.models = r.models[:0]
	r.runs = r.runs[:0]
	heads := order[:0]
	for _, i := range order {
		d := &draws[i]
		r.models = append(r.models, d.Transform)
		if n := len(heads); n > 0 {
			prev := &draws[heads[n-1]]
			if d.Mesh == prev.Mesh && d.Material == prev.Material && shareEnvNormals(prev, d) {
				r.runs[n-1]++
				continue
			}
		}
		heads = append(heads, i)
		r.runs = append(r.runs, 1)
	}
	if len(heads) == len(order) {
		return order, nil
	}
	if r.instances == nil {
		buf, err := render3d.NewInstanceBuffer(r.cx, dev, render3d.InstanceBufferOptions{Label: r.label + ".instances", Capacity: len(order), Retained: r.retained})
		if err != nil {
			return nil, err
		}
		r.instances = buf
	}
	return heads, r.instances.Write(r.models, nil, nil)
}

// Draw submits a batch of EnvDraw items using the requested blend pass (only draws matching mode).
func (r *EnvRenderer) Draw(dev *gpu.Device, pass *gpu.RenderPass, camGroup, shadowGroup *gpu.BindGroup, atmo EnvSceneAtmosphere, mode EnvBlendMode, draws ...EnvDraw) error {
	if !r.Valid() || pass == nil || camGroup == nil || !camGroup.Valid() || shadowGroup == nil || !shadowGroup.Valid() {
		return nil
	}
	if cap(r.drawOrder) < len(draws) {
		r.drawOrder = make([]int, 0, len(draws))
	}
	order := r.drawOrder[:0]
	for i := range draws {
		d := &draws[i]
		if d.Blend == mode && d.Mesh != nil && d.Mesh.Valid() && d.Material != nil && d.Material.Valid() {
			order = append(order, i)
		}
	}
	count := len(order)
	if count == 0 {
		return nil
	}
	// Preserve submission order within each material, and leave translucent draws in caller order.
	if (mode == EnvOpaque || mode == EnvAdditive) && count > 1 {
		slices.SortStableFunc(order, func(i, j int) int { return cmp.Compare(draws[i].Material.id, draws[j].Material.id) })
	}
	// A second pass must not overwrite instance data referenced by earlier commands.
	instanced := false
	if mode == EnvAdditive && r.additiveCalls == 0 && count > 1 {
		var err error
		order, err = r.batchAdditive(dev, draws, order)
		if err != nil {
			return fmt.Errorf("toonchar.env: additive instances: %w", err)
		}
		instanced = len(order) < count
		count = len(order)
	}
	start := r.cursor
	if err := r.ensureSceneCapacity(dev, start+count); err != nil {
		return err
	}

	toLight := atmo.SunDirection.Scale(-1).Norm()
	sunRGB := [3]float32{
		atmo.SunColor[0] * atmo.SunIntensity,
		atmo.SunColor[1] * atmo.SunIntensity,
		atmo.SunColor[2] * atmo.SunIntensity,
	}

	if start == 0 {
		r.lightCount = min(len(atmo.PointLights), render3d.MaxPointLights)
		for i, light := range atmo.PointLights[:r.lightCount] {
			dst := r.lightData[i*envPointLightBytes:]
			p, c := light.Position, light.Color.Scale(light.Intensity)
			var invRangeSq float32
			if light.Range > 0 {
				invRangeSq = 1 / (light.Range * light.Range)
			}
			putVec4(dst, p.X, p.Y, p.Z, invRangeSq)
			putVec4(dst[16:], c.X, c.Y, c.Z, 0)
		}
		if r.lightCount != 0 {
			dev.WriteBuffer(r.lightBuf, 0, r.lightData[:r.lightCount*envPointLightBytes])
		}
	}
	var atmoTail [envSceneUniformSize - 128]byte
	putVec4(atmoTail[0:], toLight.X, toLight.Y, toLight.Z, atmo.Time)
	putVec4(atmoTail[16:], sunRGB[0], sunRGB[1], sunRGB[2], float32(r.lightCount))
	putVec4(atmoTail[32:], atmo.SkyAmbient[0], atmo.SkyAmbient[1], atmo.SkyAmbient[2], 1)
	putVec4(atmoTail[48:], atmo.GroundAmbient[0], atmo.GroundAmbient[1], atmo.GroundAmbient[2], 1)
	putVec4(atmoTail[64:], atmo.FogColor[0], atmo.FogColor[1], atmo.FogColor[2], atmo.FogDensity)
	putVec4(atmoTail[80:], atmo.Focus.X, atmo.Focus.Y, atmo.Focus.Z, 1)
	putVec4(atmoTail[96:], atmo.FogSunColor[0], atmo.FogSunColor[1], atmo.FogSunColor[2], atmo.FogStart)

	if cap(r.slotIndices) < len(draws) {
		r.slotIndices = make([]int, len(draws))
	}
	slotIdx := r.slotIndices[:len(draws)]
	identMat := math3d.Mat4Identity()
	identSlot := -1

	slot := start
	for _, i := range order {
		d := &draws[i]
		isIdent := d.Transform == identMat && (!d.HasNormal || d.Normal == identMat)
		// Share a single scene uniform slot for identity-transform batched meshes
		// so consecutive static draws avoid redundant SetBindGroup(2, dynOff) calls
		// (workaround for https://github.com/nsgo-dev/nsgo/issues/3646).
		if isIdent && identSlot >= 0 {
			slotIdx[i] = identSlot
			continue
		}
		off := slot * int(r.sceneStride)
		dst := r.staging[off : off+envSceneUniformSize]
		putMat4(dst, 0, &d.Transform)
		if d.HasNormal {
			putMat4(dst, 64, &d.Normal)
		} else if isIdent || d.Material.unlit {
			putMat4(dst, 64, &identMat)
		} else {
			nm := normalMatrixOf(&d.Transform)
			putMat4(dst, 64, &nm)
		}
		copy(dst[128:], atmoTail[:])
		slotIdx[i] = slot
		if isIdent {
			identSlot = slot
		}
		slot++
	}
	r.drawOrder = order
	r.cursor = slot

	byteStart := uint64(start) * uint64(r.sceneStride)
	byteEnd := uint64(slot) * uint64(r.sceneStride)
	dev.WriteBuffer(r.sceneBuf, byteStart, r.staging[byteStart:byteEnd])

	var pipe *gpu.Pipeline
	switch mode {
	case EnvAlpha:
		pipe = r.alphaPipe
	case EnvAdditive:
		pipe = r.additivePipe
		if instanced {
			pipe = r.instancePipe
		}
		r.additiveCalls += count
	default:
		pipe = r.opaquePipe
	}

	pass.SetPipeline(pipe)
	pass.SetBindGroup(0, camGroup)
	pass.SetBindGroup(3, shadowGroup)

	var lastMat *EnvMaterial
	lastDynOff := ^uint32(0)
	var first uint32
	for j, i := range order {
		d := &draws[i]
		dynOff := uint32(slotIdx[i]) * r.sceneStride
		if d.Material != lastMat {
			pass.SetBindGroup(1, d.Material.group)
			lastMat = d.Material
		}
		if dynOff != lastDynOff {
			pass.SetBindGroup(2, r.sceneGroup, dynOff)
			lastDynOff = dynOff
		}
		if instanced {
			d.Mesh.DrawInstanced(pass, r.instances, first, r.runs[j])
			first += r.runs[j]
		} else {
			d.Mesh.Draw(pass)
		}
	}
	return nil
}

func (r *EnvRenderer) ensureSceneCapacity(dev *gpu.Device, need int) error {
	if need <= r.sceneCap && r.sceneBuf != nil && r.sceneBuf.Valid() && r.sceneGroup != nil && r.sceneGroup.Valid() {
		return nil
	}
	newCap := r.sceneCap
	if newCap <= 0 {
		newCap = 256
	}
	for newCap < need {
		newCap *= 2
	}
	totalBytes := uint64(newCap) * uint64(r.sceneStride)
	buf, err := dev.CreateBuffer(r.cx, gpu.BufferDesc{
		Label:    r.label + ".scene.buf",
		Size:     totalBytes,
		Usage:    gpu.UsageUniform | gpu.UsageCopyDst,
		Retained: r.retained,
	})
	if err != nil {
		return fmt.Errorf("toonchar.env: scene buffer: %w", err)
	}
	group, err := dev.CreateBindGroupDesc(r.cx, gpu.BindGroupDesc{
		Label:  r.label + ".scene.bg",
		Layout: r.sceneLayout,
		Entries: []gpu.BindGroupEntry{{
			Binding: 0,
			Buffer:  buf,
			Offset:  0,
			Size:    envSceneUniformSize,
		}, {
			Binding: 1,
			Buffer:  r.lightBuf,
			Size:    render3d.MaxPointLights * envPointLightBytes,
		}},
	})
	if err != nil {
		return fmt.Errorf("toonchar.env: scene bind group: %w", err)
	}
	if len(r.staging) < int(totalBytes) {
		next := make([]byte, totalBytes)
		copy(next, r.staging)
		r.staging = next
	}
	r.sceneBuf = buf
	r.sceneGroup = group
	r.sceneCap = newCap
	return nil
}

func putMat4(dst []byte, offset int, m *math3d.Mat4) {
	b := dst[offset : offset+64]
	_ = b[63]
	binary.LittleEndian.PutUint32(b[0:4], math.Float32bits(m[0]))
	binary.LittleEndian.PutUint32(b[4:8], math.Float32bits(m[1]))
	binary.LittleEndian.PutUint32(b[8:12], math.Float32bits(m[2]))
	binary.LittleEndian.PutUint32(b[12:16], math.Float32bits(m[3]))
	binary.LittleEndian.PutUint32(b[16:20], math.Float32bits(m[4]))
	binary.LittleEndian.PutUint32(b[20:24], math.Float32bits(m[5]))
	binary.LittleEndian.PutUint32(b[24:28], math.Float32bits(m[6]))
	binary.LittleEndian.PutUint32(b[28:32], math.Float32bits(m[7]))
	binary.LittleEndian.PutUint32(b[32:36], math.Float32bits(m[8]))
	binary.LittleEndian.PutUint32(b[36:40], math.Float32bits(m[9]))
	binary.LittleEndian.PutUint32(b[40:44], math.Float32bits(m[10]))
	binary.LittleEndian.PutUint32(b[44:48], math.Float32bits(m[11]))
	binary.LittleEndian.PutUint32(b[48:52], math.Float32bits(m[12]))
	binary.LittleEndian.PutUint32(b[52:56], math.Float32bits(m[13]))
	binary.LittleEndian.PutUint32(b[56:60], math.Float32bits(m[14]))
	binary.LittleEndian.PutUint32(b[60:64], math.Float32bits(m[15]))
}

// NormalMatrixOf computes the transpose inverse of the upper-left 3x3 of m
// for transforming surface normals under non-uniform scale.
func NormalMatrixOf(m math3d.Mat4) math3d.Mat4 {
	return normalMatrixOf(&m)
}

func normalMatrixOf(m *math3d.Mat4) math3d.Mat4 {
	// Direct upper-left 3x3 cofactor matrix divided by det equals inverse-transpose
	// for all affine transforms (bottom row [0, 0, 0, 1]), ~3x faster than 4x4 Inverse.
	a00, a01, a02 := m[0], m[4], m[8]
	a10, a11, a12 := m[1], m[5], m[9]
	a20, a21, a22 := m[2], m[6], m[10]

	c00 := a11*a22 - a12*a21
	c01 := a12*a20 - a10*a22
	c02 := a10*a21 - a11*a20
	det := a00*c00 + a01*c01 + a02*c02
	if det > -1e-12 && det < 1e-12 {
		return math3d.Mat4Identity()
	}
	invDet := 1.0 / det
	c10 := a02*a21 - a01*a22
	c11 := a00*a22 - a02*a20
	c12 := a01*a20 - a00*a21
	c20 := a01*a12 - a02*a11
	c21 := a02*a10 - a00*a12
	c22 := a00*a11 - a01*a10

	var n math3d.Mat4
	// Column-major storage: col 0 = row 0 of cofactor, col 1 = row 1, col 2 = row 2.
	n[0], n[1], n[2] = c00*invDet, c10*invDet, c20*invDet
	n[4], n[5], n[6] = c01*invDet, c11*invDet, c21*invDet
	n[8], n[9], n[10] = c02*invDet, c12*invDet, c22*invDet
	n[15] = 1
	return n
}
