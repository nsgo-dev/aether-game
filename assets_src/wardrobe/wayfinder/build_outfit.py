# Builds outfit_<key>.glb (aether-game wardrobe format) from Seren's skinned game model, refitted onto the base hero's rest skeleton.
#
# Run: Blender -b --factory-startup --python build_outfit.py -- \
#        --seren game/seren.blend --tex game/tex --hero ref/aeloria_hero.glb --out outfit/outfit_wayfinder.glb [--tex-size 1024]
#
# Output follows assets_src/wardrobe/pack_outfit.go: one mesh node "outfit", 22 canonical joint nodes (J_Bip_* + J_Sec_Skirt*)
# with identity transforms and identity inverse binds, positions in the base hero's rest space, materials named
# outfit_body / outfit_dress / outfit_shoes (vrm_wardrobe.go classifyKilnWardrobePart), embedded PNG base-colour textures.
import bpy, bmesh, json, math, os, struct, sys
import numpy as np
from mathutils import Vector

argv = sys.argv[sys.argv.index("--") + 1:] if "--" in sys.argv else []
args = dict(zip(argv[0::2], argv[1::2]))
SEREN = args["--seren"]; TEX = args["--tex"]; HERO = args["--hero"]; OUT = args["--out"]
TEX_SIZE = int(args.get("--tex-size", "1024"))
NECK_TOP = float(args.get("--neck-top", "1.378"))     # Seren-space height where her neck is cut (under the jaw)

CANON = ["J_Bip_C_Hips", "J_Bip_C_Spine", "J_Bip_C_Chest", "J_Bip_C_UpperChest", "J_Bip_C_Neck", "J_Bip_C_Head",
         "J_Bip_L_UpperArm", "J_Bip_L_LowerArm", "J_Bip_L_Hand", "J_Bip_R_UpperArm", "J_Bip_R_LowerArm", "J_Bip_R_Hand",
         "J_Bip_L_UpperLeg", "J_Bip_L_LowerLeg", "J_Bip_L_Foot", "J_Bip_R_UpperLeg", "J_Bip_R_LowerLeg", "J_Bip_R_Foot",
         "J_Sec_SkirtFront", "J_Sec_SkirtBack", "J_Sec_SkirtLeft", "J_Sec_SkirtRight"]
RENAME = {"J_Sec_L_SkirtSide": "J_Sec_SkirtLeft", "J_Sec_R_SkirtSide": "J_Sec_SkirtRight",
          "J_Sec_Hair1_01": "J_Bip_C_Head", "J_Sec_Hair2_01": "J_Bip_C_Head", "J_Sec_Hair3_01": "J_Bip_C_Head"}


# ---------------------------------------------------------------- hero rest joints (translations only, as the base rig uses them)
def hero_joints(path):
    b = open(path, 'rb').read(); l = struct.unpack('<I', b[12:16])[0]; j = json.loads(b[20:20 + l])
    N = j['nodes']; par = {}
    for i, n in enumerate(N):
        for c in n.get('children', []):
            par[c] = i
    out = {}
    for i, n in enumerate(N):
        nm = n.get('name', '')
        if not nm.startswith('J_'):
            continue
        t = np.zeros(3); k = i
        while k is not None:
            t += np.array(N[k].get('translation', [0, 0, 0])); k = par.get(k)
        out[nm] = t
    return out


H = hero_joints(HERO)
bpy.ops.wm.open_mainfile(filepath=SEREN)
rig = bpy.data.objects["SerenRig"]
body = bpy.data.objects["Seren"]
S = {b.name: np.array((b.head_local.x, b.head_local.z, -b.head_local.y)) for b in rig.data.bones}     # Seren joints, Y-up


# ---------------------------------------------------------------- keep everything below the neck
me = body.data
mats = [m.name for m in me.materials]
vg_names = {g.index: g.name for g in body.vertex_groups}
BONE_NAMES = {b.name for b in rig.data.bones}     # other vertex groups (e.g. the face's proxy_nrm) are not bones


def wmap(v):
    return {vg_names[g.group]: g.weight for g in v.groups if g.weight > 1e-5 and vg_names[g.group] in BONE_NAMES}


bm = bmesh.new(); bm.from_mesh(me)
dl = bm.verts.layers.deform.active
uvl = bm.loops.layers.uv.active
bm.faces.ensure_lookup_table()
head_idx = body.vertex_groups["J_Bip_C_Head"].index
skin_uv = (1984 / 2048.0, 32 / 2048.0)
kill = []
for f in bm.faces:
    mn = mats[f.material_index]
    ys = [v.co.z for v in f.verts]
    if mn in ("Seren_Hair", "Seren_EyeWhite"):
        kill.append(f); continue
    if mn == "Seren_Face_SKIN":
        if max(ys) < NECK_TOP:
            f.material_index = mats.index("Seren_Body_SKIN")       # the neck becomes body skin (flat skin swatch)
            for l in f.loops:
                l[uvl].uv = skin_uv
        else:
            kill.append(f)
        continue
    if mn == "Seren_Body_SKIN" and min(ys) > 1.2 and all(v[dl].get(head_idx, 0) > 0.99 for v in f.verts):
        kill.append(f)                                              # hair bow and braid band
bmesh.ops.delete(bm, geom=kill, context='FACES')
bm.to_mesh(me); bm.free()
print("KEPT_TRIS", sum(len(p.vertices) - 2 for p in me.polygons))


# ---------------------------------------------------------------- refit: per-bone affine maps Seren rest -> hero rest, blended by the skin weights
def rot_between(a, b):
    a = a / np.linalg.norm(a); b = b / np.linalg.norm(b)
    v = np.cross(a, b); c = float(np.dot(a, b)); s = np.linalg.norm(v)
    if s < 1e-9:
        return np.eye(3)
    K = np.array([[0, -v[2], v[1]], [v[2], 0, -v[0]], [-v[1], v[0], 0]])
    return np.eye(3) + K + K @ K * ((1 - c) / (s * s))


def segment_map(sh, st, hh, ht, perp=1.0):
    """Affine (M, t) taking the Seren segment sh->st onto the hero segment hh->ht: rotate, stretch along the bone, scale across it."""
    a = st - sh; b = ht - hh
    R = rot_between(a, b)
    u = a / np.linalg.norm(a)
    Sx = perp * np.eye(3) + (np.linalg.norm(b) / np.linalg.norm(a) - perp) * np.outer(u, u)
    M = R @ Sx
    return M, hh - M @ sh


ANKLE_Y = float(args.get("--ankle-y", "0.11"))     # boot ankle height on the hero (hero foot joint is 0.134; Seren's is 0.085)
A = {}
for n in ("J_Bip_C_Hips", "J_Bip_C_Spine", "J_Bip_C_Chest", "J_Bip_C_UpperChest", "J_Bip_C_Head"):
    A[n] = (np.eye(3), H[n] - S[n])
# neck: hero neck is ~14 % wider and sits ~2 cm further forward
Mn = np.diag([1.14, 1.0, 1.14])
A["J_Bip_C_Neck"] = (Mn, H["J_Bip_C_Neck"] - Mn @ S["J_Bip_C_Neck"])
for L in ("L", "R"):
    A["J_Bip_%s_UpperArm" % L] = segment_map(S["J_Bip_%s_UpperArm" % L], S["J_Bip_%s_LowerArm" % L], H["J_Bip_%s_UpperArm" % L], H["J_Bip_%s_LowerArm" % L])
    A["J_Bip_%s_LowerArm" % L] = segment_map(S["J_Bip_%s_LowerArm" % L], S["J_Bip_%s_Hand" % L], H["J_Bip_%s_LowerArm" % L], H["J_Bip_%s_Hand" % L])
    Rl = A["J_Bip_%s_LowerArm" % L][0]
    Rl = Rl / np.cbrt(max(np.linalg.det(Rl), 1e-6))
    A["J_Bip_%s_Hand" % L] = (Rl, H["J_Bip_%s_Hand" % L] - Rl @ S["J_Bip_%s_Hand" % L])
    ank = np.array([H["J_Bip_%s_Foot" % L][0], ANKLE_Y, H["J_Bip_%s_Foot" % L][2]])
    A["J_Bip_%s_UpperLeg" % L] = segment_map(S["J_Bip_%s_UpperLeg" % L], S["J_Bip_%s_LowerLeg" % L], H["J_Bip_%s_UpperLeg" % L], H["J_Bip_%s_LowerLeg" % L])
    A["J_Bip_%s_LowerLeg" % L] = segment_map(S["J_Bip_%s_LowerLeg" % L], S["J_Bip_%s_Foot" % L], H["J_Bip_%s_LowerLeg" % L], ank)
    fy = ANKLE_Y / S["J_Bip_%s_Foot" % L][1]                       # the boot foot grows to the hero's ankle height, sole stays on y = 0
    Mf = np.diag([1.0, fy, 1.0])
    A["J_Bip_%s_Foot" % L] = (Mf, np.array([ank[0] - S["J_Bip_%s_Foot" % L][0], 0.0, ank[2] - S["J_Bip_%s_Foot" % L][2]]))
for n in ("J_Sec_SkirtFront", "J_Sec_SkirtBack", "J_Sec_L_SkirtSide", "J_Sec_R_SkirtSide"):
    A[n] = A["J_Bip_C_Hips"]
for n in ("J_Sec_Hair1_01", "J_Sec_Hair2_01", "J_Sec_Hair3_01"):
    A[n] = A["J_Bip_C_Head"]

for v in me.vertices:
    p = np.array((v.co.x, v.co.z, -v.co.y)); n = np.array((v.normal.x, v.normal.z, -v.normal.y))
    w = wmap(v)
    s = sum(w.values()) or 1.0
    q = np.zeros(3); nn = np.zeros(3)
    for bn, x in w.items():
        M, t = A[bn]
        q += x / s * (M @ p + t)
        nn += x / s * (np.linalg.inv(M).T @ n)
    v.co = Vector((q[0], -q[2], q[1]))
me.update()


# ---------------------------------------------------------------- write the wardrobe GLB (pack_outfit.go layout)
ROLE = {"Seren_Body_SKIN": ("outfit_body", "body.png"), "Seren_Top": ("outfit_dress", "top.png"),
        "Seren_Bottom": ("outfit_dress", "bottom.png"), "Seren_Lace": ("outfit_dress", "lace.png"),
        "Seren_Shoes": ("outfit_shoes", "bottom.png")}
ALPHA = {"Seren_Lace"}
me.calc_loop_triangles()
uvd = me.uv_layers.active.data
canon_idx = {n: i for i, n in enumerate(CANON)}
groups = {}
for t in me.loop_triangles:
    groups.setdefault(mats[t.material_index], []).append(t)

bin_ = bytearray(); bviews = []; accs = []


def add_view(data, target=None):
    while len(bin_) % 4:
        bin_.append(0)
    off = len(bin_); bin_.extend(data)
    bv = {"buffer": 0, "byteOffset": off, "byteLength": len(data)}
    if target:
        bv["target"] = target
    bviews.append(bv)
    return len(bviews) - 1


def add_acc(arr, ctype, typ, target=None, minmax=False):
    bv = add_view(arr.tobytes(), target)
    a = {"bufferView": bv, "componentType": ctype, "count": int(arr.shape[0]), "type": typ}
    if minmax:
        a["min"] = arr.min(0).tolist(); a["max"] = arr.max(0).tolist()
    accs.append(a)
    return len(accs) - 1


def png_bytes(name):
    im = bpy.data.images.load(os.path.join(TEX, name))
    if max(im.size) > TEX_SIZE:
        f = TEX_SIZE / max(im.size)
        im.scale(max(1, int(im.size[0] * f)), max(1, int(im.size[1] * f)))
    tmp = os.path.join(bpy.app.tempdir or "/tmp", "outfit_" + name)
    im.filepath_raw = tmp; im.file_format = 'PNG'; im.save()
    data = open(tmp, 'rb').read(); os.remove(tmp)
    return data, tuple(im.size)


images, textures, materials, prims = [], [], [], []
img_of = {}
tri_count = {}
for mname in ["Seren_Body_SKIN", "Seren_Top", "Seren_Bottom", "Seren_Lace", "Seren_Shoes"]:
    tris = groups.get(mname)
    if not tris:
        continue
    role, tex = ROLE[mname]
    if tex not in img_of:
        data, size = png_bytes(tex)
        images.append({"bufferView": add_view(data), "mimeType": "image/png"})
        textures.append({"source": len(images) - 1})
        img_of[tex] = (len(textures) - 1, size)
    mat = {"name": role, "pbrMetallicRoughness": {"baseColorFactor": [1, 1, 1, 1], "baseColorTexture": {"index": img_of[tex][0]},
                                                   "metallicFactor": 0, "roughnessFactor": 1}, "doubleSided": True}
    if mname in ALPHA:
        mat["alphaMode"] = "MASK"; mat["alphaCutoff"] = 0.5
    materials.append(mat)
    # unique (vertex, uv) corners
    key_to_i = {}; P, Nn, U, J, W, I = [], [], [], [], [], []
    for t in tris:
        for li, vi in zip(t.loops, t.vertices):
            uv = tuple(round(c, 6) for c in uvd[li].uv)
            k = (vi, uv)
            if k not in key_to_i:
                v = me.vertices[vi]
                key_to_i[k] = len(P)
                P.append((v.co.x, v.co.z, -v.co.y))
                nl = me.loops[li].normal if hasattr(me.loops[li], "normal") else v.normal
                Nn.append((nl.x, nl.z, -nl.y))
                U.append((uv[0], 1 - uv[1]))
                ws = {}
                for g in v.groups:
                    if vg_names[g.group] not in BONE_NAMES:
                        continue
                    nm = RENAME.get(vg_names[g.group], vg_names[g.group])
                    ws[nm] = ws.get(nm, 0) + g.weight
                top = sorted(ws.items(), key=lambda kv: -kv[1])[:4]
                s = sum(x for _, x in top) or 1.0
                jj = [canon_idx[nm] for nm, _ in top] + [0] * (4 - len(top))
                ww = [x / s for _, x in top] + [0.0] * (4 - len(top))
                J.append(jj); W.append(ww)
            I.append(key_to_i[k])
    P = np.array(P, np.float32); Nn = np.array(Nn, np.float32)
    Nn /= np.maximum(np.linalg.norm(Nn, axis=1, keepdims=True), 1e-8)
    attrs = {"POSITION": add_acc(P, 5126, "VEC3", 34962, True), "NORMAL": add_acc(Nn, 5126, "VEC3", 34962),
             "TEXCOORD_0": add_acc(np.array(U, np.float32), 5126, "VEC2", 34962),
             "JOINTS_0": add_acc(np.array(J, np.uint16), 5123, "VEC4", 34962), "WEIGHTS_0": add_acc(np.array(W, np.float32), 5126, "VEC4", 34962)}
    prims.append({"attributes": attrs, "indices": add_acc(np.array(I, np.uint32), 5125, "SCALAR", 34963), "material": len(materials) - 1})
    tri_count[mname + " -> " + role] = len(tris)

ibm = add_acc(np.tile(np.eye(4, dtype=np.float32).reshape(1, 16), (len(CANON), 1)), 5126, "MAT4")
nodes = [{"name": "outfit", "mesh": 0, "skin": 0}] + [{"name": n} for n in CANON]
doc = {"asset": {"version": "2.0", "generator": "aether-game assets_src/wardrobe/wayfinder/build_outfit.py"},
       "scene": 0, "scenes": [{"nodes": list(range(len(nodes)))}], "nodes": nodes,
       "meshes": [{"name": "outfit", "primitives": prims}],
       "skins": [{"name": "vroid_humanoid_18", "joints": list(range(1, len(nodes))), "inverseBindMatrices": ibm}],
       "materials": materials, "textures": textures, "images": images,
       "accessors": accs, "bufferViews": bviews, "buffers": [{"byteLength": 0}]}
while len(bin_) % 4:
    bin_.append(0)
doc["buffers"][0]["byteLength"] = len(bin_)
js = json.dumps(doc, separators=(',', ':')).encode()
js += b' ' * ((4 - len(js) % 4) % 4)
with open(OUT, 'wb') as f:
    f.write(struct.pack('<III', 0x46546C67, 2, 12 + 8 + len(js) + 8 + len(bin_)))
    f.write(struct.pack('<II', len(js), 0x4E4F534A)); f.write(js)
    f.write(struct.pack('<II', len(bin_), 0x004E4942)); f.write(bytes(bin_))
print("TRIS", sum(tri_count.values()), tri_count)
print("TEXTURES", {k: v[1] for k, v in img_of.items()})
print("WROTE", OUT)
