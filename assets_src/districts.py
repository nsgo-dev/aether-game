"""Kiln architecture and vegetation for the five travel districts, in metres."""

from math import cos, sin, tau

from field import (
    BARK,
    BRONZE,
    GOLD,
    INK,
    JADE,
    LIGHT,
    MARBLE,
    OAK,
    PEARL,
    SEA,
    SIDES,
    SLATE,
    SNOW,
    STONE,
    band,
    blade,
    export,
    jewel,
    loft,
    oval,
    profile,
    shaft,
    sweep,
    hoop,
    radial,
)

RED, TILE, WHITE, LAPIS, COBALT = "d63423 223a4b fffcee 193977 2364d1".split()
CLAY, HONEY, SHADE, FIR, FROST = "b75432 ecc075 b27547 194b49 dbf2ff".split()


def tiers(x, z, steps, c):
    loft([[(x - w, y, z - d), (x - w, y, z + d), (x + w, y, z + d), (x + w, y, z - d)] for y, w, d in steps], c)


def box(x, y, z, w, h, d, c):
    tiers(x, z, [(y - h / 2, w / 2, d / 2), (y + h / 2, w / 2, d / 2)], c)


def post(x, z, y, h, r, c, n=8):
    band(y, h, r, r, c, n, x=x, z=z)


def frame(x, y, z, w, h, trim, glass):
    box(x, y, z, w, h, 0.14, trim)
    box(x, y, z + 0.08, w * 0.78, h * 0.8, 0.08, glass)
    box(x, y, z + 0.15, 0.076, h, 0.05, trim)
    box(x, y, z + 0.15, w, 0.08, 0.05, trim)
    box(x, y - h * 0.5, z, w + 0.24, 0.14, 0.44, trim)


def lantern(x, y, z):
    post(x, z, y + 0.45, 0.38, 0.035, BRONZE)
    oval((x, y, z), (0.34, 0.46, 0.34), RED, 8)
    for s in SIDES:
        post(x, z, y + s * 0.39 - 0.065, 0.13, 0.22, GOLD)
    post(x, z, y - 0.82, 0.36, 0.056, RED)


def roof(x, y, z, w, d, h, c, trim):
    # Three pitches with kicked-up hips and a contrasting fascia.
    tiers(x, z, [(y - 0.16, w * 0.96, d * 0.96), (y, w, d)], trim)
    tiers(x, z, [(y, w, d), (y + 0.21 * h, 0.62 * w, 0.64 * d), (y + h, 0.28 * w, 0.09 * d)], c)
    box(x, y + h, z, 0.75 * w, 0.18, 0.23, trim)
    for i in SIDES:
        for j in SIDES:
            a = (x + i * w * 0.28, y + h, z + j * d * 0.09)
            b = (x + i * w * 0.62, y + 0.21 * h + 0.06, z + j * d * 0.64)
            e = (x + i * w, y + 0.06, z + j * d)
            shaft(a, b, 0.076, 0.096, trim, 6)
            shaft(b, e, 0.096, 0.12, trim, 6)
            shaft(e, (e[0] + i * 0.26, y + 0.44, e[2] + j * 0.23), 0.115, 0.025, trim, 6)


def water_town():
    box(0, 1.7, 0, 6, 4.4, 4.9, WHITE)
    box(0, 0.26, 0, 6.2, 0.63, 5.1, STONE)
    for i in SIDES:
        for k in SIDES:
            box(i * 2.88, 1.94, k * 2.42, 0.25, 3.91, 0.24, BARK)
        box(i * 3, 2.2, 0, 0.21, 4.8, 5.3, WHITE)
        for z in [-1.75, 0, 1.75]:
            box(i * 3.11, 4.32, z, 0.31, 0.55, 1.9, TILE)
        frame(i * 1.82, 2.17, 2.52, 1.31, 1.57, BARK, LIGHT)
        lantern(i * 1.22, 2.92, 3.1)
    box(0, 1.37, 2.56, 1.78, 2.74, 0.28, BARK)
    for i in range(-3, 4):
        box(0.214 * i, 1.81, 2.715, 0.094, 1.18, 0.09, OAK)
    roof(0, 3.75, 0, 3.6, 3.14, 1.37, TILE, SLATE)
    box(0, 3.49, 2.8, 6.6, 0.23, 1, BARK)
    box(0, 3.22, 2.99, 1.8, 0.5, 0.31, SEA)
    for i in (-1, 0, 1):
        jewel((i * 0.42, 3.04, 3.19), (i * 0.42, 3.42, 3.19), 0.13, GOLD, 4)
    for i in range(-9, 10):
        box(i * 0.34, 3.63, 3.15, 0.13, 0.19, 0.77, BARK)
    for side in SIDES:
        for j in range(3):
            x = side * 3.14
            z = -1.62 + j * 1.62
            box(x, 2.2, z, 0.18, 1.68, 1.32, BARK)
            box(x + side * 0.1, 2.2, z, 0.04, 1.38, 1.08, LIGHT)
            for k in range(5):
                box(x + side * 0.14, 2.2, z - 0.4 + 0.2 * k, 0.058, 1.56, 0.045, BARK)
            for k in range(3):
                box(x + side * 0.14, 1.74 + 0.46 * k, z, 0.06, 0.057, 1.19, BARK)
        for j in range(5):
            box(side * 2.02, 0.94, 2.84 + j * 0.04, 1.84, 0.11, 0.07, BARK)
    for sign in SIDES:
        x = sign * 1.82
        for j in range(-2, 3):
            box(x + j * 0.205, 2.17, 2.688, 0.037, 1.34, 0.052, BARK)
        for j in range(-1, 2):
            box(x, 2.17 + j * 0.43, 2.692, 1.13, 0.037, 0.046, BARK)
        for j in range(4):
            xx = x + (j - 1.5) * 0.246
            shaft((xx - 0.123, 2.61, 2.71), (xx, 2.8, 2.71), 0.021, 0.021, GOLD, 4)
            shaft((xx, 2.8, 2.71), (xx + 0.123, 2.61, 2.71), 0.021, 0.021, GOLD, 4)
        box(sign * 0.41, 0.57, 2.727, 0.695, 0.82, 0.08, OAK)
        jewel((sign * 0.12, 0.85, 2.838), (sign * 0.12, 1.12, 2.838), 0.099, GOLD, 6)
        for k in range(7):
            post(sign * 1.22, 3.1, 2.648 + k * 0.087, 0.018, 0.354 - 0.011 * (k - 3) ** 2, "ffb43b", 12)
    for j in range(3):
        box(0, 0.15 - j * 0.065, 2.93 + j * 0.205, 2.14 + j * 0.17, 0.12, 0.28, STONE)
    export("canal_house", vertex_ao=0.78, ao_distance=0.47, ao_triangles=4250)

    box(0, 0.12, 0, 6, 0.38, 5.1, STONE)
    for x in (-2.39, 0, 2.39):
        for z in (-1.98, 1.98):
            post(x, z, 0.21, 3.5, 0.165, RED)
            post(x, z, 0.22, 0.4, 0.27, SLATE)
            post(x, z, 3.2, 0.35, 0.25, GOLD)
            lantern(x, 2.98, z * 1.34)
    for s in SIDES:
        box(0, 3.59, 2.14 * s, 6, 0.46, 0.33, SEA)
        box(s * 2.45, 1, 0, 0.15, 0.19, 4.35, RED)
    roof(0, 3.86, 0, 3.6, 3.28, 1.57, SEA, TILE)
    roof(0, 5.02, 0, 2.56, 2.28, 1.61, SEA, GOLD)
    jewel((0, 6.55, 0), (0, 7.59, 0), 0.27, GOLD)
    export("tea_pavilion", vertex_ao=0.78, ao_distance=0.55, ao_triangles=3200)


def river_punt():
    # A punt with a woven barrel canopy and a timber sculling oar.
    loft(
        [
            [(x, y, z) for x, z in [(-w, -1.9), (0, -2.53), (w, -1.9), (w, 1.85), (0, 2.5), (-w, 1.85)]]
            for w, y in [(0.43, -0.21), (0.71, 0.29)]
        ],
        BARK,
    )
    box(0, 0.3, 0, 1.23, 0.12, 3.6, OAK)
    # Planked gunwales and brass rubbing strips follow the six corners of the hull.
    for y, w, c in [(0.16, 0.65, RED), (0.3, 0.71, HONEY)]:
        rail = [(-w, -1.9), (0, -2.53), (w, -1.9), (w, 1.85), (0, 2.5), (-w, 1.85)]
        for (x, z), (u, v) in zip(rail, rail[1:] + rail[:1]):
            shaft((x, y, z), (u, y, v), 0.044, 0.044, c, 6)
    for side in SIDES:
        for i in range(5):
            box(side * 0.665, 0.42, -1.44 + i * 0.68, 0.089, 0.35, 0.092, BRONZE)
        box(side * 0.665, 0.59, -0.13, 0.089, 0.076, 3.16, OAK)

    # Curved bamboo mat with narrow laths over contrasting end hoops.
    def arch(i, z, offset=0):
        a = i * tau / 36
        return ((0.69 + offset) * cos(a), 0.38 + (0.94 + offset) * sin(a), z)

    for i in range(18):
        loft([[arch(j, z, d) for j, d in [(i, 0), (i + 1, 0), (i + 1, -0.032), (i, -0.032)]] for z in (-1.31, 0.29)], (HONEY, "daad65", "f2c989")[i % 3])
        shaft(arch(i, -1.33), arch(i, 0.31), 0.013, 0.013, OAK, 5)
        for z in (-1.31, -0.51, 0.29):
            shaft(arch(i, z, 0.012), arch(i + 1, z, 0.012), 0.031, 0.031, BARK, 6)
    shaft((-0.9, 1.2, 1.25), (0.84, -0.12, 2.23), 0.046, 0.066, BRONZE, 6)
    post(-0.47, 1.27, 0.22, 1.68, 0.055, BARK)
    box(-0.25, 1.88, 1.27, 0.61, 0.073, 0.074, BRONZE)
    lantern(0.01, 1.19, 1.27)
    for k in range(5):
        box(0, 0.36, 0.58 + 0.22 * k, 1.28, 0.053, 0.184, OAK)
    export("river_punt", vertex_ao=0.7, ao_distance=0.27, ao_triangles=3600)


def shrine():
    for s in SIDES:
        x = 2.44 * s
        shaft((x, -0.18, 0), (x * 0.9, 5.92, 0), 0.33, 0.24, RED, 12)
        post(x, 0, -0.18, 0.84, 0.39, TILE)
        post(x, 0, 0.62, 0.14, 0.4, GOLD)
        post(x * 0.91, 0, 5.34, 0.38, 0.44, TILE)
    box(0, 4.32, 0, 6.88, 0.32, 0.32, RED)
    box(0, 5.41, 0, 7.61, 0.41, 0.58, RED)
    box(0, 5.71, 0, 7.83, 0.21, 0.69, TILE)
    for s in SIDES:
        shaft((s * 3.8, 5.72, 0), (s * 4.42, 5.97, 0), 0.28, 0.05, TILE, 5)
    box(0, 4.86, 0.27, 0.96, 1.42, 0.23, GOLD)
    box(0, 4.86, 0.408, 0.8, 1.24, 0.06, TILE)
    jewel((0, 4.38, 0.46), (0, 5.34, 0.46), 0.25, LIGHT, 4)
    for x in [-1.6, -0.8, 0, 0.8, 1.6]:
        jewel((x, 3.76 + 0.12 * abs(x), 0), (x, 4.21, 0), 0.1, WHITE, 4)
    for i in range(24):
        x = -2.4 + i * 0.2
        y = 3.39 + 0.11 * x * x
        shaft((x, y, 0.21), (x + 0.2, 3.39 + 0.11 * (x + 0.2) ** 2, 0.21), 0.072, 0.086, HONEY, 7)
        if i % 3 == 0:
            for j in range(3):
                u = x + 0.13 * (j % 2)
                shaft((u, y - j * 0.19, 0.21), (x + 0.13 * (1 - j % 2), y - (j + 1) * 0.19, 0.21), 0.097, 0.082, SNOW, 4, 0.34)
    export("vermilion_gate", vertex_ao=0.78, ao_distance=0.56, ao_triangles=1820)

    for i in range(4):
        y, w = i * 2.66, 3.1 - i * 0.38
        box(0, y + 0.22, 0, w * 2.3, 0.27, w * 2.3, RED)
        box(0, y + 1.29, 0, w * 1.73, 2.68, w * 1.73, MARBLE)
        for s in SIDES:
            for a in (-0.75, 0, 0.75):
                box(w * a, y + 1.3, s * w * 0.87, 0.24, 2.55, 0.24, RED)
                box(s * w * 0.87, y + 1.3, w * a, 0.24, 2.55, 0.24, RED)
            for a in SIDES:
                box(a * w * 0.39, y + 1.42, s * w * 0.88, w * 0.44, 1.19, 0.16, BARK)
                box(s * w * 0.88, y + 1.42, a * w * 0.39, 0.16, 1.19, w * 0.44, BARK)
            box(0, y + 2.08, s * w * 0.91, 2 * w, 0.19, 0.31, GOLD)
        roof(0, y + 2.37, 0, w * 1.36, w * 1.36, 1.71, TILE, RED)
    post(0, 0, 11.75, 3.48, 0.12, GOLD)
    for i in range(7):
        band(12.03 + i * 0.36, 0.16, 0.58 - 0.053 * i, 0.44 - 0.053 * i, GOLD)
    jewel((0, 14.97, 0), (0, 16, 0), 0.3, GOLD)
    export("hill_pagoda", vertex_ao=0.78, ao_distance=0.73, ao_triangles=3450)

    for i in range(9):
        a = i * 2.4
        x, z = cos(a), sin(a)
        shaft((0, 0.58, 0), (1.48 * x, -0.14, 1.48 * z), 0.23, 0.048, BARK, 7)
    shaft((0, -0.44, 0), (0.32, 2.3, 0), 0.53, 0.31, BARK, 11)
    shaft((0.32, 2.3, 0), (-0.25, 4.6, -0.18), 0.32, 0.139, BARK, 9)
    for i in range(9):
        a = i * 2.4
        r = 2.35 - 0.46 * max(i - 5, 0)
        x, z = r * cos(a), r * sin(a)
        y = 3.75 + i * 0.33
        start = (0.32, 2.15, 0) if i < 5 else (-0.25, 4.42, -0.18)
        bend = (x * 0.72, y - 1.13, z * 0.79)
        shaft(start, bend, 0.23, 0.136, BARK, 8)
        shaft(bend, (x, y, z), 0.149, 0.071, BARK, 7)
        for j in range(4):
            t = a + j * 2.4
            end = (x + 0.96 * cos(t), y + 0.19 + 0.29 * j, z + 1.15 * sin(t))
            shaft(bend if j == 0 else (x, y, z), end, 0.077, 0.021, BARK, 6)
    export("flower_cherry")

    profile((0, -0.2, 0), (0, 1.48, 0), [(0, 0.39), (0.25, 0.44), (0.31, 0.19), (0.78, 0.15), (0.87, 0.38), (1, 0.38)], STONE, 6)
    post(0, 0, 1.47, 0.48, 0.29, LIGHT, 6)
    for x in SIDES:
        for z in SIDES:
            box(x * 0.23, 1.7, z * 0.23, 0.064, 0.56, 0.064, INK)
    tiers(0, 0, [(1.92, 0.54, 0.54), (2.23, 0.13, 0.13)], TILE)
    band(2.2, 0.27, 0.13, 0.035, GOLD, 8)
    export("stone_light")


def fjord():
    for large in (False, True):
        c = FIR if large else "a3332d"
        w, d = (3.7, 4.15) if large else (2.8, 2.87)
        box(0, 1.67, 0, w * 2, 4.34, d * 2, c)
        box(0, 0.27, 0, w * 2 + 0.22, 0.74, d * 2 + 0.22, STONE)
        for s in SIDES:
            for a in SIDES:
                box(s * w, 1.93, a * d, 0.33, 3.86, 0.35, BARK)
                frame(s * w * 0.61, 2.18, a * d, 1.12, 1.47, MARBLE, LIGHT)
                box(a * w, 2.08, s * d * 0.47, 0.24, 1.68, 1.17, BARK)
                box(a * (w + 0.13), 2.08, s * d * 0.47, 0.06, 1.3, 0.87, LIGHT)
            box(0, 1.27, s * d, 1.68, 2.54, 0.3, BARK)
            box(0, 1.23, s * (d + 0.18), 1.29, 2.42, 0.11, OAK)
            for i in range(6):
                box(0, 0.81 + i * 0.51, s * (d + 0.02), w * 2, 0.057, 0.05, BARK)
        for i in range(3 if large else 1):
            y = 3.66 + i * 2.49
            a, b = w - i * 0.98, d - i * 1.05
            rise = 3.59 if large else 2.93
            tiers(0, 0, [(y, a, b), (y + rise, 0.1, b)], c)
            tiers(0, 0, [(y - 0.2, a + 0.67, b + 0.61), (y + rise + 0.37, 0.16, b + 0.61)], BARK)
            for s in SIDES:
                shaft((s * (a + 0.42), y - 0.08, b + 0.65), (-s * 0.65, y + rise + 0.87, b + 0.65), 0.164, 0.103, OAK, 6)
            tiers(0, 0, [(y + 0.04, a + 0.68, b + 0.54), (y + rise + 0.56, 0.18, b + 0.54)], FROST)
            if i == 0:
                frame(0, y + 1.12, b + 0.65, 1.16, 1.17, BARK, LIGHT)
            if large and i < 2:
                box(0, y + 2.77, 0, (a - 0.97) * 2, 2.65, (b - 1.02) * 2, c)
        if large:
            post(0, 0, 12.72, 2.27, 0.12, GOLD)
            jewel((0, 14.7, 0), (0, 15.73, 0), 0.27, GOLD)
        else:
            box(1.57, 5.38, -1.35, 0.77, 2.27, 0.83, BRONZE)
            box(1.57, 6.5, -1.35, 1.01, 0.21, 0.98, FROST)
        for s in SIDES:
            post(s * 1.28, d + 1.41, -0.32, 3.32, 0.128, OAK)
            for j in range(6):
                post(s * 1.28, d + 0.39 + j * 0.28, 0.16, 0.81, 0.046, BARK, 6)
            box(s * 1.28, 0.94, d + 1.04, 0.16, 0.11, 1.68, OAK)
            for j in range(9):
                x = s * (0.49 + j * 0.29)
                y = 3.58 + (w - abs(x)) * 0.92
                shaft((x, y, d + 0.72), (x, y - 0.42 - 0.33 * sin(j), d + 0.72), 0.084, 0.005, FROST, 5)
        box(0, 0.1, d + 0.87, 2.98, 0.24, 1.85, OAK)
        box(0, 3.01, d + 0.87, 3.32, 0.24, 1.93, BARK)
        box(0, 3.18, d + 0.87, 3.36, 0.16, 1.98, FROST)
        for side in SIDES:
            for k in range(6):
                y = 0.82 + 0.49 * k
                shaft((side * w, y, d - 0.27), (side * w, y, d + 0.28), 0.19, 0.19, BRONZE, 9)
                shaft((side * w, y, d + 0.28), (side * w, y, d + 0.31), 0.15, 0.15, SHADE, 9)
            for j in SIDES:
                shaft((side * 1.28, 2.13, d + 1.4), (side * 1.28 + j * 0.51, 2.91, d + 1.4), 0.078, 0.078, OAK, 6)
            for k in range(4):
                z = d + 1.64 - k * 0.44
                box(side * 0.66, 3.33, z, 1.31, 0.143, 0.401, FROST)
            for k in range(7):
                y = 0.45 + 0.37 * k
                box(side * 0.417, y, d + 0.258, 0.087, 0.098, 0.057, GOLD)
        export("timber_hall" if large else "red_cabin", vertex_ao=0.78, ao_distance=0.57, ao_triangles=3550 if large else 3250)

    shaft((0, -0.6, 0), (0, 8.81, 0), 0.34, 0.052, BARK, 10)
    for i in range(63):
        a = i * 2.39996
        t = i / 63
        r = 0.43 + (1 - t) * (2.21 + 0.27 * sin(a * 4))
        y = 1.52 + 7.21 * t
        shaft((0, y, 0), (0.78 * r * sin(a), y + 0.78 * (t * 1.91 - 0.86) + 0.31, 0.78 * r * cos(a)), 0.085, 0.023, BARK, 5)
    export("snow_spruce")


def desert():
    for i in range(14):
        y = i * 1.17
        r = 10.45 - i * 0.71
        tiers(0, 0, [(y - 0.1, r, r), (y + 1.09, r - 0.52, r - 0.52)], [HONEY, "eab068", "f2c989"][i % 3])
    tiers(0, 0, [(16.28, 0.88, 0.88), (18.13, 0.04, 0.04)], GOLD)
    box(0, 1.21, 10.46, 3.81, 2.57, 0.37, SHADE)
    box(0, 1, 10.69, 2.31, 2.15, 0.13, BARK)
    export("sun_pyramid")

    for s in SIDES:
        x = s * 5.29
        tiers(x, 0, [(-0.46, 3.56, 2.18), (8.33, 2.89, 1.56)], HONEY)
        box(x, 8.34, 0, 6.17, 0.24, 3.44, LAPIS)
        tiers(x, 0, [(8.41, 3.11, 1.76), (9, 3.54, 2.17)], GOLD)
        box(x, 9.03, 0, 7.04, 0.26, 4.3, CLAY)
        for j in SIDES:
            shaft((x + j * 2.44, 0.24, 2.2), (x + j * 2.23, 8.34, 1.61), 0.183, 0.134, SEA, 8)
        for j in SIDES:
            post(x + j * 2, 2.34, -0.3, 8.17, 0.083, GOLD)
            for k in range(9):
                box(x + j * 1.76, 7.47 - k * 0.38, 2.36, 0.43, 0.38, 0.088, LAPIS if k % 3 else CLAY)
            for k in range(6):
                box(x + j * 1.48, 1.14 + k * 0.32, 2.2, 0.57, 0.13, 0.11, LAPIS)
        box(x, 4.8, 2.16, 4.28, 4.33, 0.23, "987632")
        for y in (2.66, 6.99):
            box(x, y, 2.28, 4.48, 0.156, 0.16, GOLD)
        for j in range(13):
            box(x - 2.79 + 0.46 * j, 8.72, 1.99, 0.24, 0.47, 0.18, SEA if j % 2 else LAPIS)
    box(0, 5.76, 0, 5.67, 1.28, 3.18, SHADE)
    box(0, 6.4, 0, 6, 0.25, 3.51, LAPIS)
    # A stepped sun disk with two fans of chased feathers above the opening.
    profile((0, 6.06, 1.54), (0, 6.06, 2.01), [(0, 0.82), (0.53, 0.94), (0.9, 0.91), (1, 0.86)], GOLD, 24)
    shaft((0, 6.06, 1.98), (0, 6.06, 2.05), 0.73, 0.69, LAPIS, 24)
    profile((0, 6.06, 2.03), (0, 6.06, 2.28), [(0, 0.55), (0.64, 0.48), (1, 0.23)], "ff7a29", 20)
    for i in range(12):
        a = i * tau / 12
        shaft((0.53 * cos(a), 6.06 + 0.53 * sin(a), 2.066), (0.83 * cos(a), 6.06 + 0.83 * sin(a), 2.055), 0.065, 0.018, GOLD, 5)
    for s in SIDES:
        for i in range(5):
            box(s * (1.04 + 0.36 * i), 5.98, 1.7, 0.3, 1.06 - 0.14 * i, 0.16, SEA if i % 2 else LAPIS)
            blade(
                (s * (0.73 + 0.29 * i), 6.29, 1.83),
                (s * (1.38 + 0.37 * i), 5.37 + 0.127 * i, 1.88),
                0.165,
                JADE if i % 2 else GOLD,
                curve=s * 0.079,
            )
        sweep(GOLD, [(s * 0.72, 6.36, 1.85), (s * 1.51, 6.35, 1.86), (s * 2.88, 6.46, 1.84)], radius=0.08, segments=6)
    export("sun_gate", vertex_ao=0.78, ao_distance=0.64, ao_triangles=3480)

    profile((0, -0.27, 0), (0, 6.22, 0), [(0, 0.89), (0.09, 0.89), (0.12, 0.59), (0.76, 0.51), (0.91, 1), (1, 1.04)], HONEY, 12)
    for y, r, c in [(0.31, 0.9, SHADE), (1, 0.62, LAPIS), (1.26, 0.61, JADE), (4.38, 0.56, CLAY), (5.54, 1, LAPIS), (5.88, 1.05, GOLD)]:
        post(0, 0, y, 0.22, r, c, 12)
    box(0, 6.28, 0, 2.12, 0.25, 2.12, SHADE)
    for i in range(16):
        a = tau * i / 16
        shaft(radial(a, 0.584, 1.54), radial(a, 0.523, 4.31), 0.041, 0.034, SHADE, 6)
        blade(radial(a, 0.58, 4.59), radial(a, 1.05, 5.62), 0.136, JADE if i % 2 else LAPIS, radial(a, 1, 0), 0.061)
        jewel(radial(a, 0.612, 1.51), radial(a, 0.635, 1.99), 0.071, GOLD, 5)
    export("lotus_column", vertex_ao=0.78)

    for i in range(13):
        band(i * 0.39 - 0.24, 0.48, 0.31, 0.393, SHADE if i % 2 else BRONZE, 8, x=i * 0.044)
    for i in range(16):
        a = i * 2.4
        oval((0.55 + 0.32 * cos(a), 4.75 + 0.26 * sin(7 * a), 0.32 * sin(a)), (0.17, 0.23, 0.17), BRONZE, 6)
    export("date_palm")


def coast():
    for dome in (False, True):
        color = WHITE
        box(0, 1.14, 0, 5.47, 5, 4.85, color)
        box(0, 3.63, 0, 5.65, 0.31, 5.03, MARBLE)
        for s in SIDES:
            frame(s * 1.77, 1.9, 2.48, 1.06, 1.47, COBALT, INK)
            for j in SIDES:
                box(s * 2.74, 2.06, j * 1.11, 0.16, 1.38, 0.81, COBALT)
                box(s * 2.82, 2.06, j * 1.11, 0.075, 1.12, 0.51, LAPIS)
                box(s * 2.84, 1.34, j * 1.11, 0.3, 0.15, 1.04, MARBLE)
        box(0, 1, 2.51, 1.39, 2.32, 0.21, COBALT)
        shaft((0, 2.14, 2.49), (0, 2.14, 2.64), 0.69, 0.69, COBALT, 16)
        for x in [-0.4, 0, 0.4]:
            box(x, 1.12, 2.64, 0.055, 1.87, 0.09, LAPIS)
        if dome:
            post(0, 0, 3.65, 1.68, 1.96, WHITE, 18)
            for i in range(12):
                a = tau * i / 12
                post(1.95 * cos(a), 1.95 * sin(a), 4, 0.93, 0.16, LAPIS)
            post(0, 0, 5.17, 0.28, 2.18, LAPIS, 24)
            profile((0, 5.39, 0), (0, 7.92, 0), [(sin(i * 0.22), 2.16 * cos(i * 0.22)) for i in range(8)], COBALT, 24)
            post(0, 0, 7.83, 0.61, 0.108, GOLD)
            oval((0, 8.46, 0), (0.22, 0.23, 0.22), GOLD)
        else:
            box(-0.71, 4.64, -0.59, 3.77, 2.26, 3.39, WHITE)
            box(-0.71, 5.85, -0.59, 3.95, 0.24, 3.56, MARBLE)
            frame(-0.61, 4.71, 1.16, 1.01, 1.24, COBALT, LAPIS)
            for i in range(11):
                box(-2.31 + 0.46 * i, 4.04, 2.47, 0.078, 0.69, 0.092, COBALT)
            box(0, 4.41, 2.47, 5.12, 0.13, 0.18, WHITE)
            for i in range(5):
                box(-2.67, 4.09, -1.8 + i * 0.78, 0.14, 0.71, 0.14, WHITE)
            box(-2.67, 4.46, 0, 0.14, 0.12, 4.8, COBALT)
        for i in range(3):
            box(0, 0.12 * i, 3.14 - 0.22 * i, 2.25 - 0.21 * i, 0.2, 0.44, MARBLE)
        for sign in SIDES:
            box(sign * 0.785, 1.18, 2.61, 0.16, 2.23, 0.29, MARBLE)
            box(sign * 0.785, 2.21, 2.63, 0.27, 0.17, 0.34, WHITE)
            box(sign * 0.29, 1.37, 2.729, 0.41, 0.81, 0.066, LAPIS)
            box(sign * 0.29, 0.612, 2.729, 0.41, 0.48, 0.066, LAPIS)
            jewel((sign * 0.109, 1.02, 2.81), (sign * 0.109, 1.26, 2.81), 0.085, GOLD, 6)
            for j in SIDES:
                x = sign * 1.77 + j * 0.64
                box(x, 1.89, 2.676, 0.26, 1.46, 0.084, COBALT)
                for k in range(7):
                    box(x, 1.36 + 0.18 * k, 2.737, 0.225, 0.053, 0.073, LAPIS)
            # Iron strap hinges, a projecting stone sill and a pair of ring pulls.
            box(sign * 1.77, 1.096, 2.674, 1.54, 0.106, 0.42, MARBLE)
            for y in (0.54, 1.7):
                box(sign * 0.551, y, 2.757, 0.188, 0.052, 0.041, INK)
                post(sign * 0.643, 2.776, y - 0.068, 0.136, 0.032, BRONZE)
            hoop((sign * 0.11, 1.039, 2.856), (0, 0, 1), 0.068, 0.014, GOLD, n=14, sides=5)
        # A fanlight under the stone arch with a recessed, radial grille.
        shaft((0, 2.14, 2.63), (0, 2.14, 2.674), 0.555, 0.555, LAPIS, 24)
        box(0, 1.885, 2.707, 1.322, 0.113, 0.108, COBALT)
        for j in range(7):
            a = j * tau / 12
            shaft((0, 2.14, 2.688), (0.542 * cos(a), 2.14 + 0.542 * sin(a), 2.688), 0.016, 0.019, MARBLE, 6)
        for j in range(15):
            a, b = j * tau / 30, (j + 1) * tau / 30
            loft(
                [
                    [(r * cos(t), 2.21 + r * sin(t), z) for r, z in [(0.691, 2.49), (0.89, 2.49), (0.89, 2.76), (0.691, 2.76)]]
                    for t in (a + 0.006, b - 0.006)
                ],
                WHITE if j % 2 else MARBLE,
            )
        export("azure_dome" if dome else "white_villa", vertex_ao=0.78, ao_distance=0.51, ao_triangles=3750 if dome else 3200)

    post(0, 0, -0.6, 3, 0.16, BARK)
    shaft((0, 1, 0), (0, 7.6, 0), 0.22, 0.04, BARK, 7)
    export("cypress")


def windmill():
    band(-0.82, 6.78, 2.33, 1.78, WHITE, 16)
    band(5.8, 2.57, 2.16, 0.1, CLAY, 16)
    box(0, 1, 2.19, 1.24, 2.11, 0.25, COBALT)
    # Stone courses, roof flashing, door straps and an iron-banded bearing.
    for y in (0.1, 0.39, 5.58):
        r = 2.33 - (y + 0.82) * 0.55 / 6.78
        band(y, 0.115, r + 0.069, r + 0.055, MARBLE, 16)
    for i in range(6):
        y = 5.78 + i * 0.41
        r = 2.16 - (y - 5.8) * 2.06 / 2.57
        band(y, 0.13, r + 0.081, r - 0.008, "90382a", 16)
    for x in SIDES:
        post(x * 0.696, 2.18, 0, 2.14, 0.099, MARBLE)
        for y in (0.48, 1.61):
            box(x * 0.43, y, 2.32, 0.38, 0.078, 0.038, INK)
    box(0, 2.12, 2.18, 1.76, 0.16, 0.42, MARBLE)
    shaft((0, 6.95, 0.8), (0, 6.95, 2.56), 0.39, 0.25, OAK, 12)
    for z in (1.97, 2.35):
        shaft((0, 6.95, z), (0, 6.95, z + 0.083), 0.354, 0.354, INK, 12)
    export("sail_mill", vertex_ao=0.78, ao_distance=0.62, ao_triangles=1800)

    # Model the moving assembly around its local axle. Each panel bows out of the rotor plane.
    shaft((0, 0, -0.15), (0, 0, 0.18), 0.34, 0.3, BRONZE, 16)
    shaft((0, 0, 0.18), (0, 0, 0.24), 0.24, 0.21, GOLD, 12)
    for i in range(10):
        a = i * tau / 10 + 0.15
        def point(r, side, z):
            return (r * cos(a) - side * sin(a), r * sin(a) + side * cos(a), z)

        shaft(point(0.19, 0, 0), point(4.53, 0, 0), 0.084, 0.043, BRONZE, 6)
        for radius in (0.55, 3.94):
            shaft(point(radius, 0, 0), point(radius + 0.09, 0, 0), 0.095, 0.095, HONEY, 6)
        for start, end, fabric in [(0.02, 0.84, SNOW), (0.84, 0.91, COBALT), (0.91, 1, WHITE)]:
            rings = []
            for r, chord in [(0.91, 0.08), (2.46, 0.72), (3.92, 1.37)]:
                def cloth(t, dz):
                    return point(r, t * chord, -0.06 + chord * (0.17 * t + 0.13 * sin(t * tau / 2)) + dz)
                mid = (start + end) / 2
                rings.append([cloth(t, dz) for t, dz in [(start, 0), (mid, 0), (end, 0), (end, 0.024), (mid, 0.024), (start, 0.024)]])
            loft(rings, fabric)
        shaft(point(3.92, 1.37, 0.18), point(3.66, 2.66, 0), 0.019, 0.019, OAK, 5)
    export("sail_rotor", vertex_ao=0.74, ao_distance=0.32, ao_triangles=2400)


def quayside():
    for i in range(12):
        box(0, -0.034, -1.81 + 0.33 * i, 10, 0.12, 0.312, OAK if i % 3 else BRONZE)
    for sign in SIDES:
        for x in (-4.68, -3, -1.5, 1.5, 3, 4.68):
            post(x, sign * 1.87, -1.5, 2.32, 0.108, BARK)
            post(x, sign * 1.87, 0.8, 0.092, 0.15, GOLD)
        for x in (-3, 3):
            box(x, 0.61, sign * 1.87, 3.47, 0.12, 0.13, BARK)
            box(x, 0.23, sign * 1.87, 3.47, 0.089, 0.12, RED)
    export("timber_quay")

    for i in range(9):
        x = -1.5 + i * 0.375
        box(x, 0.21, 0, 0.34, 0.48, 0.72, WHITE)
        box(x, 0.49, 0, 0.36, 0.12, 0.82, MARBLE)
    export("bougainvillea")


def canal_masonry():
    # Match the walkable parabola in world.DistrictRoof to within 4 mm at mid-span of each slab.
    def arch(x):
        return 2.25 * (1 - (x / 6) ** 2)

    def ribbon(xs, z, top, bottom, width, color):
        loft([[(x, arch(x) + h, z + dz) for h, dz in (
            (top, -width / 2), (bottom, -width / 2), (bottom, width / 2), (top, width / 2)
        )] for x in xs], color)

    # Recess the dark mortar bed. The stone courses descend into the bank below the ramp at both ends.
    stones = ("849199", "a6b2b6", "949fa8", "b5bdb9", "8c9ca6")
    xs = [i / 2 for i in range(-12, 13)]
    ribbon(xs, 0, -0.004, -0.54, 2.85, TILE)
    for i, x in enumerate(xs[:-1]):
        ribbon((x + 0.006, x + 0.494), 0, 0, -0.13, 2.9, ("c9ceca", "bdc4c5", "c2c9ca")[i % 3])
        for s in SIDES:
            ribbon((x + 0.012, x + 0.488), s * 1.414, -0.114, -0.55, 0.136, stones[(i * 3) % 5])
    for s in SIDES:
        for j in range(4):
            x = 4.4 + j * 0.4
            left, right = sorted((s * (x + 0.006), s * (x + 0.394)))
            loft([[(u, y, z) for y, z in (
                (arch(u) - 0.28, -1.44), (-1.14, -1.44), (-1.14, 1.44), (arch(u) - 0.28, 1.44)
            )] for u in (left, right)], stones[j])
        box(s * 5.2, -1.16, 0, 1.66, 0.28, 3.07, TILE)
        for y in (-0.87, -0.56):
            box(s * 5.2, y, 0, 1.62, 0.045, 2.95, SLATE)

    for s in SIDES:
        z = 1.32 * s
        ribbon(xs, z, 0.115, -0.08, 0.29, SLATE)
        ribbon(xs, z, 0.314, 0.22, 0.11, RED)
        ribbon(xs, z, 0.916, 0.777, 0.165, BARK)
        for x in range(-6, 7):
            y = arch(x)
            box(x, y + 0.52, z, 0.145, 1.03, 0.145, RED)
            box(x, y + 0.145, z, 0.234, 0.22, 0.234, TILE)
            tiers(x, z, [(y + 0.995, 0.132, 0.132), (y + 1.155, 0.041, 0.041)], GOLD)
        for x in range(-6, 6):
            # Sloped diamond panels follow the handrail.
            mid = x + 0.5
            for d in SIDES:
                a = mid + d * 0.45
                for h in (0.29, 0.805):
                    shaft((a, arch(a) + 0.54, z), (mid, arch(mid) + h, z), 0.04, 0.04, RED, 3)
        # A dark, stepped central keystone with a gold inset on both faces.
        tiers(0, s * 1.46, [(1.57, 0.19, 0.12), (2.14, 0.32, 0.12)], SEA)
        jewel((0, 1.63, s * 1.594), (0, 2.09, s * 1.594), 0.145, GOLD, 4)

    for x in (-4, 4):
        y = arch(x)
        box(x, y + 1.56, 1.32, 0.14, 1.36, 0.14, BARK)
        box(x, y + 2.12, 1.77, 0.14, 0.14, 1.22, BARK)
        shaft((x, y + 1.6, 1.32), (x, y + 2.12, 1.87), 0.065, 0.065, BARK, 4)
        box(x, y + 2.27, 1.32, 0.21, 0.11, 0.21, GOLD)
        lantern(x, y + 1.31, 2.16)
        for h, r in [(-0.21, 0.31), (0, 0.349), (0.21, 0.31)]:
            post(x, 2.16, y + 1.3 + h, 0.021, r, "ffac42")
    export("moon_bridge", vertex_ao=0.78, ao_distance=0.46, ao_triangles=4950)

    # Half-bond coursing with flush end blocks so neighbouring five-metre runs tile.
    box(0, -0.39, 0, 4.99, 1.32, 0.64, TILE)
    for row in range(4):
        for i in range(11):
            left = -2.5 + i * 0.5 - 0.25 * (row % 2)
            a, b = max(-2.5, left), min(2.5, left + 0.5)
            if b > a:
                box((a + b) / 2, -0.885 + row * 0.33, 0, b - a - 0.017, 0.311, 0.716, stones[(i + 2 * row) % 5])
    for i in range(10):
        box(-2.25 + i * 0.5, 0.28, 0, 0.493, 0.135, 0.86, ("b4bdc6", "99aabd")[i % 2])
    for x in (-2.14, 0, 2.14):
        box(x, 0.68, 0, 0.145, 0.82, 0.145, RED)
        box(x, 0.408, 0, 0.25, 0.18, 0.25, TILE)
        tiers(x, 0, [(1.052, 0.12, 0.12), (1.12, 0.12, 0.12), (1.218, 0.04, 0.04)], GOLD)
    box(0, 1, 0, 5, 0.11, 0.14, BARK)
    box(0, 0.546, 0, 5, 0.09, 0.1, RED)
    for i in range(-4, 4):
        x = (i + 0.5) * 0.535
        for d in SIDES:
            for y in (0.57, 0.974):
                shaft((x + d * 0.265, 0.77, 0), (x, y, 0), 0.029, 0.029, RED, 4)
    export("embankment", vertex_ao=0.76, ao_distance=0.38, ao_triangles=1650)


def streets():
    canal_masonry()
    for s in SIDES:
        post(2.18 * s, 0, -0.43, 1.73, 0.11, BARK)
        box(s * 2.18, 1.33, 0, 0.32, 0.18, 0.34, FROST)
    for y in (0.43, 1.03):
        box(0, y, 0, 4.57, 0.16, 0.15, OAK)
        box(0, y + 0.09, 0, 4.54, 0.058, 0.19, FROST)
    for j in range(9):
        x = -1.92 + 0.48 * j
        box(x, 0.77, 0, 0.135, 1.12, 0.14, BARK)
    export("snow_fence")
    for s in SIDES:
        post(s * 2.35, 0, -0.41, 1.79, 0.18, WHITE)
        post(s * 2.35, 0, 1.35, 0.12, 0.23, COBALT)
    box(0, 0.21, 0, 4.75, 1.31, 0.29, WHITE)
    box(0, 0.91, 0, 4.77, 0.12, 0.41, COBALT)
    export("sea_wall")
    # Broken rock strata form an irregular outcrop, with a smaller shoulder on either side.
    for name, c in [("granite", "828383"), ("sandstone", "c67a41"), ("drift", "828383")]:
        for j, (x, z, r, h) in enumerate(
            [
                (0, 0, 1.53, 1.45),
                (1.47, 0.28, 0.91, 0.77),
                (-0.84, 0.92, 0.74, 0.48),
                (-1.35, -0.44, 0.71, 0.89),
                (0.58, 1.46, 0.37, 0.29),
            ]
        ):
            rings = []
            for k, (t, w) in enumerate([(-0.62, 0.85), (0.16, 1), (0.71, 0.83), (0.92, 0.63), (1, 0.31)]):
                ring = []
                for i in range(11):
                    a = i * tau / 11
                    d = r * w * (1 + 0.12 * sin(2 * a + j) + 0.09 * cos(a * 5 + j) + 0.05 * sin(i * 13 + k))
                    ring.append(
                        (x + d * cos(a) + t * 0.27, h * (t + 0.074 * sin(a * 3 + j) + 0.025 * cos(a * 2 + k)), z - d * sin(a) * 0.83)
                    )
                rings.append(ring)
            loft(rings, c)
            if name == "drift":
                loft([[(u, y + 0.087, v) for u, y, v in ring] for ring in rings[2:]], FROST)
        export(name)

    # Awnings, linen folds, amphorae and a stack of patterned crates.
    for s in SIDES:
        for j in SIDES:
            post(1.98 * s, 1.19 * j, -0.52, 3.49 - j * 0.34, 0.073, BARK)
    for i in range(13):
        x = (i - 6) * 0.35
        c = CLAY if i % 2 else SNOW
        loft(
            [
                [(x + u, y + v, z) for u, v in [(-0.18, -0.032), (0.18, -0.032), (0.18, 0.032), (-0.18, 0.032)]]
                for y, z in [(3.39, -1.38), (2.86, 0), (2.57, 1.54)]
            ],
            c,
        )
        tiers(x, 1.54, [(2.29, 0.083, 0.035), (2.38, 0.173, 0.035), (2.58, 0.173, 0.035)], c)
    box(0, 0.52, 0.9, 3.96, 1.17, 0.69, OAK)
    for j in range(9):
        x = 0.42 * j - 1.7
        h = 0.54 + 0.21 * sin(j * 2.2)
        profile((x, 1.1, 0.88), (x, 1.1 + h, 0.88), [(0, 0.12), (0.61, 0.18), (0.89, 0.075), (1, 0.096)], CLAY if j % 2 else SEA, 9)
        post(x, 0.88, 1.1 + h, 0.061, 0.112, GOLD)
    export("souk", vertex_ao=0.78)


def street_life():
    # Bamboo ribs, pleated silk and a tea service under a paper parasol.
    post(0, 0, -0.42, 3.45, 0.061, BARK, 10)
    for i in range(24):
        a, b = tau * i / 24, tau * (i + 1) / 24
        loft(
            [
                [radial(t, r, h + offset) for t, offset in [(a, 0), (b, 0), (b, -0.026), (a, -0.026)]]
                for r, h in [(0.09, 3.17), (0.93, 2.91), (1.78, 2.47)]
            ],
            "df4731" if i % 4 else "ffab59",
        )
        shaft(radial(a, 0.061, 3.171), radial(a, 0.93, 2.923), 0.018, 0.015, GOLD, 5)
        shaft(radial(a, 0.93, 2.923), radial(a, 1.81, 2.46), 0.014, 0.022, BRONZE, 5)
        if i % 3 == 0:
            shaft((0, 1.92, 0), radial(a, 1.13, 2.76), 0.031, 0.023, OAK, 5)
            jewel(radial(a, 1.76, 2.11), radial(a, 1.76, 2.49), 0.069, GOLD, 5)
    band(3.13, 0.28, 0.143, 0.036, GOLD, 9)
    for side in SIDES:
        for j in SIDES:
            box(side * 0.82, 0.43, 0.47 + j * 0.29, 0.088, 1.02, 0.088, BARK)
        box(side * 0.82, 0.347, 0.47, 0.074, 0.1, 0.79, OAK)
    box(0, 0.94, 0.47, 2.02, 0.12, 0.89, BARK)
    for i in range(5):
        x = -0.65 + 0.29 * i
        profile((x, 0.99, 0.68), (x, 1.18, 0.68), [(0, 0.054), (0.9, 0.11), (1, 0.109)], WHITE, 9)
        post(x, 0.68, 1.175, 0.009, 0.091, "653c20", 9)
    oval((0.59, 1.19, 0.24), (0.255, 0.212, 0.233), SEA, 9)
    hoop((0.853, 1.21, 0.24), (0, 0, 1), 0.145, 0.024, GOLD, 12, 5)
    shaft((0.48, 1.18, 0.24), (0.19, 1.39, 0.24), 0.092, 0.046, SEA, 7)
    post(0.59, 0.24, 1.36, 0.05, 0.15, GOLD, 9)
    export("tea_stand", vertex_ao=0.78)

    # Votive plaques hung from two crossbeams with red cord.
    for side in SIDES:
        post(1.36 * side, 0, -0.49, 2.92, 0.112, RED)
        post(1.36 * side, 0, -0.28, 0.65, 0.189, STONE)
        box(0, 2.42, 0.39 * side, 3.51, 0.123, 0.15, RED)
    tiers(0, 0, [(2.41, 1.82, 0.62), (2.51, 1.82, 0.62), (2.91, 1.46, 0.039)], TILE)
    box(0, 2.92, 0, 3.35, 0.13, 0.148, BRONZE)
    for j in range(3):
        y = 2.18 - 0.559 * j
        box(0, y, 0, 2.82, 0.068, 0.127, OAK)
        for i in range(7):
            x = (i - 3) * 0.343
            h = y - 0.16 - 0.047 * cos(j + i * 4)
            for side in SIDES:
                shaft((x, y, 0.056), (x + 0.103 * side, h, 0.123), 0.014, 0.014, RED, 4)
            tiers(x, 0.122, [(h - 0.277, 0.151, 0.036), (h - 0.062, 0.151, 0.036), (h, 0.032, 0.036)], HONEY if (j + i) % 2 else SHADE)
            jewel((x, h - 0.244, 0.17), (x, h - 0.061, 0.17), 0.066, RED if i % 3 else WHITE, 4)
    export("ema_rack", vertex_ao=0.78)

    # Bent runners, braces, bark, pale end grain and a rope cinch.
    for side in SIDES:
        z = 0.44 * side
        sweep(
            BARK,
            [(-1.54, 0.09, z), (0.89, 0.09, z), (1.36, 0.22, z), (1.58, 0.47, z), (1.58, 0.71, z), (1.41, 0.79, z)],
            radius=0.084,
            segments=7,
        )
        for x in [-0.99, -0.22, 0.59]:
            box(x, 0.32, z, 0.116, 0.5, 0.14, OAK)
    for i in range(9):
        box(-1.22 + i * 0.26, 0.563, 0, 0.234, 0.11, 1.24, OAK)
    for i in range(3):
        for j in range(4 - i):
            y, z = 0.748 + i * 0.258, (j - (3 - i) / 2) * 0.303
            r = 0.145 + 0.013 * sin(i + j)
            shaft((-1.32, y, z), (0.94, y, z), r, r, BRONZE, 9)
            shaft((0.939, y, z), (0.96, y, z), r * 0.9, r * 0.9, SHADE, 9)
            shaft((-1.35, y, z), (-1.31, y, z), r * 0.9, r * 0.9, SHADE, 9)
    for x in (-0.82, 0.41):
        sweep(
            HONEY,
            [(x, 0.46, -0.63), (x, 0.76, -0.63), (x, 1.44, -0.19), (x, 1.44, 0.19), (x, 0.76, 0.63), (x, 0.46, 0.63)],
            radius=0.033,
            segments=6,
        )
    export("firewood_sled")

    # Glazed amphorae of different heights and turned handles.
    for x, z, h, c in [(-0.397, -0.11, 1.24, CLAY), (0.29, 0, 0.91, SEA), (-0.11, 0.47, 0.55, HONEY)]:
        profile(
            (x, -0.04, z),
            (x, h, z),
            [
                (0, 0.151 * h),
                (0.08, 0.14 * h),
                (0.49, 0.282 * h),
                (0.65, 0.279 * h),
                (0.81, 0.119 * h),
                (0.96, 0.117 * h),
                (1, 0.156 * h),
            ],
            c,
            14,
        )
        for y, r, col in [(0.47, 0.292, GOLD), (0.59, 0.291, LAPIS), (0.979, 0.166, GOLD)]:
            post(x, z, y * h, 0.046 * h, r * h, col, 14)
        post(x, z, h * 1.027, 0.005, 0.104 * h, INK, 12)
        for j in SIDES:
            sweep(
                c,
                [(x + j * u * h, y * h, z) for u, y in [(0.111, 0.91), (0.23, 0.95), (0.32, 0.89), (0.33, 0.77), (0.27, 0.62)]],
                radius=h * 0.029,
                segments=6,
            )
    export("amphorae", vertex_ao=0.78)

    for sign in SIDES:
        for z in SIDES:
            x = sign * 1.81
            tiers(x, z, [(-0.59, 0.215, 0.215), (0.18, 0.215, 0.215), (0.29, 0.165, 0.165)], MARBLE)
            profile((x, 0.24, z), (x, 2.98, z), [(0, 0.177), (0.06, 0.138), (0.89, 0.104), (0.97, 0.189), (1, 0.195)], WHITE, 12)
            for y, r in [(0.31, 0.18), (2.67, 0.139), (2.89, 0.195)]:
                post(x, z, y, 0.069, r, COBALT, 12)
            for v in [(sign, 0), (0, z)]:
                sweep(
                    COBALT,
                    [(x - v[0] * d, y, z - v[1] * d) for d, y in [(0.06, 2.34), (0.15, 2.59), (0.38, 2.82), (0.73, 3.01)]],
                    radius=0.061,
                    segments=6,
                )
        box(0, 3.05, sign, 4.27, 0.164, 0.18, COBALT)
        box(sign * 1.81, 3.08, 0, 0.21, 0.19, 2.39, WHITE)
    for i in range(13):
        x = (i - 6) * 0.317
        box(x, 3.19, 0, 0.143, 0.172, 2.71, WHITE)
        if i % 2 == 0:
            box(x, 3.15, 1.31, 0.153, 0.107, 0.124, COBALT)
        loft(
            [
                [(x + u, 3.21 - 0.37 * cos(z * 1.24) + v, z) for u, v in [(-0.16, 0), (0.16, 0), (0.16, 0.034), (-0.16, 0.034)]]
                for z in (-1.28, -0.68, 0, 0.68, 1.28)
            ],
            COBALT if i % 3 == 0 else SNOW,
        )
    for sign in SIDES:
        for j in range(5):
            box(1.28 * sign, 0.56, -0.68 + j * 0.31, 0.713, 0.097, 0.29, OAK)
        for x in SIDES:
            box(sign * 1.28, 0.27, x * 0.58, 0.61, 0.59, 0.128, WHITE)
        for j in range(7):
            box(1.59 * sign, 0.83, -0.71 + j * 0.238, 0.074, 0.63, 0.18, OAK)
        box(1.59 * sign, 1.17, 0, 0.133, 0.095, 1.72, COBALT)
    export("pergola", vertex_ao=0.78, ao_distance=0.38, ao_triangles=3200)

    # Bowed garland of paper lanterns suspended along a full six-metre span.
    for side in SIDES:
        post(3 * side, 0, -0.53, 4.66, 0.081, BARK)
        for y in (0.1, 3.92, 4.12):
            post(3 * side, 0, y, 0.107, 0.121, GOLD)
    height, sag = 4.047, 0.567
    sweep(BRONZE, [(-3, height, 0), (3, height, 0)], sag=sag, radius=0.029, segments=5)
    for j in range(-3, 4):
        x = j * 0.79
        y = height - sag * (1 - (x / 3) ** 2)
        post(x, 0, y - 0.25, 0.25, 0.019, INK)
        profile(
            (x, y - 0.81, 0),
            (x, y - 0.22, 0),
            [(0, 0.129), (0.21, 0.218), (0.5, 0.239), (0.8, 0.208), (1, 0.128)],
            "ff6232" if j % 2 else LIGHT,
            10,
        )
        for dy, r in [(-0.84, 0.146), (-0.26, 0.152)]:
            post(x, 0, y + dy, 0.047, r, BRONZE, 10)
        for k, r in enumerate((0.2, 0.231, 0.245, 0.229, 0.197)):
            post(x, 0, y - 0.727 + 0.101 * k, 0.013, r, GOLD if j % 2 else "cc6130", 10)
        for side in SIDES:
            jewel((x, y - 0.615, 0.245 * side), (x, y - 0.416, 0.245 * side), 0.071, LIGHT if j % 2 else RED, 4, 0.36)
        jewel((x, y - 0.94, 0), (x, y - 0.82, 0), 0.047, GOLD, 6)
        for k in (-1, 0, 1):
            shaft((x + 0.016 * k, y - 0.902, 0), (x + 0.051 * k + 0.021, y - 1.106 + 0.021 * abs(k), 0), 0.011, 0.023, RED, 5)
    export("lantern_rope", vertex_ao=0.61, ao_distance=0.09, ao_triangles=4620)


def paving():
    # The dark bedding shows between stones. Keep the walking faces within 4 cm of the terrain.
    def bed(width, color):
        box(0, -0.052, 0, width, 0.12, 5, color)

    def slab(x, z, w, d, color):
        tiers(x, z, [(0.005, w / 2, d / 2), (0.024, w / 2, d / 2), (0.036, w / 2 - 0.012, d / 2 - 0.012)], color)

    # Jiangnan running bond with paired pebble borders.
    bed(4, "414856")
    for i in range(10):
        z = (i - 4.5) / 2
        cuts = [-1.6, -0.8, 0.8, 1.6] if i % 2 else [-1.6, 0, 1.6]
        for a, b in zip(cuts, cuts[1:]):
            slab((a + b) / 2, z, b - a - 0.022, 0.478, SLATE)
        for side in SIDES:
            slab(side * 1.93, z, 0.125, 0.48, "78838b")
            for j in SIDES:
                post(side * 1.73, z + j * 0.125, 0.007, 0.024, 0.105, "afb6aa" if i % 2 else "737e78", 6)
    export("slate_walk")

    # Broad granite flags and a darker central course on the shrine approach.
    bed(4, "4a4847")
    for i in range(6):
        z = (i - 2.5) * 5 / 6
        slab(0, z, 1.36, 0.807, STONE)
        for side in SIDES:
            slab(side * 1.23, z, 1.05, 0.807, PEARL)
            slab(side * 1.89, z, 0.21, 0.807, "949188")
    export("shrine_walk")

    # Cross-laid timber with recessed seams and iron fasteners.
    bed(4, "482f29")
    for i in range(16):
        z = (i - 7.5) * 5 / 16
        slab(0, z, 3.62, 0.294, OAK)
        for side in SIDES:
            post(side * 1.61, z, 0.035, 0.005, 0.035, "36404b", 6)
    for side in SIDES:
        slab(side * 1.91, 0, 0.16, 4.99, "966341")
        # Windblown snow gathers against each edge, leaving most of the fasteners exposed.
        ridge = []
        for i in range(25):
            z = i * 5 / 24 - 2.5
            wave = 0.5 + 0.32 * sin(tau * i / 12 + side) + 0.18 * cos(tau * i / 8)
            section = [(1.76 - 0.25 * wave, 0.025), (1.84, 0.05 + 0.045 * wave), (1.99, 0.052), (1.99, 0.021)]
            ridge.append([(side * x, y, z) for x, y in (section if side > 0 else reversed(section))])
        loft(ridge, FROST)
    export("wood_walk")

    # Sandstone processional way edged with lapis and gold lozenges.
    bed(4, "92623b")
    for side in SIDES:
        for i in range(5):
            slab(side * 0.79, i - 2, 1.55, 0.974, HONEY)
        slab(side * 1.8, 0, 0.39, 4.99, LAPIS)
        for i in range(10):
            post(side * 1.8, (i - 4.5) / 2, 0.035, 0.005, 0.15, GOLD, 4)
    export("gold_walk")

    # Narrow lime-jointed coastal lane with a cobalt meander on each edge.
    bed(2.5, WHITE)
    for i in range(10):
        z = (i - 4.5) / 2
        seam = 0.18 * sin(i * 2.4)
        for side in SIDES:
            slab((side * 0.91 + seam) / 2, z, 0.87 - side * seam, 0.46, "99b7ca")
            box(side * 1.08, 0.019, z, 0.3, 0.033, 0.48, WHITE)
            box(side * 1.08, 0.037, z, 0.22, 0.005, 0.05, COBALT)
            for direction in SIDES:
                x = side * (1.08 + direction * (-1) ** i * 0.085)
                box(x, 0.037, z + direction * 0.1375, 0.05, 0.005, 0.225, COBALT)
    export("tile_walk")


if __name__ == "__main__":
    water_town()
    river_punt()
    shrine()
    fjord()
    desert()
    coast()
    windmill()
    quayside()
    streets()
    street_life()
    paving()
