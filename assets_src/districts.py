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


# Palette keys for landmarks.png, in sheet order. The client projects the
# material in model space before placing any district instances.
FALCON, SANDSTONE, VERDIGRIS = "987632", "ddaa71", "417c78"
LIME, FIRED, CHESTNUT = "efe1cf", "b2593b", "794733"
SAIL, INDIGO, MADDER = "f2e1bf", "456787", "a64735"
GILT, OCHRE, UMBER = "d69a50", "b6783f", "674332"


def course(x, y, z, w, h, d, color, bevel=0.035):
    # Flat chamfers catch light across the top and bottom of each course.
    b = min(bevel, h * 0.31, w * 0.19, d * 0.19)
    tiers(x, z, [(y + dy, w / 2 - e, d / 2 - e) for dy, e in (
        (-h / 2, b), (b - h / 2, 0), (h / 2 - b, 0), (h / 2, b))], color)


def cornice(x):
    # A flared cavetto, with the ends lifting above the centre.
    for rows, color in [
        ([(7.76, 2.82, 1.73), (8.1, 2.91, 1.83), (8.38, 3.12, 1.99), (8.57, 3.4, 2.17)], VERDIGRIS),
        ([(8.55, 3.4, 2.18), (8.61, 3.5, 2.23), (8.8, 3.5, 2.23), (8.84, 3.44, 2.17)], SANDSTONE),
    ]:
        rings = []
        for i in range(-5, 6):
            u = i / 5
            rings.append([(x + w * u, y + 0.32 * u**4, sign * d)
                          for sign, profile_rows in [(1, rows), (-1, reversed(rows))]
                          for y, w, d in profile_rows])
        loft(rings, color)


def standard(sign):
    # A side-mounted hanging pennant, bowed in the wind and split at the hem.
    x = sign * 8.48
    shaft((sign * 7.8, 6.78, 1.17), (sign * 9.16, 6.78, 1.17), 0.083, 0.078, CHESTNUT, 8)
    for k in SIDES:
        oval((x + k * 0.68, 6.78, 1.17), (0.11, 0.13, 0.13), GILT, 6)
    for start, end, color in [(0, .884, MADDER), (.884, .914, GILT), (.914, 1, MADDER)]:
        rings = []
        for i in range(-4, 5):
            u = i / 4
            height = 2.78 + 0.64 * abs(u)
            rings.append([(x + 0.55 * u + sign * 0.14 * height * t, 6.8 - height * t,
                           1.18 + 0.18 * height * t + 0.058 * sin(7 * u) + dz)
                          for t, dz in [(start, 0), (end, 0), (end, -0.05), (start, -0.05)]])
        loft(rings, color)


def sun_gate():
    for s in SIDES:
        x = s * 5.29
        course(x, -0.04, 0, 7.12, 0.84, 4.36, SANDSTONE, 0.08)
        course(x, 0.68, 0, 6.78, 0.63, 4.18, SANDSTONE, 0.07)
        course(x, 1.08, 0, 6.59, 0.19, 4.13, GILT)
        course(x, 1.32, 0, 6.44, 0.32, 4.04, VERDIGRIS)
        course(x, 1.59, 0, 6.58, 0.24, 4.15, SANDSTONE)
        for i in range(7):
            y = 1.69 + i * 0.8
            tiers(x, 0, [(y + t, 3.18 - 0.058 * (y + t) - e, 2.04 - 0.05 * (y + t) - e)
                         for t, e in [(0, 0.03), (0.034, 0), (0.772, 0), (0.804, 0.03)]], SANDSTONE)
        # Follow the battered wall face, leaving a reveal for the jambs.
        tiers(x, 1.78, [(1.75, 1.72, 0.195), (6.55, 1.72, 0.052)], FALCON)
        course(x, 7.28, 0, 5.66, 0.18, 3.57, GILT)
        course(x, 7.52, 0, 5.52, 0.34, 3.44, VERDIGRIS)
        course(x, 7.76, 0, 5.79, 0.19, 3.63, GILT)
        cornice(x)
        standard(s)
        # Stepped bearing under each end of the lintel.
        tiers(s * 2.64, 0, [(4.66, 0.29, 1.31), (5.17, 0.62, 1.64)], SANDSTONE)
        course(s * 2.64, 5.12, 0, 1.31, 0.17, 3.42, OCHRE)

    course(0, 5.31, 0, 5.58, 0.3, 3.43, SANDSTONE)
    course(0, 6.14, 0, 5.63, 1.41, 3.14, SANDSTONE)
    course(0, 6.92, 0, 5.62, 0.23, 3.45, GILT)
    for i in range(-2, 3):
        course(i * 1.08, 7.14, 0, 1.076, 0.315, 3.52, SANDSTONE)
    # Nested, swept feathers fan from the centre, with a thin gold rim.
    for s in SIDES:
        for i in range(8):
            t = i / 7
            tip = (s * (2.52 - 1.53 * t), 6.72 - 1.18 * sin(t * tau / 4), 1.81)
            root = (s * 0.41, 6.56 - 0.33 * t, 1.75)
            for radius, dz, color in [(0.204, 0, GILT), (0.161, 0.042, VERDIGRIS)]:
                blade((root[0], root[1], root[2] + dz), (tip[0], tip[1], tip[2] + dz), radius, color,
                      curve=-s * 0.12, thick=0.35)
        shaft((s * 0.34, 6.71, 1.83), (s * 2.49, 6.79, 1.83), 0.076, 0.037, GILT, 8)
    profile((0, 6.16, 1.51), (0, 6.16, 2.08), [(0, 0.67), (0.56, 0.78), (0.88, 0.78), (1, 0.69)], OCHRE, 28)
    hoop((0, 6.16, 2.075), (0, 0, 1), 0.676, 0.073, GILT, 32, 6)
    profile((0, 6.16, 2.05), (0, 6.16, 2.29), [(0, 0.622), (0.65, 0.53), (1, 0.28)], "e5842e", 28)
    for i in range(12):
        a = i * tau / 12
        span = 0.48 if i % 3 == 0 else 0.36
        blade((0.075 * cos(a), 6.16 + 0.075 * sin(a), 2.307),
              (span * cos(a), 6.16 + span * sin(a), 2.281), 0.052, "ffd176", thick=0.51)
    shaft((0, 6.16, 2.283), (0, 6.16, 2.34), 0.135, 0.11, "fff1bc", 16)
    export("sun_gate", vertex_ao=0.92, ao_distance=0.85)


def desert():
    for i in range(14):
        y = i * 1.17
        r = 10.45 - i * 0.71
        tiers(0, 0, [(y - 0.1, r, r), (y + 1.09, r - 0.52, r - 0.52)], [HONEY, "eab068", "f2c989"][i % 3])
    tiers(0, 0, [(16.28, 0.88, 0.88), (18.13, 0.04, 0.04)], GOLD)
    box(0, 1.21, 10.46, 3.81, 2.57, 0.37, SHADE)
    box(0, 1, 10.69, 2.31, 2.15, 0.13, BARK)
    export("sun_pyramid")

    sun_gate()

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


def arch_stones(y, z, r, thickness, count, color):
    # Individual voussoirs with a projecting keystone.
    for i in range(count):
        a, b = (i + 0.02) * tau / (2 * count), (i + 0.98) * tau / (2 * count)
        key = i == count // 2
        outer = r + thickness * (1.23 if key else 1)
        outline = [(a, r), (a, outer), (b, outer), (b, r)]
        loft([[(cos(t) * radius, y + sin(t) * radius, depth) for t, radius in outline]
              for depth in (z - 0.29, z + (0.042 if key else 0))], color)


def windmill():
    band(-0.82, 6.78, 2.33, 1.78, LIME, 28)
    # Partially exposed fieldstones, laid in staggered courses around the base.
    for j in range(4):
        for i in range(20):
            a = (i + 0.5 * (j % 2)) * tau / 20
            if cos(a) > 0.91 or (j >= 2 and sin(i * 9 + j) < 0.46 * (j - 1)):
                continue
            h = 0.343 + 0.038 * sin(i * 1.7)
            y = -0.01 + 0.354 * j + 0.03 * cos(5 * i)
            radius = 2.33 - (y + 0.82) * 0.55 / 6.78
            rings = []
            for dy, inset in [(-0.5, 0.041), (-0.34, 0), (0.34, 0), (0.5, 0.037)]:
                rings.append([(sin(a + t) * r, y + dy * h, cos(a + t) * r)
                              for t, r in [(-0.146 + inset, radius - 0.11), (-0.154 + inset, radius + 0.076 - inset),
                                           (0.154 - inset, radius + 0.076 - inset), (0.146 - inset, radius - 0.11)]])
            loft(rings, ["b79a80", "d6b999", "b9a18b", "c7ab8c", "aa9381"][(i * 3 + j) % 5])

    # Recessed timber door and the stone arch around it.
    box(0, 0.66, 2.18, 1.34, 1.72, 0.211, UMBER)
    shaft((0, 1.51, 2.02), (0, 1.51, 2.285), 0.675, 0.675, UMBER, 20)
    for i in range(-3, 4):
        x = i * 0.18
        top = 1.51 + (0.63**2 - x * x)**0.5
        course(x, top / 2, 2.282, 0.176, top, 0.081, INDIGO, 0.012)
    arch_stones(1.51, 2.405, 0.646, 0.238, 11, "d9b88e")
    for sign in SIDES:
        for j in range(4):
            course(sign * 0.762, 0.199 + 0.378 * j, 2.213, 0.243, 0.376, 0.38, "cfaf8b")
        course(sign * 0.766, 1.477, 2.214, 0.338, 0.135, 0.44, "e1c699")
    course(0, 0.042, 2.325, 1.86, 0.196, 0.68, "dcbf9e")
    shaft((0.36, 1, 2.301), (0.36, 1, 2.37), 0.087, 0.062, GILT, 10)
    hoop((0.36, 0.924, 2.373), (0, 0, 1), 0.101, 0.022, OCHRE, 16, 5)

    # Deep timber soffit and overlapping terracotta courses.
    band(5.57, 0.24, 1.94, 2.12, CHESTNUT, 24)
    for i in range(16):
        a = tau * i / 16
        shaft(radial(a, 1.74, 5.18), radial(a, 2.064, 5.74), 0.113, 0.14, CHESTNUT, 5)
    for i in range(6):
        r = 2.2 - 0.346 * i
        band(5.78 + i * 0.42, 0.497, r, r - 0.405, FIRED, 28)
    for i in range(14):
        a = tau * i / 14
        shaft(radial(a, 2.194, 5.78), radial(a, 0.129, 8.331), 0.073, 0.038, "ac5434", 6)
    oval((0, 8.32, 0), (0.18, 0.177, 0.18), OCHRE, 8)
    post(0, 0, 8.31, 0.75, 0.036, UMBER)
    shaft((-0.64, 8.81, 0), (0.61, 8.81, 0), 0.023, 0.024, GILT, 6)
    shaft((-0.46, 8.81, 0), (-0.76, 8.81, 0), 0.111, 0.01, GILT, 4)
    for sign in SIDES:
        for j in range(3):
            x = 0.29 + j * 0.111
            shaft((x, 8.81, 0), (x + 0.128, 8.81 + sign * 0.131, 0), 0.027, 0.024, GILT, 4)
    shaft((0, 6.95, 0.8), (0, 6.95, 2.56), 0.39, 0.25, CHESTNUT, 12)
    export("sail_mill", vertex_ao=0.94, ao_distance=0.62)
    sail_rotor()


def sail_rotor():
    # Keep all sail curves in the rotating local frame. The outer rope is
    # taut while the fabric bows forward between the two attachment points.
    shaft((0, 0, -0.15), (0, 0, 0.153), 0.52, 0.48, CHESTNUT, 24)
    shaft((0, 0, 0.15), (0, 0, 0.194), 0.411, 0.401, UMBER, 24)
    hoop((0, 0, 0.19), (0, 0, 1), 0.415, 0.032, OCHRE, 24, 6)
    shaft((0, 0, 0.17), (0, 0, 0.272), 0.166, 0.129, GILT, 16)
    for i in range(10):
        a = i * tau / 10 + 0.15

        def point(radius, t, z):
            angle = a + t * tau / 10
            return radius * cos(angle), radius * sin(angle), z

        shaft(point(0.38, 0, 0), point(4.53, 0, 0), 0.099, 0.05, CHESTNUT, 8)
        shaft(point(4.432, 0, 0), point(4.432, 1, 0), 0.018, 0.018, OCHRE, 5)
        for radius in (0.58, 4.33):
            shaft(point(radius, 0, 0), point(radius + 0.09, 0, 0), 0.102, 0.102, GILT, 7)
        blade(point(0.14, 0, 0.208), point(0.38, 0, 0.208), 0.063, GILT, thick=0.43)
        for lo, hi, fabric in [(0, 0.48, SAIL), (0.48, 0.7, SAIL), (0.7, 0.895, SAIL), (0.895, 0.944, INDIGO), (0.944, 1, SAIL)]:
            rings = []
            for j in range(7):
                u = j / 6
                belly = sin(u * tau / 2)

                def cloth(v, dz):
                    t = 0.012 + u * (0.096 + 0.868 * v)
                    r = 0.77 + 3.62 * v - 0.51 * belly * v
                    z = 0.022 + 0.185 * belly * sin(v * 2.64) + dz
                    return point(r, t, z)

                rings.append([cloth(lo, 0), cloth(hi, 0), cloth(hi, 0.056), cloth(lo, 0.056)])
            loft(rings, fabric)
    export("sail_rotor", vertex_ao=0.74, ao_distance=0.32)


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
