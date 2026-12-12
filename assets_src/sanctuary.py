"""Sanctuary architecture, flora and companions. All distances in metres."""

from math import cos, pi, sin, tau

from field import (
    BARK,
    BRONZE,
    EMBER,
    FOAM,
    GOLD,
    ICE,
    INK,
    IRIS,
    IRON,
    JADE,
    LEAF,
    LIGHT,
    LILAC,
    LIME,
    MARBLE,
    OAK,
    PEARL,
    PINE,
    PLUM,
    ROSE,
    SAND,
    SEA,
    SIDES,
    SLATE,
    SNOW,
    STONE,
    band,
    blade,
    export,
    hoop,
    jewel,
    loft,
    oval,
    profile,
    radial,
    shaft,
    sweep,
)
from field import (
    block as bevel,
)

NAVY, BLUE, TEAL, SUN, RUBY, CLAY, BLUSH, HONEY = "1a2446 364d88 197682 ffc469 ac3152 c66542 ffb2ba f59a48".split()
UP = (0, 1, 0)
FRONT = (0, 0, 1)


def block(c, size, color):
    x, y, z = c
    w, h, d = (v / 2 for v in size)
    loft([[(x + w * i, y + t * h, z + d * j) for i, j in [(-1, -1), (-1, 1), (1, 1), (1, -1)]] for t in SIDES], color)


def gilded(c, r, color=ICE):
    x, y, z = c
    jewel((x, y - r * 1.46, z), (x, y + r * 1.46, z), r, GOLD, 4, 0.42)
    jewel((x, y - r, z + 0.26 * r), (x, y + r, z + 0.26 * r), r * 0.69, color, 4, 0.45)


def lantern(x, y, z, r):
    for dy, h, a, b, col in [
        (0, 0.36, 0.8, 1, BRONZE),
        (0.36, 1.4, 1, 0.78, LIGHT),
        (1.76, 0.18, 1.2, 1.2, GOLD),
        (1.94, 0.65, 1.23, 0.16, SEA),
    ]:
        band(y + r * dy, h * r, r * a, r * b, col, 6, x=x, z=z)


def turret(x, z, y, r, h, color):
    crown = y + h * 0.65
    band(y, h * 0.65, r * 0.9, r * 0.8, MARBLE, 10, x=x, z=z)
    for off in (0.06, 0.42, 0.61):
        band(y + h * off, 0.095 * r, r * 0.98, r * 0.98, BRONZE if off < 0.6 else GOLD, 10, x=x, z=z)
    for i in range(3):
        u = i / 3
        band(crown + h * 0.095 * i, h * 0.108, r * (1.32 - u), r * (0.82 - u), color if i < 2 else SEA, 10, x=x, z=z)
        band(crown + h * 0.095 * i, 0.06 * r, r * (1.33 - u), r * (1.33 - u), GOLD, 10, x=x, z=z)
    jewel((x, crown + h * 0.26, z), (x, y + h, z), 0.18 * r, LIGHT)
    for s in SIDES:
        block((x, y + h * 0.51, z + s * 0.81 * r), (0.38 * r, 0.12 * h, 0.13 * r), NAVY)
        block((x, y + h * 0.51, z + s * 0.88 * r), (0.21 * r, 0.092 * h, 0.04 * r), SUN)


def house(inn):
    w, d, h = (2.94, 3.08, 4.88) if inn else (2.48, 2.49, 4.02)
    roof = RUBY if inn else TEAL
    bevel((0, h * 0.5, 0), (w * 2, h, d * 2), MARBLE)
    for y, r, col in [(0.24, 0.48, SLATE), (0.54, 0.14, SAND), (h * 0.52, 0.25, BARK), (h - 0.14, 0.3, OAK)]:
        block((0, y, 0), (2 * w + 0.21, r, d * 2 + 0.21), col)
    for s in SIDES:
        for t in SIDES:
            block((w * s * 0.95, h * 0.5, d * t * 0.92), (0.32, h, 0.44), BARK)
        for x in (-w * 0.62, 0, w * 0.62):
            for level in [0.26, 0.75]:
                block((x, h * level, s * (d + 0.02)), (0.88, 1.23, 0.15), BRONZE)
                block((x, h * level, s * (d + 0.11)), (0.61, 0.92, 0.06), LIGHT)
                block((x, h * level, s * (d + 0.15)), (0.07, 0.94, 0.05), OAK)
                block((x, h * level - 0.54, s * (d + 0.15)), (1.05, 0.15, 0.26), GOLD)
        for z in (-d * 0.5, d * 0.5):
            block((s * w, h * 0.66, z), (0.17, 1.54, 1.1), OAK)
            block((s * (w + 0.09), h * 0.66, z), (0.05, 1.22, 0.78), SUN)
        block((s * (w + 0.012), h * 0.5, 0), (0.22, h, 0.22), BARK)
        block((0, 1.06, s * (d + 0.19)), (1.33, 2.12, 0.19), BARK)
        block((0, 1.01, s * (d + 0.31)), (0.96, 1.91, 0.11), OAK)
        gilded((0, 1.52, s * (d + 0.39)), 0.23)
        lantern(1, 1.57, s * (d + 0.31), 0.21)
    for i in range(4):
        y = h - 0.12 + i * 0.56
        a = w + 0.38 - i * 0.52
        b = a - 0.63
        loft(
            [[(-r, v, -d - 0.35), (-r, v, d + 0.35), (r, v, d + 0.35), (r, v, -d - 0.35)] for v, r in [(y, a), (y + 0.67, b)]],
            roof if i % 2 == 0 else (CLAY if inn else SEA),
        )
        for s in SIDES:
            block((a * s, y, 0), (0.13, 0.13, d * 2 + 0.81), BRONZE)
    block((0, h + 2.12, 0), (2 * (w - 1.63), 0.27, d * 2 + 0.92), GOLD)
    # Projecting gables shield the ends of the shingle courses.
    for s in SIDES:
        z = s * (d + 0.414)
        loft(
            [
                [(-a, y, z - 0.064), (-a, y, z + 0.064), (a, y, z + 0.064), (a, y, z - 0.064)]
                for a, y in [(w + 0.396, h - 0.12), (w - 1.71, h + 2.13)]
            ],
            MARBLE,
        )
        block((0, h - 0.075, z), (w * 2 + 0.88, 0.205, 0.25), BARK)
        for t in SIDES:
            shaft((t * (w + 0.373), h - 0.115, z + s * 0.072), (t * (w - 1.705), h + 2.14, z + s * 0.072), 0.143, 0.124, BRONZE, 6)
            block((t * 0.92, h + 0.67, z + s * 0.08), (0.121, 1.52, 0.118), BARK)
        shaft((0, h + 0.929, z), (0, h + 0.929, z + 0.172 * s), 0.607, 0.565, TEAL if not inn else RUBY, 12)
        hoop((0, h + 0.929, z + 0.182 * s), FRONT, 0.528, 0.054, GOLD, 16)
        gilded((0, h + 0.929, z + 0.21 * s), 0.331, LIGHT)
    for step in range(4):
        block((0, -0.105 - step * 0.195, d + 0.39 + step * 0.28), (1.88 + 0.234 * step, 0.248, 0.66), SAND if step % 2 else STONE)
    block((0, -0.39, 0), (2 * w, 0.856, d * 2), SLATE)
    block((-w * 0.48, h + 1.5, -0.89), (0.65, 2.27, 0.74), STONE)
    block((-w * 0.48, h + 2.66, -0.89), (0.84, 0.32, 0.88), BRONZE)
    if inn:
        block((0, h * 0.49, 3.41), (4, 0.19, 1.08), BARK)
        for i in range(7):
            block(((i - 3) * 0.56, h * 0.46, 3.78), (0.56, 0.39, 0.21), RUBY if i % 2 else SNOW)
        gilded((0, 4, 3.31), 0.61, ROSE)
    # Projecting bay windows, cross braces, corbels and a sheltered landing.
    for side in SIDES:
        for t in SIDES:
            x = side * (w + 0.14)
            z = t * d * 0.5
            block((x, h * 0.66, z), (0.09, 0.061, 1.18), BARK)
            block((x, h * 0.66, z), (0.09, 1.37, 0.074), BARK)
            for j in SIDES:
                block((x, h * 0.66, z + 0.62 * j), (0.16, 1.49, 0.22), roof)
                shaft((x, 0.55, z + j * 0.74), (x, h * 0.42, z), 0.084, 0.112, BARK, 5)
        for i in range(9):
            z = 1.98 * d * (i / 8 - 0.5)
            block((side * (w + 0.13), h - 0.34, z), (0.56, 0.17, 0.12), BARK)
        for j in range(3):
            x = w * (j - 1) * 0.62
            block((x, h * 0.75, side * (d + 0.15)), (0.78, 0.07, 0.088), OAK)
            for t in SIDES:
                block((x + t * 0.517, h * 0.75, side * (d + 0.13)), (0.16, 1.24, 0.13), roof)
        block((side * 0.99, 1.14, d + 1.16), (0.13, 2.48, 0.13), BARK)
        shaft((side * 0.99, 1.76, d + 1.16), (side * 0.99, 2.33, d + 0.47), 0.079, 0.071, OAK, 6)
    for j in range(11):
        x = (j - 5) * 0.24
        col = SNOW if j % 2 else roof
        loft(
            [
                [(x + dx, y + dy, z) for dx, dy in [(-0.12, -0.04), (0.12, -0.04), (0.12, 0.04), (-0.12, 0.04)]]
                for y, z in [(2.55, d + 0.11), (2.26, d + 1.43)]
            ],
            col,
        )
        block((x, 2.16, d + 1.43), (0.24, 0.22, 0.093), col)
    export("world_tavern" if inn else "world_cottage", "world")


def town():
    house(False)
    house(True)
    bevel((0, 3.84, 0), (6.5, 7.68, 6.67), MARBLE)
    for y in [0.3, 3.9, 7.55]:
        block((0, y, 0), (6.81, 0.52, 6.98), STONE)
    for s in SIDES:
        for t in SIDES:
            turret(s * 2.58, t * 2.8, 0.03, 1.15, 11 if t > 0 else 13, BLUE)
        block((0, 2.65, 3.43 * s), (3.1, 5.3, 0.35), NAVY)
        block((0, 2.4, 3.64 * s), (2.49, 4.8, 0.2), OAK)
        for x in SIDES:
            block((x * 0.76, 5.2, 3.67 * s), (0.71, 3.6, 0.13), SEA)
        gilded((0, 5.72, s * 3.93), 0.97)
    turret(0, 0, 6.9, 2.21, 9.1, TEAL)
    export("world_castle", "world")
    turret(0, 0, 0, 2.82, 12.47, TEAL)
    for i in range(4):
        a = i * pi / 2 + 0.62

        def sail(r, t, z):
            return r * cos(a) - t * sin(a), 7.36 + r * sin(a) + t * cos(a), z

        shaft(sail(0.1, 0, 2.86), sail(5.43, 0, 2.86), 0.15, 0.083, BARK, 7)
        loft(
            [
                [sail(r, t, 2.86 + dz) for t, dz in [(0, -0.06), (w, -0.06), (w, 0.06), (0, 0.06)]]
                for r, w in [(1.13, 0.42), (4.25, 1.14), (5.33, 1.26)]
            ],
            SNOW,
        )
        for r in (1.18, 2.2, 3.32, 4.46, 5.23):
            shaft(sail(r, 0, 2.955), sail(r, r * 0.215 + 0.17, 2.955), 0.059, 0.05, BRONZE, 6)
    shaft((0, 7.36, 2), (0, 7.36, 3.19), 0.46, 0.58, GOLD)
    gilded((0, 7.36, 3.26), 0.46)
    export("world_windmill", "world")
    for h, r, col in [(0, 1.24, STONE), (0.17, 1.1, SAND), (0.69, 1.19, MARBLE)]:
        band(h, 0.21 if h != 0.17 else 0.53, r, r, col)
    band(0.9, 0.02, 0.94, 0.94, SEA)
    for s in SIDES:
        block((s, 1.73, 0), (0.19, 1.93, 0.23), BARK)
    shaft((-1.26, 1.8, 0), (1.26, 1.8, 0), 0.11, 0.11, OAK)
    shaft((0, 0.76, 0.1), (0, 1.88, 0.1), 0.025, 0.025, GOLD)
    band(2.43, 0.68, 1.53, 0.56, TEAL, 8)
    band(2.37, 0.08, 1.58, 1.58, GOLD, 8)
    band(3.09, 0.32, 0.69, 0.03, GOLD, 8)
    export("world_well", "world")


def shrines():
    for s in SIDES:
        x = 2.01 * s
        for y, w, h, col in [
            (0, 1.2, 0.38, SLATE),
            (0.38, 1.01, 0.16, GOLD),
            (0.54, 0.89, 2.94, MARBLE),
            (3.33, 1.07, 0.23, SEA),
            (3.56, 1.18, 0.13, GOLD),
        ]:
            bevel((x, y + h / 2, 0), (w, h, w), col)
        for t in SIDES:
            block((x, 1.99, t * 0.46), (0.55, 2.64, 0.08), TEAL)
            gilded((x, 2.47, t * 0.54), 0.31)
            block((x, 1.4, t * 0.526), (0.055, 1.32, 0.04), GOLD)
    for i in range(13):
        a, b = i * pi / 13 + 0.004, (i + 1) * pi / 13 - 0.004
        loft(
            [
                [(r * cos(t), 3.49 + r * sin(t) * 0.676, z) for r, z in [(1.57, -0.4), (2.43, -0.4), (2.43, 0.4), (1.57, 0.4)]]
                for t in (a, b)
            ],
            MARBLE if i % 2 else SAND,
        )
    for z in SIDES:
        sweep(GOLD, [(1.75 * cos(i * pi / 20), 3.49 + 1.19 * sin(i * pi / 20), z * 0.417) for i in range(21)], radius=0.075, segments=6)
        gilded((0, 4.69, 0.48 * z), 0.44)
    for side in SIDES:
        x = side * 2.01
        for j in SIDES:
            for u in SIDES:
                shaft((x + u * 0.36, 0.58, j * 0.47), (x + u * 0.36, 3.29, j * 0.47), 0.066, 0.057, GOLD, 6)
                jewel((x + u * 0.36, 3.24, j * 0.47), (x + u * 0.36, 3.45, j * 0.47), 0.119, ICE, 5)
            for i in range(4):
                y = 0.85 + i * 0.32
                jewel((x, y - 0.116, j * 0.54), (x, y + 0.116, j * 0.54), 0.071, JADE, 4)
        band(3.7, 0.29, 0.51, 0.29, BLUE, 8, x=x)
        jewel((x, 3.93, 0), (x, 4.68, 0), 0.198, ICE, 6)
    for i in range(1, 12):
        t = i * pi / 12
        x, y = 2.39 * cos(t), 3.49 + 1.62 * sin(t)
        jewel((x, y - 0.16, 0.24), (x + 0.38 * cos(t), y + 0.48 * sin(t), 0.24), 0.138, GOLD if i % 2 else TEAL, 5)
    export("world_arch", "world")
    for h, dh, r, a, col in [
        (0, 0.39, 1.13, 0.98, SLATE),
        (0.39, 0.14, 1, 1, GOLD),
        (0.53, 0.67, 0.88, 0.67, SEA),
        (1.2, 2.31, 0.57, 0.52, MARBLE),
        (3.51, 0.17, 0.73, 0.76, GOLD),
        (3.68, 0.43, 0.88, 1, BLUE),
        (4.11, 0.18, 1.13, 1.02, SAND),
        (4.29, 0.32, 0.86, 0.52, MARBLE),
    ]:
        band(h, dh, r, a, col, 8)
    for i in range(4):
        a = i * pi / 2
        shaft(radial(a, 0.52, 1), radial(a, 0.49, 3.66), 0.095, 0.08, BRONZE, 6)
    gilded((0, 2.92, 0.59), 0.37)
    export("world_pillar", "world")
    band(0, 0.24, 0.58, 0.34, IRON, 8)
    band(0.21, 1.03, 0.17, 0.115, BRONZE)
    band(1.11, 0.33, 0.18, 0.44, GOLD, 8)
    band(1.37, 0.13, 0.49, 0.49, IRON, 8)
    for i in range(6):
        a = i * tau / 6
        blade(radial(a, 0.22, 1.33), radial(a + 0.55, 0.45, 1.92), 0.14, GOLD, radial(a, 1, 0))
    jewel((0, 1.42, 0), (0, 2.34, 0), 0.34, EMBER, 7)
    jewel((0, 1.47, 0.21), (-0.13, 2.12, 0.26), 0.17, LIGHT)
    export("world_torch", "world")
    bevel((0, 0.34, 0), (1.38, 0.64, 1.02), OAK)
    shaft((-0.67, 0.66, 0), (0.67, 0.66, 0), 0.42, 0.42, RUBY, 12)
    for s in SIDES:
        for t in SIDES:
            block((s * 0.63, 0.4, t * 0.48), (0.16, 0.68, 0.15), GOLD)
        shaft((s * 0.51, 0.66, 0), (s * 0.67, 0.66, 0), 0.46, 0.46, GOLD, 12)
    for y in (0.09, 0.61):
        bevel((0, y, 0), (1.46, 0.16, 1.11), BRONZE)
        block((0, y, 0.559), (1.38, 0.037, 0.05), LIGHT)
    gilded((0, 0.58, 0.59), 0.265)
    export("world_chest", "world")


def crown(c, r, colors, start):
    x, y, z = c
    for i in range(6):
        a = i * 2.4 + start
        b = 1 if i == 5 else 0.77 - 0.07 * (i % 3)
        dc = 0 if i == 5 else r * 0.49
        yy = y + r * (0.46 if i == 5 else i * 0.05)
        profile(
            (x + dc * cos(a), yy - r * 0.38, z + dc * sin(a)),
            (x + dc * cos(a), yy + r * 0.49, z + dc * sin(a)),
            [(0, r * b * 0.45), (0.41, r * b), (0.75, r * b * 0.76), (1, r * b * 0.22)],
            colors[i % len(colors)],
            7,
            1.04,
            0.09,
        )

        # Tapered leaf sprays break up the rounded crown at grazing angles.
        for j in (0, 1):
            theta = a + (j - 0.5) * 1.06
            span = r * (b + 0.213)
            bx, bz = x + dc * cos(a), z + dc * sin(a)
            blade(
                (bx + span * 0.45 * cos(theta), yy + r * 0.18, bz + span * 0.45 * sin(theta)),
                (bx + span * cos(theta), yy + r * (0.38 if j == 1 else -0.11), bz + span * sin(theta)),
                r * 0.154,
                colors[(i + j + 2) % len(colors)],
                UP,
                r * 0.054,
                0.45,
            )


def grove():
    green = (PINE, LEAF, "68ac3f", "4a9e58", "84bf50", LIME)
    crown((0, 0.51, 0), 0.975, green, 0.2)
    for i in range(8):
        a = i * tau / 8
        oval(radial(a, 0.83, 0.65 + 0.17 * (i % 3)), (0.086, 0.075, 0.08), SUN if i % 2 else SNOW, 6)
    export("world_bush", "world")
    for pink in (False, True):
        colors = ("9c5575", "dc7496", "ed8caa", "ffadb4", "ffbdcf", "ffddd8") if pink else green
        sweep(
            BARK,
            [(0, 0, 0), (-0.19, 1.4, 0), (0.13, 3.6, 0.11), (-0.25, 5.7, 0)],
            profileAxis=(1, 0, 0),
            radius=1,
            segments=9,
            pathScales=[(0.58, 0.61), (0.35, 0.38), (0.29, 0.31), (0.15, 0.18)],
        )
        for i in range(5):
            a = 2.4 * i
            shaft(radial(a, 1.15, 0.04), (0, 0.92, 0), 0.053, 0.32, OAK, 6)
            b = radial(a, (2.52 if pink else 1.22) - 0.15 * i, 4.45 + 0.54 * i)
            shaft((0, 2.43 + i * 0.56, 0), b, 0.237, 0.078, BARK, 7)
            crown(b, (1.98 if pink else 1.12) + 0.07 * (i % 3), colors, a)
        crown((0, 7.15 if pink else 6.82, 0), 2.16 if pink else 1.46, colors, 2.3)
        export("world_tree_sakura" if pink else "world_tree_green", "world")


def eyes(x, y, z, r, iris=ICE):
    for side in SIDES:
        cx = x * side
        oval((cx, y, z), (r, r * 1.2, r * 0.5), NAVY, 8)
        oval((cx, y - 0.26 * r, z + 0.33 * r), (0.76 * r, 0.74 * r, 0.21 * r), iris, 8)
        oval((cx - 0.17 * r, y + 0.36 * r, z + 0.43 * r), (0.29 * r, 0.31 * r, 0.13 * r), SNOW, 6)


def feathers(origin, span, drop, back, colors):
    x, y, z = origin
    for side in SIDES:
        a = (side * x, y, z)
        b = (side * span * 0.58, y + span * 0.15, z - 0.07)
        shaft(a, b, 0.105 * span, 0.074 * span, colors[0], 8)
        for i in range(6):
            t = i / 5
            tip = (side * span * (1 - 0.59 * t), y + span * 0.24 - drop * t, z - back * (0.23 + 0.77 * t))
            start = (side * (x * (0.52 + t * 0.44) + span * 0.27 * (1 - t)), y + 0.07 * span, z - 0.055)
            blade(start, tip, span * 0.092, colors[i % len(colors)], (0, 1, 0.25), -0.055 * span * side, 0.41)
        blade(a, (side * span * 0.87, y + span * 0.23, z - back * 0.24), span * 0.077, GOLD, (0, 1, 0.28), -0.05 * span * side, 0.52)
        jewel((b[0], b[1] - 0.085 * span, b[2]), (b[0], b[1] + 0.085 * span, b[2]), 0.072 * span, ICE)


def familiars():
    for kind, fur, trim in [("fox", HONEY, SNOW), ("cub", PEARL, ICE), ("dragon", RUBY, EMBER), ("owl", SEA, FOAM)]:
        beak = kind == "owl"
        cub = kind == "cub"
        dragon = kind == "dragon"
        oval((0, 0.257, 0), (0.197, 0.225, 0.174), fur)
        oval((0, 0.238, 0.083), (0.152, 0.172, 0.126), SNOW)
        band(0.367, 0.057, 0.2, 0.202, TEAL if not beak else BRONZE)
        gilded((0, 0.354, 0.212), 0.062, ROSE if beak else ICE)
        oval((0, 0.552, 0.022), (0.277, 0.237, 0.243), fur, 12)
        for s in SIDES:
            x = s * 0.103
            oval((x, 0.059, 0.034), (0.087, 0.06, 0.124), OAK if beak else fur, 8)
            oval((s * 0.193, 0.236, 0.034), (0.075, 0.147, 0.088), fur, 8)
            if cub:
                oval((s * 0.19, 0.711, 0), (0.103, 0.09, 0.073), PEARL, 8)
                oval((s * 0.19, 0.713, 0.039), (0.07, 0.056, 0.052), BLUSH, 8)
            elif dragon:
                profile((s * 0.158, 0.678, 0.026), (s * 0.25, 0.94, -0.096), [(0, 0.076), (0.54, 0.055), (1, 0.01)], GOLD, 8)
                blade((s * 0.168, 0.574, 0.06), (s * 0.363, 0.69, -0.044), 0.079, EMBER)
            else:
                shaft((s * 0.153, 0.666, 0.029), (s * 0.247, 0.888, 0), 0.115, 0.006, fur, 6)
                shaft((s * 0.16, 0.674, 0.088), (s * 0.239, 0.848, 0.056), 0.065, 0.004, BLUSH if not beak else LIGHT, 6)
            if beak:
                oval((x, 0.548, 0.185), (0.131, 0.132, 0.069), SNOW, 10)
                blade((s * 0.14, 0.64, 0.22), (s * 0.275, 0.758, 0.164), 0.043, LIGHT)
            else:
                oval((s * 0.08, 0.471, 0.19), (0.11, 0.072, 0.083), SNOW, 8)
            if kind == "fox":
                profile(
                    (s * 0.08, 0.12, -0.071), (s * 0.27, 0.43, -0.307), [(0, 0.041), (0.5, 0.11), (0.82, 0.094), (1, 0.054)], HONEY, 8
                )
                shaft((s * 0.27, 0.43, -0.307), (s * 0.247, 0.58, -0.31), 0.071, 0.008, SNOW, 8)
        eyes(0.105, 0.56, 0.253, 0.072 if beak else 0.051, SUN if beak else SEA)
        jewel((0, 0.437, 0.289), (0, 0.522, 0.277), 0.037, GOLD if beak else NAVY, 6)
        gilded((0, 0.705, 0.211), 0.058, trim)
        if dragon:
            feathers((0.15, 0.32, -0.066), 0.526, 0.31, 0.3, [RUBY, EMBER, HONEY])
            blade((0, 0.146, -0.085), (0, 0.34, -0.426), 0.079, EMBER, (1, 0, 0))
        export("pet_" + kind, "pets")

    for i in range(8):
        a = i * pi / 4
        blade((0, 0.145, 0), radial(a, 0.758, 0.244), 0.238, LEAF if i % 2 else JADE, UP, 0.046, 0.42)
        blade((0, 0.126, 0), radial(a, 0.528, 0.455), 0.21, BLUSH if i % 2 else ROSE, UP, 0.012, 0.48)
        blade((0, 0.166, 0), radial(a + 0.34, 0.3, 0.584), 0.124, SNOW, UP, 0.01, 0.38)
    oval((0, 0.416, 0), (0.217, 0.154, 0.217), GOLD)
    jewel((0, 0.42, 0), (0, 0.766, 0), 0.132, ICE)
    export("pet_lotus", "pets")
    profile((0, 0.024, 0), (0, 0.71, 0), [(0, 0.013), (0.24, 0.089), (0.43, 0.232), (0.76, 0.268), (1, 0.129)], IRIS, 12)
    oval((0, 0.467, 0.136), (0.215, 0.163, 0.139), NAVY)
    eyes(0.089, 0.487, 0.26, 0.052, ICE)
    for s in SIDES:
        blade((s * 0.196, 0.242, 0.083), (s * 0.357, 0.468, 0.038), 0.079, LILAC)
    gilded((0, 0.696, 0.111), 0.081)
    hoop((0, 0.787, 0), UP, 0.209, 0.02, LIGHT)
    jewel((0, 0.728, 0), (0, 0.893, 0), 0.05, ROSE)
    export("pet_wisp", "pets")


def summons():
    for kind in ("totem", "turret", "elemental"):
        heal = kind == "totem"
        spirit = kind == "elemental"
        col = ICE if spirit else JADE if heal else HONEY
        edge = SEA if spirit else PINE if heal else IRON
        if spirit:
            for i in range(7):
                a = i * tau / 7
                blade(radial(a, 0.1, 0.03), radial(a + 0.8, 0.38, 1.27), 0.215, ICE if i % 2 else JADE, radial(a, 1, 0))
            oval((0, 1.226, 0), (0.41, 0.374, 0.294), SEA)
            oval((0, 1.644, 0), (0.25, 0.27, 0.217), TEAL)
            eyes(0.101, 1.63, 0.207, 0.058, SNOW)
            for s in SIDES:
                jewel((s * 0.123, 1.747, 0), (s * 0.31, 2.081, 0), 0.094, GOLD)
                oval((s * 0.474, 1.374, 0), (0.212, 0.233, 0.22), JADE, 8)
                shaft((s * 0.554, 1.34, 0), (s * 0.635, 0.947, 0.126), 0.143, 0.115, SEA)
                oval((s * 0.635, 0.923, 0.146), (0.171, 0.211, 0.174), FOAM, 8)
            gilded((0, 1.256, 0.304), 0.193)
        else:
            for y, h, a, b, c in [
                (0, 0.154, 0.5, 0.421, edge),
                (0.154, 0.098, 0.423, 0.39, GOLD),
                (0.24, 0.111, 0.364, 0.26, BRONZE),
                (0.351, 0.612, 0.22, 0.135, edge),
                (0.798, 0.144, 0.275, 0.363, GOLD),
            ]:
                band(y, h, a, b, c, 8)
            for i in range(4):
                a = (i + 0.5) * pi / 2
                shaft(radial(a, 0.179, 0.39), radial(a, 0.548, 0.081), 0.093, 0.134, edge, 6)
                gilded(radial(a, 0.208, 0.632), 0.079, col)
            if heal:
                hoop((0, 1.346, 0), FRONT, 0.401, 0.061, GOLD)
                for s in SIDES:
                    for i in range(3):
                        blade(
                            (s * 0.238, 1.331 - 0.095 * i, 0),
                            (s * (0.882 - 0.105 * i), 1.68 - 0.23 * i, 0),
                            0.086,
                            LEAF if i % 2 else JADE,
                        )
                jewel((0, 0.938, 0), (0, 1.773, 0), 0.236, JADE, 7)
                gilded((0, 1.347, 0.215), 0.126, LIME)
                jewel((0, 1.666, 0), (0, 1.95, 0), 0.123, LIGHT)
            else:
                # A floating astrolabe with three independent crystal prongs.
                oval((0, 1.091, 0), (0.406, 0.389, 0.37), IRON, 10)
                for t in SIDES:
                    hoop((0, 1.151, 0.23 * t), FRONT, 0.382, 0.043, GOLD)
                for i in range(3):
                    a = i * tau / 3
                    x, y = 0.338 * cos(a), 1.138 + 0.338 * sin(a)
                    jewel((x, y, 0.136), (x * 1.17, y, 0.569), 0.122, GOLD)
                hoop((0, 1.106, 0), (0.65, 1, 0), 0.486, 0.031, JADE)
                jewel((0, 1.406, 0), (0, 1.684, 0), 0.092, ICE)
                gilded((0, 1.119, 0.42), 0.217, col)
        export("summon_" + kind, "pets")


def quadruped(kind):
    horse = kind == "steed"
    cat = kind == "panther"
    fur, mane, accent = (SAND, BARK, BLUE) if horse else (NAVY, PLUM, IRIS) if cat else (SLATE, FOAM, TEAL)
    y, z, w = (1.024, 0.57, 0.294) if horse else (0.67, 0.61, 0.217) if cat else (0.839, 0.636, 0.297)
    oval((0, y, 0), (w * 0.78, w * 1.07, z * 1.32), fur, 14)
    oval((0, y, -z * 0.76), (w * 1.02, w * 1.02, w * 1.16), fur)
    oval((0, y + 0.028, z * 0.73), (w * 0.9, w * 1.15, w * 1.17), fur)
    for s in SIDES:
        for front in (False, True):
            t = 1 if front else -1
            x = s * w * 0.64
            knee = z * t - (0.116 if front else -0.131)
            z0 = z * t + 0.045 * s * t
            hoof = (x, 0.093, z0)
            ankle = (x, 0.202, z0 - 0.059)
            joint = (x, y * 0.52, knee)
            hip = (x, y + 0.063, z * t * 0.806)
            oval(hip, (w * 0.514, w * 1.13, w * 0.7), fur, 8)
            shaft(hip, joint, w * 0.55, w * 0.294, fur, 8)
            shaft(joint, ankle, w * 0.316, w * 0.197, mane if not horse else BARK, 8)
            shaft(ankle, hoof, w * 0.21, w * 0.29, fur, 8)
            if horse:
                band(0, 0.136, 0.105, 0.077, INK, 8, 1.25, x, z0)
            else:
                oval((x, 0.083, z0 + 0.039), (0.105, 0.084, 0.162), mane, 8)
            shaft((x, 0.201, z0 - 0.059), (x, 0.266, z0 - 0.059), 0.093, 0.097, GOLD, 8)
            if front:
                gilded((x * 1.39, y * 0.795, z * 0.89), 0.086, accent)
    hy, hz = (1.563, 0.727) if horse else (0.842, 0.879) if cat else (1.059, 0.894)
    profile((0, y, z * 0.64), (0, hy, hz), [(0, w * 0.94), (0.57, w * 0.79), (1, w * 0.55)], fur, 10, 1.14)
    oval((0, hy, hz), (0.182, 0.201, 0.251), fur)
    muzzle = (0, hy - (0.249 if horse else 0.094), hz + (0.246 if horse else 0.228))
    shaft((0, hy, hz + 0.075), muzzle, 0.159, 0.106, fur if horse else mane, 10)
    oval(muzzle, (0.115, 0.091, 0.087), INK if horse else mane, 8)
    if not horse:
        oval((0, muzzle[1] + 0.045, muzzle[2] + 0.073), (0.076, 0.056, 0.064), INK, 8)
    for s in SIDES:
        if cat:
            oval((s * 0.126, hy + 0.148, hz - 0.045), (0.079, 0.08, 0.049), mane, 8)
        else:
            shaft((s * 0.109, hy + 0.122, hz - 0.05), (s * 0.152, hy + 0.303, hz - 0.118), 0.078, 0.008, mane, 6)
        ex, ey, ez = s * 0.148, hy + 0.047, hz + 0.116
        oval((ex, ey, ez), (0.037, 0.042, 0.046), INK, 8)
        oval((ex * 1.09, ey + 0.003, ez + 0.022), (0.023, 0.022, 0.031), SUN if cat else ICE, 8)
        if not horse:
            for i in range(4):
                blade(
                    (s * 0.106, hy + 0.132 - 0.061 * i, hz - 0.038),
                    (s * (0.236 + i * 0.013), hy + 0.135 - i * 0.109, hz - 0.398),
                    0.093,
                    mane if i % 2 else accent,
                    (1, 0, 0),
                    0.02,
                    0.58,
                )
        shaft((s * 0.146, hy - 0.007, hz + 0.024), (s * 0.108, muzzle[1] + 0.026, muzzle[2] - 0.033), 0.026, 0.023, BRONZE, 6)
    gilded((0, hy + 0.135, hz + 0.19), 0.077, ROSE if horse else ICE)
    if horse:
        for i in range(7):
            blade(
                (0, 1.679 - i * 0.064, 0.656 - 0.054 * i),
                (0.037, 1.512 - i * 0.056, 0.323 - 0.056 * i),
                0.099,
                mane if i % 2 else OAK,
                (1, 0, 0),
                0.01,
                0.89,
            )
    if not cat:
        seat = -0.14 if horse else 0.055
        oval((0, y + w * 0.862, seat), (0.211, 0.095, 0.326), BARK)
        for s in SIDES:
            bevel((s * w * 0.72, y - 0.034, seat - 0.17), (0.052, 0.44, 0.36), accent)
            bevel((s * w * 0.72, y - 0.226, seat - 0.17), (0.066, 0.047, 0.37), GOLD)
            hoop((s * (w + 0.017), y - 0.252, seat + 0.20), (1, 0, 0), 0.102, 0.023, LIGHT, 12, 5)
            oval((s * w * 0.84, y + 0.123, z * 0.95), (0.109, 0.22, 0.239), accent, 8)
            shaft((s * w, y + 0.123, z * 0.95), (s * w * 1.31, y + 0.123, z * 0.95), 0.13, 0.087, GOLD, 8)
    if cat:
        sweep(
            mane,
            [(0, y, -0.53), (0, 0.577, -0.817), (0.094, 0.448, -1.01), (0.18, 0.475, -1.26), (0.202, 0.748, -1.47)],
            radius=0.048,
            segments=8,
            profileAxis=(1, 0, 0),
        )
        jewel((0.2, 0.646, -1.426), (0.215, 0.949, -1.54), 0.077, LILAC)
        for s in SIDES:
            for i in range(5):
                oval((s * 0.201, y + 0.075 * cos(i * 2.12), i * 0.137 - 0.23), (0.032, 0.054, 0.066), IRIS, 6)
        export("beast_panther", "pets")
    else:
        end = (0, 0.151, -1.06) if horse else (0, 0.449, -1.58)
        profile((0, y + 0.126, -z * 0.931), end, [(0, 0.078), (0.34, 0.126), (0.73, 0.143), (1, 0.019)], mane, 9, 1.27)
        for s in SIDES:
            blade((s * 0.036, y, -z * 0.99), (s * 0.122, end[1] + 0.062, end[2] - 0.046), 0.076, OAK if horse else SLATE, (1, 0, 0))
        export("mount_" + kind, "mounts")


def mounts():
    for kind in ("steed", "wolf", "panther"):
        quadruped(kind)
    shaft((0, 0.197, -0.594), (0, 0.276, 1.095), 0.058, 0.039, OAK, 9)
    for z in (-0.42, -0.363, 0.215, 0.714, 1):
        shaft((0, 0.228 + z * 0.04, z), (0, 0.228 + z * 0.04, z + 0.041), 0.077, 0.077, GOLD, 10)
    jewel((0, 0.274, 0.99), (0, 0.371, 1.243), 0.129, ICE)
    hoop((0, 0.346, 1.108), (1, 0, 0), 0.134, 0.022, GOLD)
    for i in range(13):
        a = i * tau / 13
        profile(
            (0.041 * cos(a), 0.213 + 0.043 * sin(a), -0.361),
            (0.232 * cos(a), 0.239 + 0.219 * sin(a), -1.234 + 0.11 * sin(3 * a)),
            [(0, 0.045), (0.38, 0.089), (0.75, 0.084), (1, 0.008)],
            [HONEY, OAK, BRONZE][i % 3],
            6,
        )
    shaft((0, 0.22, -0.391), (0, 0.22, -0.561), 0.111, 0.186, PLUM)
    shaft((0, 0.22, -0.545), (0, 0.22, -0.592), 0.194, 0.203, GOLD)
    for s in SIDES:
        blade((0, 0.244, -0.527), (s * 0.236, 0.512, -1.024), 0.077, ROSE)
    export("mount_broom", "mounts")
    profile((0, 0.067, -0.468), (0, 0.067, 1.362), [(0, 0.292), (0.21, 0.26), (0.79, 0.165), (1, 0.005)], PEARL, 4, 0.206)
    for s in SIDES:
        blade((s * 0.117, 0.118, -0.474), (s * 0.046, 0.11, 1.144), 0.095, TEAL, UP)
        blade((0, 0.092, -0.437), (s * 0.611, 0.128, -0.74), 0.147, GOLD, UP, 0.063 * s, 0.39)
        blade((s * 0.124, 0.113, -0.496), (s * 0.485, 0.143, -0.726), 0.074, JADE, UP)
    shaft((0, 0.075, -1.242), (0, 0.075, -0.396), 0.051, 0.068, NAVY)
    for i in range(6):
        z = -1.174 + i * 0.122
        shaft((0, 0.075, z), (0, 0.075, z + 0.037), 0.069, 0.069, GOLD)
    jewel((0, 0.071, -1.368), (0, 0.071, -1.136), 0.083, ICE)
    jewel((0, 0.147, -0.602), (0, 0.147, -0.191), 0.129, ICE, 6, 0.49)
    export("mount_sword", "mounts")
    oval((0, 0.382, 0.199), (0.304, 0.25, 0.651), RUBY)
    feathers((0.177, 0.451, 0.331), 1.71, 0.628, 1.08, [EMBER, HONEY, RUBY, LIGHT])
    for i in range(7):
        t = (i - 3) / 3
        blade(
            (t * 0.132, 0.347, -0.134),
            (t * 0.717, 0.641 - 0.4 * abs(t), -1.591 + 0.5 * abs(t)),
            0.162,
            [GOLD, EMBER, RUBY, HONEY][i % 4],
            UP,
            t * 0.16,
            0.45,
        )
        blade(
            (t * 0.132, 0.414, -0.134),
            (t * 0.59, 0.701 - 0.34 * abs(t), -1.441 + 0.5 * abs(t)),
            0.075,
            [ICE, LIGHT, GOLD][i % 3],
            UP,
            t * 0.12,
        )
    profile((0, 0.341, 0.62), (0, 0.858, 1.07), [(0, 0.242), (0.54, 0.134), (1, 0.113)], EMBER)
    oval((0, 0.854, 1.104), (0.164, 0.167, 0.207), RUBY)
    eyes(0.093, 0.879, 1.234, 0.038, ICE)
    shaft((0, 0.844, 1.216), (0, 0.767, 1.551), 0.114, 0.009, GOLD, 7)
    for i in range(-1, 2):
        blade((0, 0.948, 1.09), (i * 0.123, 1.183 - 0.096 * abs(i), 0.682), 0.091, GOLD, (1, 0, 0))
    gilded((0, 0.938, 1.291), 0.065)
    oval((0, 0.57, 0.244), (0.296, 0.086, 0.318), BRONZE)
    export("mount_phoenix", "mounts")


if __name__ == "__main__":
    town()
    shrines()
    grove()
    familiars()
    summons()
    mounts()
