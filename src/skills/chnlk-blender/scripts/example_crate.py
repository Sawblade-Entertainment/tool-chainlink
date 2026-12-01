"""Example generator: a wooden crate with a metal frame, PBR-textured (manufactured;
example_rock.py is the natural counterpart).

Copy to tools/<name>_model.py (with clmodel.py beside it) and adapt.

    blender --background --python tools/crate_model.py

Writes art/crate/Crate.blend, previews and textures, and assets/props/Crate.fbx.
Verified end to end: imports at 3.02 studs with a SurfaceAppearance.
"""
import sys
from pathlib import Path

import bmesh

sys.path.insert(0, str(Path(__file__).resolve().parent))
import clmodel as cl

ROOT = Path(__file__).resolve().parent.parent
NAME = "Crate"
ART = ROOT / "art" / "crate"
OUT = ROOT / "assets" / "props"
SIZE = 3.0  # studs


def build():
    cl.begin(ART / f"{NAME}.blend")
    col = cl.collection(NAME)

    # Wood grain runs along each plank, so side planks (vertical) and top planks
    # (along Y) get their own material. Dirt collects in the gaps between planks.
    def wood(name, stretch):
        mat = cl.material(name, (150, 100, 58), roughness=0.85)
        grain = cl.node_noise(mat, scale=3.0, detail=6.0, stretch=stretch)
        color = cl.node_ramp(mat, grain, [(0.0, (104, 66, 36)), (1.0, (186, 134, 82))])
        cl.wire(mat, "Base Color", cl.node_mix(mat, cl.node_cavity(mat, 0.3), color, (62, 42, 26)))
        cl.node_bump(mat, grain, strength=0.4)
        return mat

    side = wood("wood_side", (1.0, 1.0, 0.1))
    top = wood("wood_top", (1.0, 0.1, 1.0))

    # Painted iron frame, worn to bare metal on its edges.
    metal = cl.material("metal", (58, 62, 70), roughness=0.55)
    worn = cl.node_math(metal, "MULTIPLY", cl.node_edges(metal, 0.03), cl.node_noise(metal, scale=5.0, seed=2))
    cl.wire(metal, "Base Color", cl.node_mix(metal, worn, (58, 62, 70), (165, 168, 172)))
    cl.wire(metal, "Metallic", cl.node_ramp(metal, worn, [(0.3, 0.0), (0.6, 1.0)]))
    cl.wire(metal, "Roughness", cl.node_ramp(metal, worn, [(0.3, 0.55), (0.6, 0.3)]))
    dark = cl.material("gap", (40, 28, 20), roughness=0.9)

    bm = bmesh.new()
    h = SIZE / 2
    cl.box(bm, (0, 0, h), (SIZE * 0.86, SIZE * 0.86, SIZE * 0.86), 2)  # dark core seen through the gaps
    plank = SIZE * 0.92 / 4
    for i in range(4):  # planks on the four sides and top/bottom
        o = -SIZE * 0.46 + plank * (i + 0.5)
        for sx in (-1, 1):
            cl.box(bm, (sx * SIZE * 0.47, o, h), (0.12, plank * 0.92, SIZE * 0.9), 0, 0.02)
            cl.box(bm, (o, sx * SIZE * 0.47, h), (plank * 0.92, 0.12, SIZE * 0.9), 0, 0.02)
            cl.box(bm, (o, 0, h + sx * SIZE * 0.47), (plank * 0.92, SIZE * 0.9, 0.12), 3, 0.02)
    e = SIZE * 0.5 - 0.09
    for sx in (-1, 1):  # metal frame along the 12 edges
        for sy in (-1, 1):
            cl.box(bm, (sx * e, sy * e, h), (0.2, 0.2, SIZE), 1, 0.03)
            cl.box(bm, (sx * e, 0, h + sy * e), (0.2, SIZE, 0.2), 1, 0.03)
            cl.box(bm, (0, sx * e, h + sy * e), (SIZE, 0.2, 0.2), 1, 0.03)
    crate = cl.mesh_object(NAME, bm, [side, metal, dark, top], col, origin=(0, 0, 0), smooth=False)
    objects = [crate]

    cl.unwrap_atlas(objects)
    textures = cl.bake_atlas(objects, NAME, ART / "textures", size=1024,
                             maps=("color", "roughness", "metallic", "normal"), ao=0.6)
    problems = cl.validate(objects, textured=True, tri_budget=3000)
    files = [cl.export_model(OUT / f"{NAME}.fbx", None, objects, textured=True)]
    renders = cl.render_previews(ART, NAME, objects)
    return cl.finish(NAME, ART / f"{NAME}.blend", objects, files=files, textures=textures,
                     renders=renders, problems=problems)


build()
