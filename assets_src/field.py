"""Emit Kiln CAD sections in game coordinates (+Y up, +Z forward)."""

import json
import os
import subprocess
from math import cos, hypot, pi, sin, tau
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
OUT = ROOT / "apps/client/assets/models/field"
SOURCE = ROOT / "bin/kiln-models/field"
KILN = os.environ.get("KILN", "kiln")
SOURCE.mkdir(exist_ok=True, parents=True)
OUT.mkdir(exist_ok=True, parents=True)

INK, IRON, SLATE, PEARL, SNOW = "393456 514d76 7889ad ccd9eb fff6dc".split()
BRONZE, GOLD, LIGHT, EMBER = "885039 e6a64c ffe18a ff6337".split()
SEA, JADE, ICE, FOAM = "276578 35a7a9 65dfee bcebf0".split()
PLUM, IRIS, LILAC, ROSE = "5a3983 9269cb c29aff f64979".split()
BARK, OAK, PINE, LEAF, LIME = "512d2c aa6241 125758 439867 a8d858".split()
STONE, MARBLE, SAND = "7487a6 ece1c6 c3ac86".split()
SIDES = (-1, 1)
parts = []


def loft(rings, color):
    parts.append(
        dict(
            name=f"part{len(parts)}",
            material="c" + color,
            primitive="loft",
            sections=[[[round(x, 7) for x in p] for p in ring] for ring in rings],
        )
    )


def cross(a, b):
    x, y, z = a
    i, j, k = b
    return y * k - z * j, z * i - x * k, x * j - y * i


def unit(axis):
    length = hypot(*axis)
    return tuple(x / length for x in axis)


def offset(origin, *steps):
    return tuple(x + sum(k * v[i] for k, v in steps) for i, x in enumerate(origin))


def basis(axis):
    axis = unit(axis)
    x = (1, 0, 0) if abs(axis[0]) < 0.95 else (0, 0, 1)
    v = unit(cross(axis, x))
    return cross(v, axis), v


def sweep(color, path, **options):
    parts.append(dict(name=f"part{len(parts)}", material="c" + color, primitive="sweep", path=path, **options))


def profile(a, b, sections, color, n=10, depth=1, twist=0):
    axis = offset(b, (-1, a))
    direction = (1, 0, 0) if abs(unit(axis)[0]) < 0.95 else (0, 0, 1)
    path = [offset(a, (t, axis)) for t, _ in sections]
    sweep(color, path, radius=1, segments=n, profileAxis=direction, twist=twist, pathScales=[(r, r * depth) for _, r in sections])


def shaft(a, b, r, s, color, n=10, depth=1):
    profile(a, b, [(0, r), (1, s)], color, n, depth)


def band(y, h, r, s, color, n=12, depth=1, x=0, z=0):
    shaft((x, y, z), (x, y + h, z), r, s, color, n, depth)


def jewel(a, b, r, color, n=6, depth=1):
    profile(a, b, [(0, r * 0.035), (0.38, r), (0.67, 0.87 * r), (1, r * 0.025)], color, n, depth)


def oval(c, size, color, n=10):
    x, y, z = c
    w, h, d = size
    profile((x, y - h, z), (x, y + h, z), [(0.5 + 0.5 * sin(i * 0.49), w * cos(i * 0.49)) for i in range(-3, 4)], color, n, d / w)


def hoop(c, axis, r, tube, color, n=24, sides=6):
    u, v = basis(axis)
    path = [offset(c, (r * cos(i * tau / n), u), (r * sin(i * tau / n), v)) for i in range(n)]
    sweep(color, path, radius=tube, segments=sides, profileAxis=u, closed=True)


def blade(a, b, w, color, normal=(0, 0, 1), curve=0, thick=0.28):
    # Creased swept leaves, feather vanes and fluted plate edges.
    d = offset(b, (-1, a))
    u = unit(cross(normal, d))
    sections = [(0, 0.24), (0.32, 1), (0.68, 0.68), (1, 0.025)]
    path = [offset(a, (t, d), (curve * t * (1 - t) * 4, u)) for t, _ in sections]
    sweep(
        color,
        path,
        profile=[(1, 0), (0, 1), (-1, 0), (0, -1)],
        profileAxis=u,
        pathScales=[(w * span, w * thick * span) for _, span in sections],
    )


def block(c, size, color):
    x, y, z = c
    w, h, d = (k / 2 for k in size)
    corners = [(-1, -0.85), (-0.9, -1), (0.9, -1), (1, -0.85), (1, 0.85), (0.9, 1), (-0.9, 1), (-1, 0.85)]
    loft(
        [[(x + w * i * s, y + h * t, z - d * j * s) for i, j in corners] for t, s in [(-1, 0.91), (-0.77, 1), (0.77, 1), (1, 0.91)]],
        color,
    )


def export(name, folder=None, *, vertex_ao=0, ao_distance=0, ao_triangles=0):
    materials = {}
    for part in parts:
        key = part["material"]
        metal = key[1:] in (GOLD, LIGHT, BRONZE, IRON)
        materials[key] = dict(color="#" + key[1:], roughness=0.36 if metal else 0.78, metallic=1 if metal else 0)
    doc = dict(version=1, name=name, units="m", materials=materials, parts=parts)
    path = SOURCE / (name + ".cad.yaml")
    path.write_text(json.dumps(doc, allow_nan=False))
    destination = OUT.parent / folder if folder else OUT
    if name == "glider":
        destination = OUT.parent
    if name.startswith("boss_"):
        # Bosses are not embedded either: they only appear in the world, so they download with the world zone.
        destination = ROOT / "apps/client/resources/zones/world"
    if folder in ("pets", "mounts"):
        # Pets and mounts are not embedded: the client downloads them with the world zone after login (apps/client/scene_loader.go).
        destination = ROOT / "apps/client/resources/zones/world" / folder
    if folder == "relief":
        destination = ROOT / "apps/client/resources/zones/landscape" / folder
    destination.mkdir(exist_ok=True, parents=True)
    shading = ["-vertex-ao", str(vertex_ao)] if vertex_ao else []
    if ao_distance:
        shading.extend(["-ao-distance", str(ao_distance)])
    if ao_triangles:
        shading.extend(["-ao-triangles", str(ao_triangles)])
    subprocess.run([KILN, "cad", "-palette-atlas", *shading, "-o", destination / (name + ".glb"), path], check=True)
    parts.clear()


def automaton(elite):
    plate, trim, glow = (PLUM, GOLD, ROSE) if elite else (SEA, BRONZE, ICE)
    for s in SIDES:
        x = s * 0.235
        block((x, 0.125, 0.075), (0.38, 0.25, 0.55), IRON)
        block((x, 0.19, 0.19), (0.36, 0.15, 0.36), trim)
        shaft((x, 0.2, 0), (x, 0.86, -0.04), 0.13, 0.16, INK)
        band(0.26, 0.33, 0.19, 0.16, plate, 8, x=x)
        band(0.49, 0.065, 0.195, 0.18, GOLD, 8, x=x)
        jewel((x, 0.29, 0.2), (x, 0.72, 0.16), 0.155, STONE, 5, 0.45)
        blade((s * 0.24, 0.95, 0.02), (s * 0.52, 0.58, 0.08), 0.19, trim)
        # Articulated shoulder shells, flanged forearm cuffs and clenched digits.
        ax = s * (0.77 if elite else 0.68)
        shaft((s * 0.52, 1.43, 0), (ax, 0.81, 0.06), 0.155, 0.12, INK)
        band(1.3, 0.32, 0.31, 0.18, plate, 8, x=s * 0.61)
        band(1.31, 0.06, 0.32, 0.31, GOLD, 8, x=s * 0.61)
        jewel((s * 0.61, 1.22, 0.31), (s * 0.61, 1.56, 0.27), 0.11, glow, 4, 0.6)
        for y, h, r, t, col in [(0.6, 0.14, 0.2, 0.25, trim), (0.74, 0.36, 0.25, 0.22, plate), (1.07, 0.08, 0.24, 0.24, GOLD)]:
            band(y, h, r, t, col, 8, x=ax, z=0.09)
        for i in (-1, 0, 1):
            block((ax + i * 0.12, 0.54, 0.14), (0.112, 0.22, 0.27), IRON)
        if elite:
            for k in range(3):
                blade(
                    (s * 0.56, 1.45, -0.07 - k * 0.08),
                    (s * (0.79 + k * 0.16), 2.09 - k * 0.18, -0.17),
                    0.13,
                    [GOLD, IRIS, PLUM][k],
                    curve=s * 0.07,
                )
    band(0.72, 0.45, 0.28, 0.35, INK)
    band(0.82, 0.11, 0.36, 0.38, trim)
    band(0.95, 0.5, 0.34, 0.59, plate, 10, 0.76)
    band(1.43, 0.11, 0.59, 0.38, trim, 10, 0.76)
    for s in SIDES:
        blade((0, 1.05, 0.29), (s * 0.54, 1.52, 0.23), 0.105, GOLD, curve=-s * 0.09)
        blade((s * 0.09, 1.1, 0.33), (s * 0.45, 1.27, 0.25), 0.056, glow)
    hoop((0, 1.31, 0.417), (0, 0, 1), 0.2, 0.045, GOLD, 16)
    oval((0, 1.31, 0.424), (0.17, 0.17, 0.087), glow)
    jewel((0, 1.17, 0.51), (0, 1.46, 0.51), 0.075, LIGHT, 4)
    band(1.49, 0.32, 0.235, 0.25, INK, 8)
    band(1.74, 0.15, 0.301, 0.13, plate, 8)
    band(1.74, 0.04, 0.304, 0.3, GOLD, 8)
    for s in SIDES:
        blade((s * 0.215, 1.61, 0.15), (s * (0.47 if elite else 0.34), 2.17 if elite else 1.91, -0.1), 0.091, trim, curve=-s * 0.067)
        blade((s * 0.04, 1.64, 0.252), (s * 0.211, 1.705, 0.177), 0.036, glow)
    jewel((0, 1.56, 0.27), (0, 2.07 if elite else 1.91, 0.235), 0.086, GOLD, 4, 0.75)
    export("sentinel" if elite else "stalker")


def mage():
    # Scalloped hem, deep cowl, beaked mask and astrolabe.
    profile((0, 0.15, 0), (0, 1.11, 0), [(0, 0.46), (0.22, 0.385), (0.7, 0.22), (1, 0.32)], PLUM, 12, 0.84)
    for i in range(12):
        a = tau * i / 12
        u = (cos(a), 0, sin(a))
        blade(offset((0, 1, 0), (0.25, u)), offset((0, 0.03 + (i % 2) * 0.15, 0), (0.55, u)), 0.13, IRIS if i % 2 else SEA, u, 0.07)
    band(0.78, 0.09, 0.319, 0.299, GOLD, 12, 0.88)
    band(0.87, 0.26, 0.302, 0.45, IRON, 12, 0.85)
    oval((0, 1.39, 0), (0.417, 0.424, 0.35), IRIS, 14)
    oval((0, 1.38, 0.182), (0.35, 0.32, 0.24), INK, 16)
    for s in SIDES:
        blade((0, 1.82, 0.19), (s * 0.345, 1.19, 0.205), 0.115, GOLD, curve=s * 0.12)
        blade((s * 0.041, 1.34, 0.42), (s * 0.239, 1.46, 0.37), 0.05, ICE)
        blade((s * 0.11, 1.14, 0.27), (s * 0.62, 1.34, -0.17), 0.128, LILAC, curve=-s * 0.095)
        shaft((s * 0.26, 1.03, 0), (s * 0.62, 0.74, 0.17), 0.105, 0.24, IRIS, 8)
        shaft((s * 0.58, 0.77, 0.15), (s * 0.635, 0.725, 0.18), 0.245, 0.25, GOLD, 8)
        oval((s * 0.65, 0.72, 0.245), (0.12, 0.1, 0.116), INK, 8)
        blade((s * 0.32, 1.09, 0), (s * 0.72, 0.21, -0.35), 0.119, JADE, curve=s * 0.17)
    jewel((0, 1.15, 0.41), (0, 1.55, 0.43), 0.075, GOLD, 5)
    profile((0, 1.57, 0), (-0.34, 2.17, -0.25), [(0, 0.38), (0.45, 0.25), (1, 0.015)], PLUM, 10)
    hoop((0.68, 1.39, 0.25), (0, 0, 1), 0.186, 0.033, GOLD, 16)
    shaft((0.68, 0.17, 0.25), (0.68, 1.22, 0.25), 0.03, 0.047, BRONZE, 8)
    jewel((0.68, 1.18, 0.25), (0.68, 1.61, 0.25), 0.095, ICE)
    export("oracle")


def seraph():
    # Silver winged helm, enamel cuirass, split mantle and pointed sabatons.
    for s in SIDES:
        x = s * 0.12
        shaft((x, 0.16, 0.01), (x, 0.78, 0), 0.064, 0.107, INK, 8)
        shaft((x, 0.12, 0), (x, 0.46, 0), 0.087, 0.112, IRIS, 8)
        blade((x, 0.09, 0.09), (x, 0.57, 0.1), 0.09, GOLD)
        block((x, 0.079, 0.043), (0.154, 0.143, 0.26), IRON)
        blade((s * 0.14, 0.83, -0.1), (s * 0.52, 0.07, -0.3), 0.16, PLUM, curve=s * 0.122)
        blade((s * 0.17, 0.84, 0.1), (s * 0.36, 0.43, 0.17), 0.14, LILAC)
        shaft((s * 0.24, 1.05, 0), (s * 0.485, 0.76, 0.144), 0.095, 0.062, IRON, 8)
        shaft((s * 0.37, 0.88, 0.09), (s * 0.485, 0.76, 0.144), 0.1, 0.08, GOLD, 8)
        oval((s * 0.5, 0.737, 0.148), (0.068, 0.09, 0.073), PLUM, 8)
        blade((s * 0.14, 1, 0.08), (s * 0.44, 1.18, 0), 0.136, PEARL, curve=s * 0.08)
        blade((s * 0.15, 1.34, 0.1), (s * 0.39, 1.61, -0.03), 0.085, SNOW, curve=-s * 0.05)
        blade((s * 0.12, 1.29, -0.08), (s * 0.25, 0.57, -0.245), 0.15, LILAC, curve=s * 0.1)
    profile((0, 0.55, 0), (0, 1.11, 0), [(0, 0.32), (0.52, 0.158), (0.83, 0.264), (1, 0.223)], PLUM, 10, 0.79)
    band(0.75, 0.087, 0.216, 0.19, GOLD, 10, 0.8)
    band(0.865, 0.174, 0.2, 0.295, PEARL, 10, 0.78)
    oval((0, 1.27, 0), (0.215, 0.218, 0.208), IRON, 12)
    band(1.31, 0.16, 0.232, 0.084, PEARL)
    for s in SIDES:
        blade((0, 1.24, 0.212), (s * 0.24, 1.363, 0.117), 0.065, GOLD)
        blade((s * 0.029, 1.221, 0.207), (s * 0.151, 1.267, 0.162), 0.027, FOAM)
        blade((0, 0.84, 0.17), (s * 0.251, 1.089, 0.168), 0.057, GOLD)
    jewel((0, 0.888, 0.233), (0, 1.148, 0.221), 0.082, ROSE, 5)
    jewel((0, 1.252, 0.22), (0, 1.529, 0.13), 0.061, GOLD, 4)
    export("seraph")
    for s in SIDES:
        for i in range(6):
            blade(
                (s * 0.13, 0.04 - i * 0.035, 0),
                (s * (1.22 - 0.081 * i), 0.67 - i * 0.245, -0.21),
                0.136,
                [SNOW, PEARL, LILAC][i // 2],
                curve=s * 0.162,
            )
        blade((s * 0.1, -0.13, 0.05), (s * 0.86, 0.54, -0.07), 0.14, GOLD, curve=s * 0.16)
        blade((s * 0.12, -0.12, 0.09), (s * 0.74, 0.48, 0.01), 0.107, IRIS, curve=s * 0.12)
    export("pinions")


def radial(angle, radius, height):
    return radius * cos(angle), height, radius * sin(angle)


def relics():
    # Each glint has a solid silhouette even with the additive pass disabled.
    for name, col in [("frostheart", ICE), ("starcore", ROSE), ("essence", LILAC), ("windseed", JADE)]:
        if name == "frostheart":
            jewel((0, -0.91, 0), (0, 0.9, 0), 0.33, col)
            for i in range(6):
                a = i * tau / 6
                jewel(radial(a, 0.29, -0.45), radial(a, 0.59, 0.42 if i % 2 else 0.67), 0.12, FOAM if i % 2 else JADE)
            hoop((0, 0, 0), (0, 1, 0), 0.451, 0.047, GOLD)
        elif name == "windseed":
            oval((0, 0, 0), (0.21, 0.225, 0.19), ICE)
            for s in SIDES:
                for i in range(3):
                    blade(
                        (s * 0.09, -i * 0.05, 0),
                        (s * (0.65 - i * 0.12), 0.34 - i * 0.18, 0),
                        0.088,
                        [GOLD, FOAM, col][i],
                        curve=-s * 0.072,
                    )
            jewel((0, -0.46, 0), (0, 0.02, 0), 0.096, GOLD)
        else:
            r = 0.67 if name == "starcore" else 0.41
            for i, axis in enumerate([(0, 0, 1), (0.82, 0.57, 0), (-0.82, 0.57, 0)]):
                hoop((0, 0, 0), axis, r * (1 - i * 0.13), 0.046 if i == 0 else 0.027, [GOLD, col, BRONZE][i])
            oval((0, 0, 0), (r * 0.42,) * 3, PLUM)
            jewel((0, -r * 0.61, r * 0.32), (0, r * 0.61, r * 0.32), r * 0.24, col, 5)
            for s in SIDES:
                jewel((0, s * r * 0.77, 0), (0, s * r * 1.44, 0), r * 0.17, LIGHT, 4)
        export(name)

    # Silk loot purse with bullion clasp and a twisted silk knot.
    profile((0, -0.245, 0), (0, 0.13, 0), [(0, 0.13), (0.21, 0.23), (0.49, 0.241), (0.9, 0.126), (1, 0.101)], SEA, 12, 0.79)
    band(0.092, 0.056, 0.115, 0.111, GOLD)
    band(0.14, 0.101, 0.093, 0.155, JADE, 10, 0.81)
    for s in SIDES:
        hoop((s * 0.092, 0.137, 0.09), (0, 0, 1), 0.066, 0.021, LIGHT, 10, 5)
        blade((0, 0.157, 0.11), (s * 0.16, -0.071, 0.144), 0.025, GOLD, curve=s * 0.034)
    jewel((0, -0.164, 0.196), (0, 0.055, 0.183), 0.081, GOLD, 4)
    export("purse")

    hoop((0, 0, 0), (0, 0, 1), 0.33, 0.078, GOLD, 24, 8)
    hoop((0, 0, 0), (0, 0, 1), 0.134, 0.066, BRONZE, 16)
    for i in range(12):
        a = i * tau / 12
        axis = (cos(a), sin(a), 0)
        shaft(tuple(0.33 * x for x in axis), tuple(0.49 * x for x in axis), 0.089, 0.076, BRONZE, 6)
        if i % 2:
            shaft(tuple(0.124 * x for x in axis), tuple(0.321 * x for x in axis), 0.045, 0.055, GOLD, 6)
            oval((0.33 * cos(a), 0.33 * sin(a), 0.071), (0.035,) * 3, ICE, 6)
    export("gear")

    oval((0, 0, 0), (0.356, 0.205, 0.191), "bc4543")
    for x in (-0.21, -0.155, 0.126, 0.181):
        hoop((x, 0, 0), (1, 0, 0), 0.192 - 0.8 * x * x, 0.022, SAND, 12)
    shaft((0.15, 0, 0), (0.5, 0, 0), 0.066, 0.052, MARBLE)
    for s in SIDES:
        oval((0.47, s * 0.057, 0), (0.097, 0.067, 0.064), SNOW, 8)
    export("provisions")


def gathering():
    for state in ("ore", "quarry"):
        for i in range(8):
            a = i * tau / 8
            x, y, z = radial(a, 0.4, 0.04)
            profile(
                (x, 0, z),
                (x * 1.11, 0.25 + 0.074 * sin(i * 3), z * 1.11),
                [(0, 0.274), (0.32, 0.293), (1, 0.167)],
                [IRON, SLATE, STONE][i % 3],
                6,
                0.91,
                0.28,
            )
        band(0.02, 0.19, 0.443, 0.322, IRON, 8)
        if state == "ore":
            for i in range(5):
                a = i * tau / 5
                jewel(radial(a, 0.154, 0.106), radial(a, 0.64, 0.62 + 0.24 * cos(i * 4)), 0.165, [JADE, ICE, GOLD][i % 3], 5)
            jewel((0, 0.115, 0), (-0.12, 1.26, 0.1), 0.237, ICE, 6)
            jewel((0.03, 0.26, 0.16), (0.21, 0.947, 0.29), 0.133, FOAM, 5)
        export(state)
    for state in ("sunleaf", "sprout"):
        for i in range(15):
            a = i * tau / 15
            blade(
                (0, 0, 0),
                radial(a, 0.5 + 0.15 * sin(i * 4), 0.21 + 0.16 * (i % 3)),
                0.112,
                [PINE, LEAF, LIME][i % 3],
                radial(a + pi / 2, 1, 0),
                0.099,
            )
        if state == "sunleaf":
            for j in range(4):
                x, y, z = radial(j * 2.1, 0.31 if j else 0, 0.62 + j * 0.053 if j else 0.976)
                shaft((0, 0, 0), (x, y, z), 0.031, 0.018, LEAF, 6)
                for i in range(7):
                    a = tau * i / 7
                    blade((x, y, z), (x + 0.22 * cos(a), y + 0.115, z + 0.22 * sin(a)), 0.082, LIGHT if i % 2 else SNOW, (0, 1, 0))
                oval((x, y + 0.068, z), (0.103, 0.095, 0.103), GOLD, 8)
        export(state)
    profile((0, 0, -0.32), (0, 0, 0.342), [(0, 0.027), (0.42, 0.153), (0.69, 0.176), (0.88, 0.12), (1, 0.025)], ICE, 10, 0.74)
    for s in SIDES:
        blade((0, 0, -0.22), (0, s * 0.188, -0.47), 0.088, JADE, (1, 0, 0))
        blade((s * 0.09, 0, 0.05), (s * 0.215, -0.116, -0.137), 0.076, FOAM, (0, 1, 0))
        oval((s * 0.137, 0.022, 0.178), (0.023, 0.034, 0.039), INK, 8)
    blade((0, 0.085, 0.063), (0, 0.204, -0.145), 0.058, SEA, (1, 0, 0))
    export("silverfish")
    for i in range(5):
        a = tau * i / 5
        x, y, z = radial(a, 0.294, 0.066)
        band(y, 0.028, 0.151, 0.167, JADE, 8, x=x, z=z)
        blade((x, 0, z), radial(a, 0.44, 0.245), 0.056, LEAF)
    export("lilies")


def sanctuary():
    for statue in (False, True):
        for y, h, r, s, color in [
            (0, 0.23, 1, 0.91, SLATE),
            (0.23, 0.16, 0.905, 0.84, MARBLE),
            (0.39, 0.068, 0.85, 0.784, GOLD),
            (0.458, 0.275, 0.737, 0.509, SEA),
            (0.733, 0.12, 0.62, 0.56, PEARL),
        ]:
            band(y, h, r, s, color, 8)
        if statue:
            # Cloaked keeper standing above the steps, cradling the waypoint.
            profile((0, 0.83, 0), (0, 3.02, 0), [(0, 0.72), (0.28, 0.52), (0.71, 0.298), (0.91, 0.53), (1, 0.241)], MARBLE, 14, 0.82)
            for s in SIDES:
                for i in range(5):
                    blade(
                        (s * 0.237, 2.64 - i * 0.12, -0.16),
                        (s * (1.53 - i * 0.173), 4.12 - i * 0.47, -0.48),
                        0.242,
                        PEARL if i % 2 else STONE,
                        curve=s * 0.23,
                    )
                blade((s * 0.19, 2.74, 0.211), (s * 0.426, 0.85, 0.44), 0.18, SAND, curve=s * 0.196)
                shaft((s * 0.389, 2.834, 0), (s * 0.52, 3.436, 0.28), 0.189, 0.127, MARBLE, 8)
                shaft((s * 0.52, 3.436, 0.28), (s * 0.26, 3.959, 0.05), 0.121, 0.084, GOLD, 8)
            oval((0, 3.265, 0), (0.394, 0.516, 0.386), PEARL)
            oval((0, 3.209, 0.163), (0.285, 0.32, 0.325), STONE)
            jewel((0, 3.31, 0.493), (0, 3.826, 0.286), 0.094, GOLD)
            hoop((0, 3.326, -0.301), (0, 0, 1), 0.735, 0.061, GOLD)
        else:
            band(0.85, 1.26, 0.41, 0.263, MARBLE, 8)
            band(1.942, 0.206, 0.32, 0.576, SEA, 8)
            band(2.148, 0.082, 0.61, 0.556, GOLD, 8)
            for i in range(6):
                a = tau * i / 6
                blade(radial(a, 0.425, 0.73), radial(a, 0.286, 1.943), 0.103, JADE, radial(a, 1, 0))
                blade(radial(a, 0.38, 2.088), radial(a, 0.699, 2.913), 0.157, GOLD, radial(a, 1, 0), 0.122)
        export("keeper" if statue else "waypoint")

    for y, h, r, s, col in [
        (0, 0.19, 2.66, 2.55, STONE),
        (0.19, 0.082, 2.536, 2.541, GOLD),
        (0.272, 0.358, 2.45, 2.36, MARBLE),
        (0.63, 0.043, 2.489, 2.48, SAND),
        (0.673, 0.692, 0.841, 0.389, PEARL),
        (1.365, 0.347, 0.391, 0.485, SEA),
        (1.712, 0.346, 0.537, 1.39, MARBLE),
        (2.058, 0.082, 1.41, 1.405, GOLD),
        (2.14, 0.053, 1.385, 1.28, ICE),
        (2.193, 0.71, 0.437, 0.193, MARBLE),
    ]:
        band(y, h, r, s, col, 24)
    for i in range(12):
        a = tau * i / 12
        x, y, z = radial(a, 2.413, 0.447)
        jewel((x, 0.241, z), (x, 0.658, z), 0.169, JADE, 4)
        blade(radial(a, 0.38, 1.488), radial(a, 1.44, 2.15), 0.165, SEA, radial(a, 1, 0), 0.08)
        if i % 2:
            blade(radial(a, 0.295, 2.246), radial(a, 0.536, 3.191), 0.157, GOLD, radial(a, 1, 0), 0.134)
    hoop((0, 0.743, 0), (0, 1, 0), 2.427, 0.092, MARBLE, 36)
    for i in range(8):
        a = tau * i / 8
        # Fluted ribs and short arcing streams spill from the upper bowl.
        blade(radial(a, 0.62, 0.79), radial(a + 0.26, 0.48, 1.69), 0.135, GOLD, radial(a, 1, 0), 0.18)
        sweep(
            ICE,
            [radial(a, 1.24 + 0.84 * t, 2.18 + 0.59 * t - 2.08 * t * t) for t in [0, 0.16, 0.32, 0.51, 0.72, 0.89, 1]],
            radius=0.042,
            segments=5,
        )
        jewel(radial(a, 2.08, 0.7), radial(a, 2.08, 0.95), 0.11, FOAM, 5)
        blade(radial(a, 0.15, 2.73), radial(a + 0.29, 0.67, 3.46), 0.16, JADE, radial(a, 1, 0), 0.14)
    jewel((0, 2.77, 0), (0, 4.13, 0), 0.38, ICE, 8)
    hoop((0, 3.43, 0), (0, 0, 1), 0.83, 0.043, GOLD, 24, 5)
    export("fountain")
    for y, h, r, s, col in [
        (0, 0.23, 0.286, 0.19, STONE),
        (0.23, 0.109, 0.211, 0.208, GOLD),
        (0.339, 2.647, 0.099, 0.064, SEA),
        (2.986, 0.207, 0.114, 0.062, BRONZE),
        (3.193, 0.186, 0.086, 0.006, GOLD),
    ]:
        band(y, h, r, s, col, 8)
    shaft((0, 3.12, 0), (0.58, 3.12, 0), 0.055, 0.045, BRONZE, 8)
    shaft((0, 2.674, 0), (0.42, 3.122, 0), 0.048, 0.031, GOLD, 8)
    for y, r, s in [(2.526, 0.04, 0.182), (3.018, 0.254, 0.064)]:
        band(y, 0.112, r, s, GOLD, 8, x=0.48)
    for s in SIDES:
        shaft((0.48 + s * 0.133, 2.616, 0), (0.48 + s * 0.18, 3.045, 0), 0.026, 0.021, BRONZE, 6)
    export("lantern")


def beasts():
    for bear in (True, False):
        fur, mane, gem = (BARK, OAK, EMBER) if bear else (SLATE, PEARL, ICE)
        h = 0.68 if bear else 0.779
        w = 0.41 if bear else 0.25
        length = 0.57 if bear else 0.744
        oval((0, h, 0), (w, w, length), fur, 12)
        oval((0, h + 0.108, 0.294), (w * 1.1, w * 1.11, w), mane)
        for s in SIDES:
            for end in SIDES:
                x, z = s * w * 0.67, end * length * 0.61
                shaft((x, 0.109, z), (x, h, z * 0.87), w * 0.317, w * 0.55, fur, 8)
                oval((x, 0.105, z + 0.04), (w * 0.42, 0.11, 0.197), IRON, 8)
                band(0.21, 0.089, w * 0.411, w * 0.44, GOLD, 8, x=x, z=z)
            for i in range(3):
                blade(
                    (s * w * 0.44, h + 0.276, 0.386 - i * 0.14),
                    (s * w * 1.064, h - 0.07, 0.25 - i * 0.14),
                    w * 0.417,
                    [GOLD, IRON, STONE][i],
                    curve=s * 0.08,
                )
        oval((0, h + 0.239, length * 0.844), (w * 0.898, w * 0.814, w * 0.853), fur)
        oval((0, h + 0.194, length + 0.133), (w * 0.56, w * 0.43, 0.221), mane)
        oval((0, h + 0.22, length + 0.304), (w * 0.304, 0.06, 0.077), INK, 8)
        for s in SIDES:
            if bear:
                oval((s * 0.274, h + 0.456, 0.47), (0.11, 0.125, 0.092), BARK, 8)
            else:
                blade((s * 0.091, h + 0.344, 0.612), (s * 0.195, 1.482, 0.53), 0.101, IRON, thick=0.73)
                blade((s * 0.104, h + 0.354, 0.659), (s * 0.173, 1.42, 0.592), 0.055, ICE)
            oval((s * w * 0.438, h + 0.302, length + w * 0.511), (0.057, 0.038, 0.05), gem, 8)
        jewel((0, h + 0.315, length + w * 0.65), (0, h + 0.571, length * 0.88), 0.118, GOLD, 5)
        if not bear:
            profile((0, h, -0.45), (0, 0.357, -1.309), [(0, 0.082), (0.4, 0.146), (0.78, 0.115), (1, 0.012)], PEARL, 8)
        export("rockbear" if bear else "frostwolf")

    oval((0, 0.241, 0), (0.186, 0.161, 0.47), SEA)
    oval((0, 0.32, 0.321), (0.173, 0.166, 0.183), PEARL)
    jewel((0, 0.363, 0.432), (0, 0.246, 0.627), 0.083, GOLD)
    for s in SIDES:
        oval((s * 0.113, 0.337, 0.441), (0.045, 0.04, 0.043), INK, 8)
        for i in range(7):
            blade(
                (s * 0.117, 0.287, 0.227 - i * 0.065),
                (s * (1.52 - i * 0.102), 0.72 - i * 0.083, 0.216 - i * 0.166),
                0.151,
                [JADE, SEA, SLATE, IRON][i // 2],
                (0, 1, 0),
                s * 0.134,
            )
        blade((0, 0.323, 0.254), (s * 1.244, 0.642, 0.246), 0.187, PEARL, (0, 1, 0), s * 0.21)
        blade((s * 0.046, 0.217, -0.21), (s * 0.28, 0.205, -0.801), 0.124, JADE, (0, 1, 0))
    export("falcon")


def landscape():
    # Match the scene's one-metre pier modules and the waterline of the hanging islands.
    for i in range(14):
        z = (i + 0.5) / 14 - 0.5
        block((0, 0.241, z), (0.99, 0.512, 0.067), [OAK, "995138", "bc7650"][i % 3])
        for s in SIDES:
            band(0.49, 0.022, 0.011, 0.011, IRON, 6, x=s * 0.414, z=z)
    for s in SIDES:
        block((s * 0.343, -0.218, 0), (0.132, 0.55, 0.98), BARK)
    export("pier")
    band(-0.5, 0.967, 0.44, 0.432, OAK, 9)
    for y in (-0.29, 0.29, 0.36):
        band(y, 0.052, 0.482, 0.482, BRONZE, 9)
    band(0.437, 0.066, 0.478, 0.438, SAND, 9)
    export("bollard")
    for i in range(12):
        a = i * tau / 12
        blade(radial(a, 0.069, 0), radial(a, 0.219 + 0.05 * cos(i * 3), 0.35 + 0.218 * sin(i * 4)), 0.048, LEAF, radial(a, 1, 0), 0.04)
    export("grass")

    for i in range(5):
        a = i * tau / 5
        jewel(radial(a, 0.14, -0.81), radial(a, 0.525, 0.64 + 0.183 * cos(i * 5)), 0.177, ICE, 5)
    jewel((0, -0.895, 0), (0, 1.162, 0), 0.38, FOAM)
    export("spire")
    jewel((0, -0.95, 0), (0, 1.15, 0), 0.383, ICE, 7)
    for i in range(4):
        a = i * tau / 4
        blade(radial(a, 0.066, -0.774), radial(a, 0.373, 0.284), 0.106, GOLD, radial(a, 1, 0), 0.161)
    export("prism")
    profile((0, -1, 0), (0, 1, 0), [(0, 0.321), (0.113, 0.791), (0.65, 1), (0.907, 0.74), (1, 0.42)], LIGHT, 8)
    export("glass")
    for i in range(6):
        x = (i + 0.5) / 6 - 0.5
        loft(
            [
                [(x * scale + w, y, z * 0.49 + 0.094 * sin(i * 2)) for w, z in [(-0.084, 1), (0.084, 1), (0.084, -1), (-0.084, -1)]]
                for y, scale in [(-0.5, 1.08), (-0.26, 0.86), (0.23, 0.95), (0.483, 1), (0.5, 0.89)]
            ],
            FOAM,
        )
    export("cascade")
    for i in range(7):
        a = i * tau / 7
        shaft(radial(a, 0.071, 2.39), radial(a, 1.41, 4.139), 0.199, 0.069, OAK, 6)
        shaft(radial(a, 0.099, 0.74), radial(a, 0.844, 0.07), 0.25, 0.099, BARK, 6)
    profile((0, 0, 0), (0.14, 4, 0), [(0, 0.589), (0.2, 0.36), (0.47, 0.272), (0.64, 0.33), (1, 0.078)], OAK, 9)
    export("bough")
    # Island local +Y points down. The top lip meets the separate biome surface.
    for i in range(14):
        a = i * tau / 14
        radius = 0.429 + 0.027 * sin(5 * i)
        height = 0.394 + 0.208 * cos(3 * i)
        profile(
            radial(a, radius, 0.017),
            radial(a + 0.11, 0.313, height),
            [(0, 0.124), (0.24, 0.137), (0.78, 0.08), (1, 0.022)],
            ["7986a2", "919fb2", "9e979e"][i % 3],
            6,
            1,
            0.24,
        )
        if i % 3 == 1:
            jewel(radial(a, 0.418, 0.146), radial(a, 0.432, 0.568 + 0.1 * sin(i)), 0.057, ICE, 5)
        if i % 2 == 0:
            blade(radial(a, 0.549, 0.028), radial(a, 0.573, 0.312 + 0.116 * cos(i)), 0.048, JADE, radial(a, 1, 0), 0.043)
    profile((0, 0, 0), (0.055, 0.959, 0), [(0, 0.558), (0.132, 0.483), (0.411, 0.355), (0.757, 0.138), (1, 0.017)], SLATE, 11, 1, 0.23)
    band(0, 0.041, 0.571, 0.558, "b5c079", 18)
    band(0.041, 0.042, 0.558, 0.521, "567974", 18)
    band(0.454, 0.043, 0.348, 0.327, BRONZE, 12)
    band(0.719, 0.039, 0.19, 0.182, GOLD, 10)
    jewel((0.05, 0.766, 0), (0.059, 1.128, 0), 0.11, JADE)
    export("island")

    # Fluted rim below the playable floor.
    band(-0.316, 0.28, 0.984, 0.992, SLATE, 40)
    band(-0.036, 0.031, 1, 1, GOLD, 40)
    for i in range(16):
        a = i * tau / 16
        blade(radial(a, 0.951, -0.302), radial(a, 1.023, -0.015), 0.068, STONE, radial(a, 1, 0))
    export("dais")
    profile((0, 0, 0), (0, 1, 0), [(0, 1), (0.12, 0.78), (0.78, 0.58), (1, 0.034)], LIGHT, 10)
    export("beam")


def regent(frost):
    # A serrated ice mantle and a planetary orrery distinguish the two courts at arena distance.
    cloth, plate, edge, glow = (SEA, STONE, PEARL, ICE) if frost else (PLUM, IRIS, GOLD, ROSE)
    profile(
        (0, 0.04, 0), (0, 2.28, 0), [(0, 0.381), (0.124, 0.794), (0.55, 0.358), (0.69, 0.295), (0.9, 0.55), (1, 0.34)], cloth, 16, 0.85
    )
    for i in range(14):
        a = i * tau / 14
        blade(radial(a, 0.275, 1.85), radial(a, 1.15, 0.091 + i % 3 * 0.142), 0.239, plate if i % 2 else edge, radial(a, 1, 0), 0.24)
        blade(radial(a, 0.359, 1.68), radial(a, 0.956, 0.297 + i % 3 * 0.138), 0.108, cloth, radial(a, 1, 0), 0.179)
    band(1.567, 0.145, 0.366, 0.392, GOLD)
    for s in SIDES:
        blade((0, 1.67, 0.371), (s * 0.677, 2.384, 0.305), 0.151, edge, curve=-s * 0.128)
        for i in range(4):
            blade(
                (s * 0.417, 2.162, -0.139 * i),
                (s * (0.93 + i * 0.23), 3.246 - 0.256 * i, -0.24),
                0.196,
                [edge, glow, plate, cloth][i],
                curve=s * 0.163,
            )
        shaft((s * 0.527, 2.18, 0), (s * 0.95, 1.682, 0.084), 0.21, 0.16, plate)
        shaft((s * 0.95, 1.682, 0.084), (s * 1.35, 1.99, 0.265), 0.191, 0.119, edge)
        oval((s * 1.346, 2.036, 0.278), (0.129, 0.122, 0.157), IRON, 8)
        jewel((s * 1.372, 2.204, 0.278), (s * 1.372, 2.774, 0.278), 0.14, glow)
        blade((s * 0.16, 2.866, -0.26), (s * 0.793, 1.039, -0.532), 0.283, edge, curve=s * 0.34)
    oval((0, 2.58, 0), (0.377, 0.403, 0.367), IRON, 12)
    band(2.69, 0.253, 0.418, 0.295, plate)
    for s in SIDES:
        blade((0, 2.55, 0.41), (s * 0.426, 2.767, 0.239), 0.099, edge)
        blade((s * 0.062, 2.502, 0.374), (s * 0.298, 2.617, 0.283), 0.043, glow)
        blade((s * 0.201, 2.634, 0.264), (s * 0.64, 3.352, 0.068), 0.124, GOLD, curve=-s * 0.116)
    jewel((0, 2.427, 0.401), (0, 3.519, 0.201), 0.138, edge, 5)
    jewel((0, 2.612, 0.528), (0, 3.144, 0.4), 0.083, glow, 5)
    jewel((0, 1.658, 0.445), (0, 2.344, 0.407), 0.145, glow)
    if frost:
        for s in SIDES:
            for i in range(3):
                jewel(
                    (s * 0.74, 1.869, -0.414 - i * 0.134), (s * (1.49 + 0.12 * i), 0.245 + 0.248 * i, -0.735), 0.156, [ICE, FOAM, JADE][i]
                )
    else:
        hoop((0, 2.12, -0.516), (0, 0, 1), 1.476, 0.045, GOLD, 36)
        hoop((0, 2.12, -0.549), (0.43, 0.311, 1), 1.312, 0.039, LILAC, 32)
        for i in range(12):
            a = i * tau / 12
            jewel((1.302 * cos(a), 2.12 + 1.302 * sin(a), -0.516), (1.745 * cos(a), 2.12 + 1.745 * sin(a), -0.516), 0.097, LIGHT, 4)
    export("boss_frost" if frost else "boss_astral")


def titan():
    for s in SIDES:
        for i in range(3):
            block((s * 0.601, 0.224 + i * 0.415, 0), (0.861 - 0.058 * i, 0.446, 0.857), [IRON, SLATE, STONE][i])
        band(0.257, 0.21, 0.563, 0.481, BRONZE, 8, x=s * 0.601)
        jewel((s * 0.601, 0.379, 0.459), (s * 0.601, 1.204, 0.439), 0.19, EMBER)
        for i in range(4):
            block((s * 1.437, 0.802 + i * 0.395, 0), (0.792 - i * 0.063, 0.365, 0.826), [SLATE, BRONZE, IRON, GOLD][i])
            blade((s * 1.294, 0.477, -0.46 + i * 0.244), (s * (1.244 + 0.097 * i), 1.2, -0.46 + i * 0.244), 0.149, STONE, thick=0.73)
        oval((s * 1.217, 2.484, 0), (0.622, 0.552, 0.628), IRON)
        for i in range(3):
            jewel((s * (0.842 + i * 0.242), 2.416, 0.096), (s * (1 + i * 0.457), 3.527 - i * 0.293, 0), 0.249, [GOLD, BRONZE, SLATE][i])
        hoop((s * 1.216, 2.465, 0.554), (0, 0, 1), 0.304, 0.062, BRONZE, 12)
        jewel((s * 1.216, 2.201, 0.602), (s * 1.216, 2.734, 0.602), 0.204, EMBER, 4)
    profile((0, 1.07, 0), (0, 2.884, 0), [(0, 0.78), (0.241, 0.65), (0.64, 1.196), (0.826, 1.15), (1, 0.689)], SLATE, 10, 0.718)
    band(1.287, 0.195, 0.81, 0.764, IRON)
    band(2.42, 0.166, 1.267, 1.161, BRONZE, 10, 0.731)
    hoop((0, 2.121, 0.799), (0, 0, 1), 0.439, 0.112, GOLD, 10)
    oval((0, 2.121, 0.813), (0.385, 0.385, 0.16), INK)
    jewel((0, 1.793, 0.966), (0, 2.442, 0.966), 0.207, EMBER, 4)
    block((0, 2.944, 0.122), (0.91, 0.674, 0.877), IRON)
    for s in SIDES:
        blade((0, 2.945, 0.593), (s * 0.65, 3.193, 0.374), 0.139, GOLD)
        blade((s * 0.073, 2.899, 0.576), (s * 0.404, 2.969, 0.563), 0.055, EMBER)
    jewel((0, 2.818, 0.716), (0, 3.628, 0.36), 0.139, BRONZE)
    export("boss_colossus")


def sail():
    for s in SIDES:
        for i in range(9):
            t = i / 8
            blade(
                (s * 0.172, 0, -0.234 * t),
                (s * (1.81 - t * 1.195), 0.37 - 0.54 * t, -0.582 - t * 0.551),
                0.157,
                [PEARL, JADE, SEA][i // 3],
                (0, 1, 0),
                s * 0.209,
            )
        for i in range(4):
            blade(
                (s * 0.14, 0.043, -0.06 * i),
                (s * (1.254 - i * 0.209), 0.265 - i * 0.082, -0.633 - i * 0.102),
                0.091,
                LIGHT,
                (0, 1, 0),
                s * 0.116,
            )
        blade((0, 0.03, 0), (s * 1.83, 0.383, -0.536), 0.117, GOLD, (0, 1, 0), s * 0.218, thick=0.49)
    jewel((0, 0.12, 0.094), (0, -0.09, -0.628), 0.149, ICE)
    export("glider")


if __name__ == "__main__":
    automaton(False)
    automaton(True)
    mage()
    seraph()
    relics()
    gathering()
    sanctuary()
    beasts()
    landscape()
    regent(True)
    regent(False)
    titan()
    sail()
