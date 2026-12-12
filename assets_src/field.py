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

INK, IRON, SLATE, PEARL, SNOW = "171631 363052 5b6785 ccd9eb fff6dc".split()
BRONZE, GOLD, LIGHT, EMBER = "885039 e6a64c ffe18a ff6337".split()
SEA, JADE, ICE, FOAM = "104964 158c91 47d9e4 c1fff4".split()
PLUM, IRIS, LILAC, ROSE = "3b2060 7350b6 c29aff f64979".split()
BARK, OAK, PINE, LEAF, LIME = "512d2c aa6241 125758 439867 a8d858".split()
STONE, MARBLE, SAND = "7487a6 ece1c6 c3ac86".split()
SIDES = (-1, 1)
parts = []


def loft(rings, color, closed=False):
    parts.append(dict(name=f"part{len(parts)}", material="c"+color, primitive="loft",
                      sections=[[[round(x, 7) for x in p] for p in ring] for ring in rings], closed=closed))


def cross(a, b):
    x, y, z = a
    i, j, k = b
    return y*k-z*j, z*i-x*k, x*j-y*i


def unit(axis):
    length = hypot(*axis)
    return tuple(x/length for x in axis)


def offset(origin, *steps):
    return tuple(x+sum(k*v[i] for k,v in steps) for i,x in enumerate(origin))


def basis(axis):
    axis = unit(axis)
    x = (1, 0, 0) if abs(axis[0]) < .95 else (0, 0, 1)
    v = unit(cross(axis,x))
    return cross(v,axis), v


def profile(a, b, sections, color, n=10, depth=1, twist=0, phase=0):
    axis = offset(b, (-1,a))
    u, v = basis(axis)
    rings = []
    for t, radius in sections:
        c = offset(a, (t,axis))
        angles = (tau*i/n+twist*t+phase for i in range(n))
        rings.append([offset(c, (radius*cos(k),u), (radius*sin(k)*depth,v)) for k in angles])
    loft(rings, color)


def shaft(a, b, r, s, color, n=10, depth=1):
    profile(a, b, [(0, r), (1, s)], color, n, depth)


def band(y, h, r, s, color, n=12, depth=1, x=0, z=0):
    shaft((x, y, z), (x, y+h, z), r, s, color, n, depth)


def jewel(a, b, r, color, n=6, depth=1):
    profile(a, b, [(0, r*.035), (.38, r), (.67, .87*r), (1, r*.025)], color, n, depth)


def oval(c, size, color, n=10):
    x, y, z = c
    w, h, d = size
    profile((x, y-h, z), (x, y+h, z), [(.5+.5*sin(i*.49), w*cos(i*.49)) for i in range(-3, 4)], color, n, d/w)


def hoop(c, axis, r, tube, color, n=24, sides=6):
    u, v = basis(axis)
    rings = []
    for i in range(n):
        a = i*tau/n
        radial = offset((0,0,0), (cos(a),u), (sin(a),v))
        rings.append([offset(c, (r+tube*cos(j*tau/sides),radial), (-tube*sin(j*tau/sides),unit(axis))) for j in range(sides)])
    loft(rings, color, True)


def blade(a, b, w, color, normal=(0, 0, 1), curve=0, thick=.28):
    # Creased swept leaves, feather vanes and fluted plate edges.
    d = offset(b, (-1,a))
    u = unit(cross(normal,d))
    v = cross(unit(d),u)
    rings = []
    for t, span in [(0, .24), (.32, 1), (.68, .68), (1, .025)]:
        c = offset(a, (t,d), (curve*t*(1-t)*4,u))
        rings.append([offset(c, (w*span*scale,k)) for scale,k in [(1,u),(thick,v),(-1,u),(-thick,v)]])
    loft(rings, color)


def block(c, size, color):
    x, y, z = c
    w, h, d = (k/2 for k in size)
    corners = [(-1, -.85), (-.9, -1), (.9, -1), (1, -.85), (1, .85), (.9, 1), (-.9, 1), (-1, .85)]
    loft([[(x+w*i*s, y+h*t, z-d*j*s) for i, j in corners] for t, s in [(-1, .91), (-.77, 1), (.77, 1), (1, .91)]], color)


def export(name):
    materials = {}
    for part in parts:
        key = part["material"]
        metal = key[1:] in (GOLD, LIGHT, BRONZE, IRON)
        materials[key] = dict(color="#"+key[1:], roughness=.36 if metal else .78, metallic=1 if metal else 0)
    doc = dict(version=1, name=name, units="m", materials=materials, parts=parts)
    path = SOURCE / (name+".cad.yaml")
    path.write_text(json.dumps(doc, allow_nan=False))
    subprocess.run([KILN, "cad", "-palette-atlas", "-o", OUT/(name+".glb"), path], check=True)
    parts.clear()


def automaton(elite):
    plate, trim, glow = (PLUM, GOLD, ROSE) if elite else (SEA, BRONZE, ICE)
    for s in SIDES:
        x = s*.235
        block((x, .125, .075), (.38, .25, .55), IRON)
        block((x, .19, .19), (.36, .15, .36), trim)
        shaft((x, .2, 0), (x, .86, -.04), .13, .16, INK)
        band(.26, .33, .19, .16, plate, 8, x=x)
        band(.49, .065, .195, .18, GOLD, 8, x=x)
        jewel((x, .29, .2), (x, .72, .16), .155, STONE, 5, .45)
        blade((s*.24, .95, .02), (s*.52, .58, .08), .19, trim)
        # Articulated shoulder shells, flanged forearm cuffs and clenched digits.
        ax = s*(.77 if elite else .68)
        shaft((s*.52, 1.43, 0), (ax, .81, .06), .155, .12, INK)
        band(1.3, .32, .31, .18, plate, 8, x=s*.61)
        band(1.31, .06, .32, .31, GOLD, 8, x=s*.61)
        jewel((s*.61, 1.22, .31), (s*.61, 1.56, .27), .11, glow, 4, .6)
        for y, h, r, t, col in [(.6,.14,.2,.25,trim),(.74,.36,.25,.22,plate),(1.07,.08,.24,.24,GOLD)]:
            band(y,h,r,t,col,8,x=ax,z=.09)
        for i in (-1,0,1):
            block((ax+i*.12,.54,.14),(.112,.22,.27),IRON)
        if elite:
            for k in range(3):
                blade((s*.56, 1.45, -.07-k*.08), (s*(.79+k*.16), 2.09-k*.18, -.17), .13, [GOLD, IRIS, PLUM][k], curve=s*.07)
    band(.72,.45,.28,.35,INK)
    band(.82,.11,.36,.38,trim)
    band(.95,.5,.34,.59,plate,10,.76)
    band(1.43,.11,.59,.38,trim,10,.76)
    for s in SIDES:
        blade((0,1.05,.29),(s*.54,1.52,.23),.105,GOLD,curve=-s*.09)
        blade((s*.09,1.1,.33),(s*.45,1.27,.25),.056,glow)
    hoop((0,1.31,.417),(0,0,1),.2,.045,GOLD,16)
    oval((0,1.31,.424),(.17,.17,.087),glow)
    jewel((0,1.17,.51),(0,1.46,.51),.075,LIGHT,4)
    band(1.49,.32,.235,.25,INK,8)
    band(1.74,.15,.301,.13,plate,8)
    band(1.74,.04,.304,.3,GOLD,8)
    for s in SIDES:
        blade((s*.215,1.61,.15),(s*(.47 if elite else .34),2.17 if elite else 1.91,-.1),.091,trim,curve=-s*.067)
        blade((s*.04,1.64,.252),(s*.211,1.705,.177),.036,glow)
    jewel((0,1.56,.27),(0,2.07 if elite else 1.91,.235),.086,GOLD,4,.75)
    export("sentinel" if elite else "stalker")


def mage():
    # Scalloped hem, deep cowl, beaked mask and astrolabe.
    profile((0,.15,0),(0,1.11,0),[(0,.46),(.22,.385),(.7,.22),(1,.32)],PLUM,12,.84)
    for i in range(12):
        a = tau*i/12
        u = (cos(a),0,sin(a))
        blade(offset((0,1,0),(.25,u)), offset((0,.03+(i%2)*.15,0),(.55,u)), .13, IRIS if i%2 else SEA, u, .07)
    band(.78,.09,.319,.299,GOLD,12,.88)
    band(.87,.26,.302,.45,IRON,12,.85)
    oval((0,1.39,0),(.417,.424,.35),IRIS,14)
    oval((0,1.38,.182),(.35,.32,.24),INK,16)
    for s in SIDES:
        blade((0,1.82,.19),(s*.345,1.19,.205),.115,GOLD,curve=s*.12)
        blade((s*.041,1.34,.42),(s*.239,1.46,.37),.05,ICE)
        blade((s*.11,1.14,.27),(s*.62,1.34,-.17),.128,LILAC,curve=-s*.095)
        shaft((s*.26,1.03,0),(s*.62,.74,.17),.105,.24,IRIS,8)
        shaft((s*.58,.77,.15),(s*.635,.725,.18),.245,.25,GOLD,8)
        oval((s*.65,.72,.245),(.12,.1,.116),INK,8)
        blade((s*.32,1.09,0),(s*.72,.21,-.35),.119,JADE,curve=s*.17)
    jewel((0,1.15,.41),(0,1.55,.43),.075,GOLD,5)
    profile((0,1.57,0),(-.34,2.17,-.25),[(0,.38),(.45,.25),(1,.015)],PLUM,10)
    hoop((.68,1.39,.25),(0,0,1),.186,.033,GOLD,16)
    shaft((.68,.17,.25),(.68,1.22,.25),.03,.047,BRONZE,8)
    jewel((.68,1.18,.25),(.68,1.61,.25),.095,ICE)
    export("oracle")


def seraph():
    # Silver winged helm, enamel cuirass, split mantle and pointed sabatons.
    for s in SIDES:
        x = s*.12
        shaft((x,.16,.01),(x,.78,0),.064,.107,INK,8)
        shaft((x,.12,0),(x,.46,0),.087,.112,IRIS,8)
        blade((x,.09,.09),(x,.57,.1),.09,GOLD)
        block((x,.079,.043),(.154,.143,.26),IRON)
        blade((s*.14,.83,-.1),(s*.52,.07,-.3),.16,PLUM,curve=s*.122)
        blade((s*.17,.84,.1),(s*.36,.43,.17),.14,LILAC)
        shaft((s*.24,1.05,0),(s*.485,.76,.144),.095,.062,IRON,8)
        shaft((s*.37,.88,.09),(s*.485,.76,.144),.1,.08,GOLD,8)
        oval((s*.5,.737,.148),(.068,.09,.073),PLUM,8)
        blade((s*.14,1,.08),(s*.44,1.18,0),.136,PEARL,curve=s*.08)
        blade((s*.15,1.34,.1),(s*.39,1.61,-.03),.085,SNOW,curve=-s*.05)
        blade((s*.12,1.29,-.08),(s*.25,.57,-.245),.15,LILAC,curve=s*.1)
    profile((0,.55,0),(0,1.11,0),[(0,.32),(.52,.158),(.83,.264),(1,.223)],PLUM,10,.79)
    band(.75,.087,.216,.19,GOLD,10,.8)
    band(.865,.174,.2,.295,PEARL,10,.78)
    oval((0,1.27,0),(.215,.218,.208),IRON,12)
    band(1.31,.16,.232,.084,PEARL)
    for s in SIDES:
        blade((0,1.24,.212),(s*.24,1.363,.117),.065,GOLD)
        blade((s*.029,1.221,.207),(s*.151,1.267,.162),.027,FOAM)
        blade((0,.84,.17),(s*.251,1.089,.168),.057,GOLD)
    jewel((0,.888,.233),(0,1.148,.221),.082,ROSE,5)
    jewel((0,1.252,.22),(0,1.529,.13),.061,GOLD,4)
    export("seraph")
    for s in SIDES:
        for i in range(6):
            blade((s*.13,.04-i*.035,0),(s*(1.22-.081*i),.67-i*.245,-.21),.136,[SNOW,PEARL,LILAC][i//2],curve=s*.162)
        blade((s*.1,-.13,.05),(s*.86,.54,-.07),.14,GOLD,curve=s*.16)
        blade((s*.12,-.12,.09),(s*.74,.48,.01),.107,IRIS,curve=s*.12)
    export("pinions")


automaton(False)
automaton(True)
mage()
seraph()


def radial(angle, radius, height):
    return radius*cos(angle), height, radius*sin(angle)


def relics():
    # Each glint has a solid silhouette even with the additive pass disabled.
    for name, col in [("frostheart", ICE), ("starcore", ROSE), ("essence", LILAC), ("windseed", JADE)]:
        if name == "frostheart":
            jewel((0,-.91,0),(0,.9,0),.33,col)
            for i in range(6):
                a = i*tau/6
                jewel(radial(a,.29,-.45),radial(a,.59,.42 if i%2 else .67),.12,FOAM if i%2 else JADE)
            hoop((0,0,0),(0,1,0),.451,.047,GOLD)
        elif name == "windseed":
            oval((0,0,0),(.21,.225,.19),ICE)
            for s in SIDES:
                for i in range(3):
                    blade((s*.09,-i*.05,0),(s*(.65-i*.12),.34-i*.18,0),.088,[GOLD,FOAM,col][i],curve=-s*.072)
            jewel((0,-.46,0),(0,.02,0),.096,GOLD)
        else:
            r = .67 if name=="starcore" else .41
            for i,axis in enumerate([(0,0,1),(.82,.57,0),(-.82,.57,0)]):
                hoop((0,0,0),axis,r*(1-i*.13),.046 if i==0 else .027,[GOLD,col,BRONZE][i])
            oval((0,0,0),(r*.42,)*3,PLUM)
            jewel((0,-r*.61,r*.32),(0,r*.61,r*.32),r*.24,col,5)
            for s in SIDES:
                jewel((0,s*r*.77,0),(0,s*r*1.44,0),r*.17,LIGHT,4)
        export(name)

    # Silk loot purse with bullion clasp and a twisted silk knot.
    profile((0,-.245,0),(0,.13,0),[(0,.13),(.21,.23),(.49,.241),(.9,.126),(1,.101)],SEA,12,.79)
    band(.092,.056,.115,.111,GOLD)
    band(.14,.101,.093,.155,JADE,10,.81)
    for s in SIDES:
        hoop((s*.092,.137,.09),(0,0,1),.066,.021,LIGHT,10,5)
        blade((0,.157,.11),(s*.16,-.071,.144),.025,GOLD,curve=s*.034)
    jewel((0,-.164,.196),(0,.055,.183),.081,GOLD,4)
    export("purse")

    hoop((0,0,0),(0,0,1),.33,.078,GOLD,24,8)
    hoop((0,0,0),(0,0,1),.134,.066,BRONZE,16)
    for i in range(12):
        a = i*tau/12
        axis = (cos(a),sin(a),0)
        shaft(tuple(.33*x for x in axis),tuple(.49*x for x in axis),.089,.076,BRONZE,6)
        if i%2:
            shaft(tuple(.124*x for x in axis),tuple(.321*x for x in axis),.045,.055,GOLD,6)
            oval((.33*cos(a),.33*sin(a),.071),(.035,)*3,ICE,6)
    export("gear")

    oval((0,0,0),(.356,.205,.191),"bc4543")
    for x in (-.21,-.155,.126,.181):
        hoop((x,0,0),(1,0,0),.192-.8*x*x,.022,SAND,12)
    shaft((.15,0,0),(.5,0,0),.066,.052,MARBLE)
    for s in SIDES:
        oval((.47,s*.057,0),(.097,.067,.064),SNOW,8)
    export("provisions")


def gathering():
    for state in ("ore","quarry"):
        for i in range(8):
            a=i*tau/8
            x,y,z=radial(a,.4,.04)
            profile((x,0,z),(x*1.11,.25+.074*sin(i*3),z*1.11),[(0,.274),(.32,.293),(1,.167)], [IRON,SLATE,STONE][i%3],6,.91,.28)
        band(.02,.19,.443,.322,IRON,8)
        if state=="ore":
            for i in range(5):
                a=i*tau/5
                jewel(radial(a,.154,.106),radial(a,.64,.62+.24*cos(i*4)),.165,[JADE,ICE,GOLD][i%3],5)
            jewel((0,.115,0),(-.12,1.26,.1),.237,ICE,6)
            jewel((.03,.26,.16),(.21,.947,.29),.133,FOAM,5)
        export(state)
    for state in ("sunleaf","sprout"):
        for i in range(15):
            a=i*tau/15
            blade((0,0,0),radial(a,.5+.15*sin(i*4),.21+.16*(i%3)),.112,[PINE,LEAF,LIME][i%3],radial(a+pi/2,1,0),.099)
        if state=="sunleaf":
            for j in range(4):
                x,y,z=radial(j*2.1,.31 if j else 0,.62+j*.053 if j else .976)
                shaft((0,0,0),(x,y,z),.031,.018,LEAF,6)
                for i in range(7):
                    a=tau*i/7
                    blade((x,y,z),(x+.22*cos(a),y+.115,z+.22*sin(a)),.082,LIGHT if i%2 else SNOW,(0,1,0))
                oval((x,y+.068,z),(.103,.095,.103),GOLD,8)
        export(state)
    profile((0,0,-.32),(0,0,.342),[(0,.027),(.42,.153),(.69,.176),(.88,.12),(1,.025)],ICE,10,.74)
    for s in SIDES:
        blade((0,0,-.22),(0,s*.188,-.47),.088,JADE,(1,0,0))
        blade((s*.09,0,.05),(s*.215,-.116,-.137),.076,FOAM,(0,1,0))
        oval((s*.137,.022,.178),(.023,.034,.039),INK,8)
    blade((0,.085,.063),(0,.204,-.145),.058,SEA,(1,0,0))
    export("silverfish")
    for i in range(5):
        a=tau*i/5
        x,y,z=radial(a,.294,.066)
        band(y,.028,.151,.167,JADE,8,x=x,z=z)
        blade((x,0,z),radial(a,.44,.245),.056,LEAF)
    export("lilies")


def sanctuary():
    for statue in (False,True):
        for y,h,r,s,color in [(0,.23,1,.91,SLATE),(.23,.16,.905,.84,MARBLE),(.39,.068,.85,.784,GOLD),(.458,.275,.737,.509,SEA),(.733,.12,.62,.56,PEARL)]:
            band(y,h,r,s,color,8)
        if statue:
            # Cloaked keeper standing above the steps, cradling the waypoint.
            profile((0,.83,0),(0,3.02,0),[(0,.72),(.28,.52),(.71,.298),(.91,.53),(1,.241)],MARBLE,14,.82)
            for s in SIDES:
                for i in range(5):
                    blade((s*.237,2.64-i*.12,-.16),(s*(1.53-i*.173),4.12-i*.47,-.48),.242,PEARL if i%2 else STONE,curve=s*.23)
                blade((s*.19,2.74,.211),(s*.426,.85,.44),.18,SAND,curve=s*.196)
                shaft((s*.389,2.834,0),(s*.52,3.436,.28),.189,.127,MARBLE,8)
                shaft((s*.52,3.436,.28),(s*.26,3.959,.05),.121,.084,GOLD,8)
            oval((0,3.265,0),(.394,.516,.386),PEARL)
            oval((0,3.209,.163),(.285,.32,.325),STONE)
            jewel((0,3.31,.493),(0,3.826,.286),.094,GOLD)
            hoop((0,3.326,-.301),(0,0,1),.735,.061,GOLD)
        else:
            band(.85,1.26,.41,.263,MARBLE,8)
            band(1.942,.206,.32,.576,SEA,8)
            band(2.148,.082,.61,.556,GOLD,8)
            for i in range(6):
                a=tau*i/6
                blade(radial(a,.425,.73),radial(a,.286,1.943),.103,JADE,radial(a,1,0))
                blade(radial(a,.38,2.088),radial(a,.699,2.913),.157,GOLD,radial(a,1,0),.122)
        export("keeper" if statue else "waypoint")

    for y,h,r,s,col in [(0,.19,2.66,2.55,STONE),(.19,.082,2.536,2.541,GOLD),(.272,.358,2.45,2.36,MARBLE),(.63,.104,2.489,2.48,SAND),(.734,.631,.841,.389,PEARL),(1.365,.347,.391,.485,SEA),(1.712,.346,.537,1.39,MARBLE),(2.058,.082,1.41,1.405,GOLD),(2.14,.053,1.385,1.28,ICE),(2.193,.71,.437,.193,MARBLE)]:
        band(y,h,r,s,col,24)
    for i in range(12):
        a=tau*i/12
        x,y,z=radial(a,2.413,.447)
        jewel((x,.241,z),(x,.658,z),.169,JADE,4)
        blade(radial(a,.38,1.488),radial(a,1.44,2.15),.165,SEA,radial(a,1,0),.08)
        if i%2:
            blade(radial(a,.295,2.246),radial(a,.536,3.191),.157,GOLD,radial(a,1,0),.134)
    hoop((0,.743,0),(0,1,0),2.427,.092,MARBLE,36)
    export("fountain")
    for y,h,r,s,col in [(0,.23,.286,.19,STONE),(.23,.109,.211,.208,GOLD),(.339,2.647,.099,.064,SEA),(2.986,.207,.114,.062,BRONZE),(3.193,.186,.086,.006,GOLD)]:
        band(y,h,r,s,col,8)
    shaft((0,3.12,0),(.58,3.12,0),.055,.045,BRONZE,8)
    shaft((0,2.674,0),(.42,3.122,0),.048,.031,GOLD,8)
    for y,r,s in [(2.526,.04,.182),(3.018,.254,.064)]:
        band(y,.112,r,s,GOLD,8,x=.48)
    for s in SIDES:
        shaft((.48+s*.133,2.616,0),(.48+s*.18,3.045,0),.026,.021,BRONZE,6)
    export("lantern")


relics()
gathering()
sanctuary()


def beasts():
    for bear in (True, False):
        fur, mane, gem = (BARK, OAK, EMBER) if bear else (SLATE, PEARL, ICE)
        h = .68 if bear else .779
        w = .41 if bear else .25
        l = .57 if bear else .744
        oval((0,h,0),(w,w,l),fur,12)
        oval((0,h+.108,.294),(w*1.1,w*1.11,w),mane)
        for s in SIDES:
            for end in SIDES:
                x, z = s*w*.67, end*l*.61
                shaft((x,.109,z),(x,h,z*.87),w*.317,w*.55,fur,8)
                oval((x,.105,z+.04),(w*.42,.11,.197),IRON,8)
                band(.21,.089,w*.411,w*.44,GOLD,8,x=x,z=z)
            for i in range(3):
                blade((s*w*.44,h+.276,.386-i*.14),(s*w*1.064,h-.07,.25-i*.14),w*.417, [GOLD,IRON,STONE][i],curve=s*.08)
        oval((0,h+.239,l*.844),(w*.898,w*.814,w*.853),fur)
        oval((0,h+.194,l+.133),(w*.56,w*.43,.221),mane)
        oval((0,h+.22,l+.304),(w*.304,.06,.077),INK,8)
        for s in SIDES:
            if bear:
                oval((s*.274,h+.456,.47),(.11,.125,.092),BARK,8)
            else:
                blade((s*.091,h+.344,.612),(s*.195,1.482,.53),.101,IRON,thick=.73)
                blade((s*.104,h+.354,.659),(s*.173,1.42,.592),.055,ICE)
            oval((s*w*.438,h+.302,l+w*.511),(.057,.038,.05),gem,8)
        jewel((0,h+.315,l+w*.65),(0,h+.571,l*.88),.118,GOLD,5)
        if not bear:
            profile((0,h,-.45),(0,.357,-1.309),[(0,.082),(.4,.146),(.78,.115),(1,.012)],PEARL,8)
        export("rockbear" if bear else "frostwolf")

    oval((0,.241,0),(.186,.161,.47),SEA)
    oval((0,.32,.321),(.173,.166,.183),PEARL)
    jewel((0,.363,.432),(0,.246,.627),.083,GOLD)
    for s in SIDES:
        oval((s*.113,.337,.441),(.045,.04,.043),INK,8)
        for i in range(7):
            blade((s*.117,.287,.227-i*.065),(s*(1.52-i*.102),.72-i*.083,.216-i*.166),.151,[JADE,SEA,SLATE,IRON][i//2],(0,1,0),s*.134)
        blade((0,.323,.254),(s*1.244,.642,.246),.187,PEARL,(0,1,0),s*.21)
        blade((s*.046,.217,-.21),(s*.28,.205,-.801),.124,JADE,(0,1,0))
    export("falcon")


def landscape():
    # Match the scene's one-metre pier modules and the waterline of the hanging islands.
    for i in range(14):
        z=(i+.5)/14-.5
        block((0,.241,z),(.99,.512,.067), [OAK,"995138","bc7650"][i%3])
        for s in SIDES:
            band(.49,.022,.011,.011,IRON,6,x=s*.414,z=z)
    for s in SIDES:
        block((s*.343,-.218,0),(.132,.55,.98),BARK)
    export("pier")
    band(-.5,.967,.44,.432,OAK,9)
    for y in (-.29,.29,.36):
        band(y,.052,.482,.482,BRONZE,9)
    band(.437,.066,.478,.438,SAND,9)
    export("bollard")
    for i in range(12):
        a=i*tau/12
        blade(radial(a,.069,0),radial(a,.219+.05*cos(i*3),.35+.218*sin(i*4)),.048,LEAF,radial(a,1,0),.04)
    export("grass")

    for i in range(5):
        a=i*tau/5
        jewel(radial(a,.14,-.81),radial(a,.525,.64+.183*cos(i*5)),.177,ICE,5)
    jewel((0,-.895,0),(0,1.162,0),.38,FOAM)
    export("spire")
    jewel((0,-.95,0),(0,1.15,0),.383,ICE,7)
    for i in range(4):
        a=i*tau/4
        blade(radial(a,.066,-.774),radial(a,.373,.284),.106,GOLD,radial(a,1,0),.161)
    export("prism")
    profile((0,-1,0),(0,1,0),[(0,.321),(.113,.791),(.65,1),(.907,.74),(1,.42)],LIGHT,8)
    export("glass")
    for i in range(6):
        x=(i+.5)/6-.5
        loft([[(x*scale+w, y, z*.49+.094*sin(i*2)) for w,z in [(-.084,1),(.084,1),(.084,-1),(-.084,-1)]] for y,scale in [(-.5,1.08),(-.26,.86),(.23,.95),(.483,1),(.5,.89)]],FOAM)
    export("cascade")
    for i in range(7):
        a=i*tau/7
        shaft(radial(a,.071,2.39),radial(a,1.41,4.139),.199,.069,OAK,6)
        shaft(radial(a,.099,.74),radial(a,.844,.07),.25,.099,BARK,6)
    profile((0,0,0),(.14,4,0),[(0,.589),(.2,.36),(.47,.272),(.64,.33),(1,.078)],OAK,9)
    export("bough")
    for i in range(10):
        a=i*tau/10
        profile(radial(a,.398,.014),radial(a,.174,.54+.21*cos(3*i)),[(0,.172),(.169,.19),(.75,.096),(1,.014)],STONE,6,1,.24)
    profile((0,0,0),(.055,1,0),[(0,.554),(.132,.501),(.411,.345),(.757,.121),(1,.049)],SLATE,11,1,.23)
    export("island")

    # A compass rose inlaid in the stepped rim, kept below the playable floor.
    band(-.316,.28,.984,.992,SLATE,40)
    band(-.036,.031,1,1,GOLD,40)
    for i in range(16):
        a=i*tau/16
        blade(radial(a,.951,-.302),radial(a,1.023,-.015),.068,STONE,radial(a,1,0))
    export("dais")
    profile((0,0,0),(0,1,0),[(0,1),(.12,.78),(.78,.58),(1,.034)],LIGHT,10)
    export("beam")


beasts()
landscape()
