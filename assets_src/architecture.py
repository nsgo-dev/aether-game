"""Kiln relief modules for the mid and near layers of district buildings."""

from math import cos, sin, tau

from districts import BARK, BRONZE, CLAY, COBALT, FIR, FROST, GOLD, JADE, LAPIS, MARBLE, OAK, SEA, SIDES, TILE, WHITE, box, post
from districts import CHESTNUT, GILT, INDIGO, OCHRE, SANDSTONE, UMBER, arch_stones, course, tiers
from field import blade, block, export, hoop, jewel, loft, oval, profile, shaft, sweep

BRASS, PATINA, LACQUER, IVORY = "d69743", "328277", "9e2821", "ffebba"


def relief(name):
    export(name, "relief", vertex_ao=0.7, ao_distance=0.125)


def rosette(x, y, z, r, petals, color):
    for j in range(petals):
        a = tau * j / petals
        u, v = r * cos(a), r * sin(a)
        profile(
            (x + u * 0.07, y + v * 0.07, z),
            (x + u, y + v, z),
            [(0, 0.037 * r), (0.45, 0.22 * r), (0.72, 0.244 * r), (0.91, 0.17 * r), (1, 0.025 * r)],
            color,
            8,
            0.58,
        )
    shaft((x, y, z - 0.026), (x, y, z + 0.024), r * 0.24, r * 0.19, BRASS, 12)


def eaves():
    # One interlocking bracket and two rows of concave clay tiles per bay.
    block((0, 3.455, 3.354), (0.51, 0.176, 0.235), SEA)
    block((0, 3.322, 3.28), (0.148, 0.141, 0.32), BARK)
    for s in SIDES:
        shaft((0, 3.294, 3.428), (s * 0.206, 3.524, 3.43), 0.055, 0.076, OAK, 6)
        x = s * 0.137
        shaft((x, 3.721, 3.014), (x, 3.644, 3.565), 0.132, 0.128, TILE, 12)
        shaft((x, 3.644, 3.55), (x, 3.644, 3.61), 0.132, 0.122, SEA, 12)
    relief("eave")
    for s in SIDES:
        x = s * 0.137
        hoop((x, 3.644, 3.61), (0, 0, 1), 0.102, 0.009, BRASS, 24, 6)
        rosette(x, 3.644, 3.619, 0.088, 8, PATINA)
        for k in range(3):
            hoop((x, 3.676 + k * 0.021, 3.337 - k * 0.15), (0, 0.14, 1), 0.131, 0.009, "415668", 18, 5)
    for s in SIDES:
        sweep(
            BRASS,
            [(s * x, y, 3.497) for x, y in [(0.011, 3.38), (0.065, 3.44), (0.204, 3.44), (0.204, 3.405), (0.151, 3.405)]],
            radius=0.011,
            segments=6,
        )
    relief("eave_fine")


def pavilion():
    # One front lintel and one side balustrade. The opposite pair rotates around the pavilion centre.
    box(2.45, 0.425, 0, 0.18, 0.14, 3.98, LACQUER)
    box(2.45, 1.115, 0, 0.19, 0.055, 4.35, GOLD)
    box(2.39, 3.55, 0, 0.31, 0.29, 4.1, SEA)
    for i in range(-3, 4):
        z = i * 0.54
        box(2.45, 0.71, z, 0.11, 0.49, 0.09, OAK)
    for i in (-1, 0, 1):
        x = 2.39 * i
        block((x, 3.26, 2.23), (0.53, 0.17, 0.38), BARK)
        block((x, 3.43, 2.34), (0.79, 0.18, 0.27), PATINA)
        for sign in SIDES:
            shaft((x, 3.23, 2.34), (x + sign * 0.57, 3.69, 2.36), 0.065, 0.09, OAK, 6)
    for sign in SIDES:
        x = sign * 1.195
        box(x, 3.14, 2.14, 1.98, 0.088, 0.12, BARK)
        for j in (-3, -2, 2, 3):
            box(x + j * 0.217, 3.265, 2.14, 0.062, 0.245, 0.08, PATINA)
        hoop((x, 3.26, 2.226), (0, 0, 1), 0.21, 0.043, GOLD, 16, 6)
        for y in (3.24, 3.48):
            box(2.39, y, sign * 1.96, 0.71, 0.12, 0.44, BARK)
        shaft((2.39, 3.15, sign * 1.98), (3.06, 3.7, sign * 1.98), 0.09, 0.14, OAK, 6)
    relief("pavilion")
    # Diamond fretwork between posts, with a pin at each crossing.
    for i in range(6):
        z = (i - 2.5) * 0.54
        for sign in SIDES:
            for dy in (-0.21, 0.21):
                shaft((2.48, 0.7, z + sign * 0.27), (2.48, 0.7 + dy, z), 0.029, 0.029, PATINA, 4)
        shaft((2.49, 0.7, z + 0.27), (2.53, 0.7, z + 0.27), 0.055, 0.041, GOLD, 8)
    for sign in SIDES:
        x = sign * 1.195
        rosette(x, 3.26, 2.25, 0.19, 8, IVORY)
        for j in range(4):
            z = sign * (0.24 + 0.47 * j)
            shaft((2.44, 3.69, z), (3.32, 3.665, z), 0.072, 0.088, BARK, 8)
            shaft((3.31, 3.665, z), (3.35, 3.665, z), 0.083, 0.065, GOLD, 8)
    for j in range(15):
        x = (j - 7) * 0.44
        shaft((x, 3.69, 2.21), (x, 3.65, 3.08), 0.062, 0.086, BARK, 8)
        shaft((x, 3.65, 3.075), (x, 3.65, 3.13), 0.085, 0.066, GOLD, 8)
    relief("pavilion_fine")


def pagoda():
    # Fit the two recessed shutters on each storey of one face of hill_pagoda.
    for fine in (False, True):
        for floor in range(4):
            w, y = 3.1 - floor * 0.38, 1.42 + floor * 2.66
            z = w * 0.88 + 0.08
            for sign in SIDES:
                x = sign * w * 0.39
                span = w * 0.38
                if fine:
                    for i in (-3, -2, -1, 1, 2, 3):
                        box(x + i * span / 8, y, z + 0.079, 0.028, 0.91, 0.035, BARK)
                    for dy in (-0.34, -0.23, 0.23, 0.34):
                        box(x, y + dy, z + 0.098, span, 0.031, 0.032, BARK)
                    for side in SIDES:
                        for dy in (-0.21, 0.21):
                            shaft((x, y + dy, z + 0.13), (x + side * 0.18, y, z + 0.13), 0.029, 0.029, GOLD, 4)
                    shaft((x, y, z + 0.11), (x, y, z + 0.18), 0.077, 0.05, BRASS, 8)
                else:
                    box(x, y, z + 0.021, span, 0.94, 0.06, IVORY)
                    box(x, y, z + 0.078, 0.068, 0.98, 0.092, LACQUER)
                    for side in SIDES:
                        box(x + side * span / 2, y, z + 0.052, 0.073, 1.06, 0.135, LACQUER)
                        box(x, y + side * 0.49, z + 0.062, span + 0.16, 0.081, 0.16, OAK)
                    block((x, y - 0.574, z + 0.055), (span + 0.24, 0.097, 0.34), TILE)
            if not fine:
                for i in (-1, 0, 1):
                    x = i * w * 0.75
                    box(x, y + 0.56, z + 0.13, 0.37, 0.17, 0.31, BARK)
                    box(x, y + 0.71, z + 0.18, 0.58, 0.14, 0.44, PATINA)
        relief("pagoda_fine" if fine else "pagoda")


def crest():
    # A chrysanthemum set in a lacquered roundel on the upper lintel.
    profile((0, 0, 0.276), (0, 0, 0.393), [(0, 0.178), (0.42, 0.199), (0.7, 0.194), (1, 0.17)], LACQUER, 20)
    hoop((0, 0, 0.383), (0, 0, 1), 0.171, 0.018, BRASS, 20, 6)
    for i in range(8):
        a = tau * i / 8
        blade((0, 0, 0.407), (0.162 * cos(a), 0.162 * sin(a), 0.407), 0.041, GOLD)
    relief("crest")
    rosette(0, 0, 0.437, 0.118, 12, IVORY)
    for j in range(16):
        a = tau * j / 16
        x, y = 0.181 * cos(a), 0.181 * sin(a)
        shaft((x, y, 0.38), (x, y, 0.408), 0.014, 0.009, IVORY, 8)
    for side in SIDES:
        sweep(
            BRASS,
            [(side * x, y, 0.311) for x, y in [(0.155, 0.12), (0.215, 0.09), (0.25, 0), (0.214, -0.085), (0.155, -0.12)]],
            radius=0.014,
            segments=7,
        )
    relief("crest_fine")


def casement():
    # Fitted around one window, facing local +Z.
    for side in SIDES:
        block((side * 0.541, 0, 0.141), (0.124, 1.49, 0.173), OAK)
        for k in (-1, 1):
            box(side * 0.541, k * 0.521, 0.244, 0.17, 0.058, 0.04, BRONZE)
        for j in (-1, 1):
            shaft((side * 0.473, 0.24 * j, 0.17), (side * 0.04, 0.24 * j + 0.294, 0.17), 0.021, 0.022, BARK, 6)
            shaft((side * 0.473, 0.24 * j, 0.17), (side * 0.04, 0.24 * j - 0.294, 0.17), 0.021, 0.022, BARK, 6)
    block((0, 0.784, 0.145), (1.47, 0.195, 0.362), OAK)
    block((0, 0.917, 0.187), (1.523, 0.164, 0.4), FROST)
    block((0, -0.719, 0.185), (1.402, 0.165, 0.269), FROST)
    for i in range(8):
        x = (i - 3.5) * 0.158
        shaft((x, 0.884, 0.35), (x + 0.012, 0.781 - 0.21 * (0.5 + 0.5 * cos(i * 4)), 0.354), 0.044, 0.003, FROST, 7)
    relief("casement")
    for side in SIDES:
        for phase in (0, tau / 2):
            sweep(
                BRASS,
                [
                    (side * 0.541 + 0.036 * cos(j * tau / 9 + phase), -0.644 + j * 0.035, 0.237 + 0.013 * sin(j * tau / 9 + phase))
                    for j in range(37)
                ],
                radius=0.013,
                segments=6,
            )
        for j in (-1, 1):
            hoop((side * 0.54, j * 0.525, 0.26), (0, 0, 1), 0.047, 0.012, "657184", 14, 5)
            shaft((side * 0.54, j * 0.525, 0.23), (side * 0.54, j * 0.525, 0.278), 0.026, 0.014, BRASS, 8)
    for i in range(-2, 3):
        rosette(0.25 * i, 0.776, 0.333, 0.079, 6, BRASS)
    relief("casement_fine")


def pylon():
    # Recess the mural between fluted sandstone jambs that follow the wall taper.
    for sign in SIDES:
        for i in range(3):
            x = sign * (1.825 + i * 0.246)
            tiers(x, 1.8, [(1.71, 0.113, 0.248), (6.57, 0.096, 0.089)], SANDSTONE)
        course(sign * 2.06, 6.59, 1.785, 0.82, 0.15, 0.296, SANDSTONE)
        course(sign * 2.06, 1.775, 1.945, 0.88, 0.155, 0.309, SANDSTONE)
    relief("pylon")

    # The small roll binds the lower ends of the ribs into the cornice.
    shaft((-2.827, 7.845, 1.798), (2.827, 7.845, 1.798), 0.054, 0.054, OCHRE, 8)
    for i in range(-7, 8):
        u = i / 8
        lift = 0.32 * u**4
        sweep(GILT, [(w * u, y + lift, z) for y, w, z in (
            (7.81, 2.82, 1.756), (8.1, 2.91, 1.844), (8.38, 3.12, 2.002), (8.55, 3.39, 2.176))],
            radius=0.031, segments=6)
    for sign in SIDES:
        for i in range(2):
            x = sign * (1.948 + i * 0.246)
            shaft((x, 1.78, 1.99), (x, 6.56, 1.843), 0.04, 0.045, OCHRE, 6)
        for i in range(6):
            x = (i - 2.5) * 0.97
            course(x, 0.68 + sign * 0.012, sign * 2.08, 0.966, 0.57, 0.113, SANDSTONE)
    relief("pylon_fine")


def mill_window():
    # The back of each splayed shutter beds into the tapered drum.
    glass = "273d52"
    box(0, 3.938, 1.928, 0.916, 1.09, 0.183, glass)
    shaft((0, 4.45, 1.82), (0, 4.45, 2.021), 0.451, 0.451, glass, 24)
    arch_stones(4.45, 2.047, 0.459, 0.15, 9, "debc95")
    for s in SIDES:
        course(s * 0.527, 3.909, 1.93, 0.147, 1.093, 0.255, "d7b890")
        loft([[(s*x, y, z+dz) for y, dz in [(3.378, -0.14), (top, -0.14), (top, 0), (3.378, 0)]]
              for x, z, top in [(0.596, 2.115, 4.844), (0.941, 1.861, 4.623), (1.061, 1.78, 4.464)]], INDIGO)
    course(0, 3.359, 1.934, 1.47, 0.16, 0.562, "e3c49a")
    box(0, 4.14, 2.039, 0.051, 1.506, 0.072, CHESTNUT)
    for y in (3.734, 4.093, 4.45):
        box(0, y, 2.043, 0.91, 0.05, 0.064, CHESTNUT)
    relief("mill_window")

    for s in SIDES:
        for i in range(9):
            y = 3.506 + i * 0.124
            shaft((s * 0.644, y, 2.096), (s * 1.009, y, 1.83), 0.045, 0.045, "547396", 5)
        for y in (3.558, 4.354):
            shaft((s * 0.534, y, 2.125), (s * 0.735, y, 2.056), 0.028, 0.025, UMBER, 6)
        shaft((0, 4.45, 2.045), (s * 0.326, 4.764, 2.045), 0.022, 0.017, CHESTNUT, 6)
        course(s * 0.436, 3.209, 2.002, 0.172, 0.228, 0.281, "bf9e7c")
    relief("mill_window_fine")


def lotus():
    # A single radial sector follows the taper of the column drum.
    for sign in SIDES:
        shaft((0.127 * sign, 1.47, 0.56), (0.118 * sign, 4.365, 0.502), 0.024, 0.019, BRASS, 7)
    for k in range(5):
        y = 1.87 + k * 0.47
        z = 0.582 - (y - 1.54) * 0.022
        jewel((0, y - 0.126, z), (0, y + 0.142, z), 0.085, LAPIS if k % 2 else JADE, 6, 0.41)
    blade((0, 4.53, 0.533), (0, 5.54, 1.03), 0.128, GOLD, (0, 0, 1), 0.013)
    relief("lotus")
    for k in range(5):
        y = 1.87 + k * 0.47
        z = 0.582 - (y - 1.54) * 0.022
        sweep(
            BRASS,
            [(u, y + v, z + 0.018) for u, v in [(0, -0.169), (0.106, 0), (0, 0.17), (-0.106, 0)]],
            closed=True,
            radius=0.012,
            segments=7,
        )
        shaft((0, y, z + 0.01), (0, y, z + 0.059), 0.041, 0.026, IVORY, 10)
    for y, r in [(1.11, 0.62), (5.65, 1.0), (5.987, 1.05)]:
        rosette(0, y, r + 0.006, 0.093, 8, BRASS if y < 5.9 else LAPIS)
    sweep(PATINA, [(0, 4.59, 0.59), (0, 4.94, 0.765), (0, 5.38, 0.993)], radius=0.018, segments=8)
    relief("lotus_fine")


def balcony():
    block((0, 1.209, 2.828), (1.34, 0.125, 0.423), MARBLE)
    for s in SIDES:
        block((s * 0.414, 1.052, 2.715), (0.126, 0.271, 0.327), WHITE)
        shaft((s * 0.414, 0.854, 2.481), (s * 0.414, 1.173, 2.942), 0.054, 0.097, COBALT, 8)
    for i in range(-1, 2):
        x = 0.368 * i
        profile((x, 1.251, 2.846), (x, 1.571, 2.846), [(0, 0.119), (0.09, 0.125), (0.84, 0.159), (0.89, 0.179), (1, 0.179)], CLAY, 14)
        post(x, 2.846, 1.529, 0.019, 0.18, IVORY, 14)
        for j in range(8):
            a = tau * j / 8 + i
            blade(
                (x, 1.57, 2.846),
                (x + 0.218 * sin(a), 1.71 + 0.09 * cos(3 * a), 2.846 + 0.175 * cos(a)),
                0.063,
                FIR if j % 2 else "779731",
                (cos(a), 0, -sin(a)),
                0.045,
            )
        for j in range(4):
            a = tau * j / 4 + i
            oval(
                (x + 0.119 * cos(a), 1.79 + 0.067 * cos(4 * i + j), 2.87 + 0.127 * sin(a)),
                (0.092, 0.083, 0.083),
                "e64c6c" if i else "bb2065",
                7,
            )
    relief("balcony")
    for i in range(-1, 2):
        x = 0.368 * i
        for y, r in [(1.346, 0.138), (1.492, 0.158)]:
            hoop((x, y, 2.846), (0, 1, 0), r, 0.011, IVORY, 18, 5)
        for j in range(4):
            a = tau * j / 4 + i
            u, v, w = x + 0.119 * cos(a), 1.79 + 0.067 * cos(4 * i + j), 2.87 + 0.127 * sin(a)
            # Place individual petals on the two outward blooms. The rear buds face the shutters.
            if sin(a + 0.12) > 0:
                rosette(u, v, w + 0.065, 0.076, 5, "ff8692" if i else "f04687")
            shaft((x, 1.573, 2.846), (u, v, w), 0.012, 0.007, FIR, 6)
        for j in range(6):
            a = tau * j / 6 + i
            sweep(
                "95ac49",
                [
                    (x, 1.632, 2.846),
                    (x + 0.17 * cos(a), 1.665, 2.846 + 0.167 * sin(a)),
                    (x + 0.208 * cos(a), 1.521, 2.846 + 0.206 * sin(a)),
                ],
                radius=0.012,
                segments=6,
            )
    relief("balcony_fine")


if __name__ == "__main__":
    eaves()
    pavilion()
    pagoda()
    crest()
    casement()
    pylon()
    mill_window()
    lotus()
    balcony()
