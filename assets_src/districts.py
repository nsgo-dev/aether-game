"""Kiln architecture and vegetation for the five travel districts, in metres."""

from math import cos, sin, tau

from field import (
    BARK,
    BRONZE,
    GOLD,
    INK,
    JADE,
    LEAF,
    LIGHT,
    LIME,
    MARBLE,
    OAK,
    PEARL,
    PINE,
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
    export("canal_house")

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
    export("tea_pavilion")

    # A punt with a woven barrel canopy and a timber sculling oar.
    loft(
        [
            [(x, y, z) for x, z in [(-w, -1.9), (0, -2.53), (w, -1.9), (w, 1.85), (0, 2.5), (-w, 1.85)]]
            for w, y in [(0.43, -0.21), (0.71, 0.29)]
        ],
        BARK,
    )
    box(0, 0.3, 0, 1.23, 0.12, 3.6, OAK)
    for i in range(9):
        a, b = i * tau / 18, (i + 1) * tau / 18
        for z in [-1.31, 0.29]:
            shaft((0.69 * cos(a), 0.38 + 0.94 * sin(a), z), (0.69 * cos(b), 0.38 + 0.94 * sin(b), z), 0.047, 0.047, BARK, 5)
        shaft((0.69 * cos(a), 0.38 + 0.94 * sin(a), -1.31), (0.69 * cos(a), 0.38 + 0.94 * sin(a), 0.29), 0.18, 0.18, HONEY, 6)
    shaft((-0.9, 1.2, 1.25), (0.84, -0.12, 2.23), 0.046, 0.066, BRONZE, 6)
    export("river_punt")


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
    export("vermilion_gate")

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
    export("hill_pagoda")

    shaft((0, -0.5, 0), (0.32, 3.25, 0), 0.46, 0.24, BARK, 8)
    for i in range(7):
        a = i * 2.4
        x, z = 2.35 * cos(a), 2.35 * sin(a)
        y = 3.75 + i * 0.33
        shaft((0.22, 2.28, 0), (x, y, z), 0.19, 0.055, BARK, 6)
        for j, c in enumerate(["dd6086", "ff98b1", "ffced6"]):
            oval((x * 0.88 + j * 0.18, y + j * 0.54, z * 0.88), (2.08 - j * 0.18, 1.17 - j * 0.15, 1.76 - j * 0.12), c, 8)
    oval((0, 6.77, 0), (2.4, 1.12, 2.12), "ffe2df", 8)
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
        export("timber_hall" if large else "red_cabin")

    post(0, 0, -0.6, 6, 0.32, BARK)
    for i in range(4):
        y, r = 1.25 + i * 1.6, 2.59 - i * 0.43
        band(y, 3.22, r, 0.045, FIR, 9)
        band(y + 0.47, 2.94, r * 0.91, 0.034, FROST, 9)
        for j in range(5):
            a = (i + j * 2) * tau / 10
            blade((0.19 * cos(a), y + 1.6, 0.19 * sin(a)), (r * cos(a), y - 0.16, r * sin(a)), 0.61, PEARL, (0, 1, 0))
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
        for i in range(4):
            y = 1.65 + i * 1.64
            z = 2.22 - y * 0.073
            jewel((x, y - 0.6, z), (x, y + 0.6, z), 0.55, LAPIS, 4, 0.33)
            for j in SIDES:
                box(x + j * 0.97, y, z, 0.85, 0.16, 0.18, CLAY)
    box(0, 5.76, 0, 5.67, 1.28, 3.18, SHADE)
    box(0, 6.4, 0, 6, 0.25, 3.51, LAPIS)
    shaft((0, 6.06, 1.62), (0, 6.06, 1.9), 0.89, 0.89, GOLD, 20)
    for s in SIDES:
        for i in range(5):
            box(s * (1.04 + 0.36 * i), 5.98, 1.7, 0.3, 1.06 - 0.14 * i, 0.16, SEA if i % 2 else LAPIS)
    export("sun_gate")

    profile((0, -0.27, 0), (0, 6.22, 0), [(0, 0.89), (0.09, 0.89), (0.12, 0.59), (0.76, 0.51), (0.91, 1), (1, 1.04)], HONEY, 12)
    for y, r, c in [(0.31, 0.9, SHADE), (1, 0.62, LAPIS), (1.26, 0.61, JADE), (4.38, 0.56, CLAY), (5.54, 1, LAPIS), (5.88, 1.05, GOLD)]:
        post(0, 0, y, 0.22, r, c, 12)
    box(0, 6.28, 0, 2.12, 0.25, 2.12, SHADE)
    export("lotus_column")

    for i in range(13):
        band(i * 0.39 - 0.24, 0.48, 0.31, 0.393, SHADE if i % 2 else BRONZE, 8, x=i * 0.044)
    for i in range(14):
        a = i * 2.4
        b = (0.55, 4.78, 0)
        r = 3.29 - i * 0.078
        profile(
            b,
            (0.55 + r * cos(a), 3.61 + i * 0.195, r * sin(a)),
            [(0, 0.065), (0.4, 0.46), (0.84, 0.27), (1, 0.012)],
            PINE if i % 2 else LEAF,
            5,
            0.29,
        )
        blade(b, (0.55 + r * cos(a), 3.8 + i * 0.195, r * sin(a)), 0.37, LIME if i % 3 == 0 else LEAF, (0, 1, 0), 0.18)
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
            for i in range(7):
                oval((1.11 + 0.22 * i, 3.89 - i * 0.25, 2.7), (0.51, 0.59, 0.33), ["a32a70", "db5183", "fc8bac"][i % 3], 7)
        export("azure_dome" if dome else "white_villa")

    band(-0.82, 6.78, 2.33, 1.78, WHITE, 16)
    band(5.8, 2.57, 2.16, 0.1, CLAY, 16)
    box(0, 1, 2.19, 1.24, 2.11, 0.25, COBALT)
    for i in range(10):
        a = i * tau / 10 + 0.15
        x, y = 4.53 * cos(a), 4.53 * sin(a)
        shaft((0, 5.75, 2.51), (x, 5.75 + y, 2.51), 0.088, 0.047, BRONZE, 6)
        blade((0.28 * x, 5.75 + 0.28 * y, 2.47), (x, 5.75 + y, 2.47), 0.49, SNOW, (0, 0, 1), 0.45, 0.12)
    shaft((0, 5.75, 2.01), (0, 5.75, 2.83), 0.34, 0.19, OAK)
    export("sail_mill")

    post(0, 0, -0.6, 3, 0.16, BARK)
    profile((0, 1.21, 0), (0, 7.85, 0), [(0, 0.26), (0.12, 0.73), (0.42, 0.83), (0.84, 0.42), (1, 0.014)], PINE, 8)
    export("cypress")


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
        for j in range(3):
            oval((x, 0.58 + 0.12 * sin(i * 1.4), j * 0.25 - 0.28), (0.35, 0.31, 0.29), [LEAF, "bb2d73", "ff87ad"][(i + j) % 3], 6)
    export("bougainvillea")


def paving():
    for name, dark, light, edge in [
        ("slate_walk", SLATE, PEARL, INK),
        ("gold_walk", "d1995c", HONEY, LAPIS),
        ("tile_walk", "99b7ca", WHITE, COBALT),
        ("wood_walk", BRONZE, OAK, BARK),
    ]:
        box(0, -0.046, 0, 4, 0.12, 5, dark)
        for i in range(6):
            for j in SIDES:
                box(j * 0.88, 0.017, i * 5 / 6 - 25 / 12, 1.72, 0.036, 0.78, light if (i + j) % 3 else dark)
        for j in SIDES:
            box(j * 1.89, 0.023, 0, 0.12, 0.031, 5, edge)
        export(name)


if __name__ == "__main__":
    water_town()
    shrine()
    fjord()
    desert()
    coast()
    quayside()
    paving()
