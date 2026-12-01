"""Example generator: a mossy boulder, PBR-textured (natural; example_crate.py is
the manufactured counterpart).

Natural shapes are grown, not assembled: start dense, squash out of round,
displace with seeded noise, cut a few flat fracture planes, sink and drop the
buried underside, then decimate to the budget. Color comes from layered masks
(variation, cavity dirt, top-facing moss) baked into one atlas.

Copy to tools/<name>_model.py (with clmodel.py beside it) and adapt.

    blender --background --python tools/rock_model.py

Writes art/boulder/Boulder.blend, previews and textures, and assets/nature/Boulder.fbx.
"""
import random
import sys
from pathlib import Path

import bmesh
from mathutils import Vector

sys.path.insert(0, str(Path(__file__).resolve().parent))
import clmodel as cl

ROOT = Path(__file__).resolve().parent.parent
NAME = "Boulder"
ART = ROOT / "art" / "boulder"
OUT = ROOT / "assets" / "nature"
SIZE = (6.0, 4.4, 3.2)  # studs: wider than deep, lower than wide, like a settled rock
SEED = 7                # change for a new rock; keep it fixed so rebuilds export the same file
TRIS = 900              # budget for a mid-size scenery rock


def stone_material():
    mat = cl.material("stone", (128, 124, 116), roughness=0.9)
    # Big blotches of tone, then darker grime in the cracks, then moss on top.
    tone = cl.node_noise(mat, scale=0.5, detail=3, seed=SEED)
    stone = cl.node_ramp(mat, tone, [(0.35, (96, 92, 86)), (0.65, (152, 147, 136))])
    grime = cl.node_mix(mat, cl.node_cavity(mat, distance=0.6), stone, (58, 54, 48))
    patches = cl.node_noise(mat, scale=0.9, detail=6, seed=SEED + 1)
    up = cl.node_math(mat, "MULTIPLY", cl.node_facing_up(mat), patches)
    moss_mask = cl.node_ramp(mat, up, [(0.30, 0.0), (0.40, 1.0)])   # soft-edged threshold
    moss = cl.node_ramp(mat, patches, [(0.3, (54, 68, 34)), (0.7, (92, 108, 54))])
    cl.wire(mat, "Base Color", cl.node_mix(mat, moss_mask, grime, moss))
    cl.wire(mat, "Roughness", cl.node_ramp(mat, moss_mask, [(0.0, 0.82), (1.0, 0.97)]))
    cl.node_bump(mat, cl.node_noise(mat, scale=6, detail=8, seed=SEED + 2), strength=0.35)
    return mat


def build():
    cl.begin(ART / f"{NAME}.blend")
    col = cl.collection(NAME)
    stone = stone_material()

    bm = bmesh.new()
    bmesh.ops.create_icosphere(bm, subdivisions=5, radius=0.5)       # dense: ~5k tris to sculpt
    bmesh.ops.scale(bm, vec=Vector(SIZE), verts=bm.verts)
    cl.organic(bm, amount=0.55, scale=2.2, seed=SEED, octaves=2)      # big lumps: the silhouette
    cl.organic(bm, amount=0.12, scale=0.6, seed=SEED + 1, octaves=3)  # small knobs: the surface

    # Fracture planes: rocks split along flat faces. Clamp everything past a
    # plane onto it; it reads as a broken face against the weathered rest.
    rng = random.Random(SEED)
    for _ in range(3):
        n = Vector((rng.uniform(-1, 1), rng.uniform(-1, 1), rng.uniform(-0.2, 0.8))).normalized()
        depth = max(abs(n.x) * SIZE[0], abs(n.y) * SIZE[1], abs(n.z) * SIZE[2]) * 0.36
        for v in bm.verts:
            over = v.co.dot(n) - depth
            if over > 0:
                v.co -= n * over

    # Sink it so it sits in the ground, flatten the bottom, drop buried faces.
    lo = min(v.co.z for v in bm.verts)
    sink = SIZE[2] * 0.12
    for v in bm.verts:
        v.co.z -= lo + sink
        v.co.z = max(v.co.z, -0.05)
    buried = [f for f in bm.faces if all(v.co.z <= -0.04 for v in f.verts)]
    bmesh.ops.delete(bm, geom=buried, context="FACES")

    rock = cl.mesh_object(NAME, bm, [stone], col, origin=(0, 0, 0), smooth=True)
    cl.decimate(rock, TRIS)
    objects = [rock]

    cl.unwrap_atlas(objects)
    textures = cl.bake_atlas(objects, NAME, ART / "textures", size=512,
                             maps=("color", "roughness", "normal"), ao=0.4)
    problems = cl.validate(objects, textured=True, tri_budget=TRIS)
    files = [cl.export_model(OUT / f"{NAME}.fbx", None, objects, textured=True)]
    renders = cl.render_previews(ART, NAME, objects)
    return cl.finish(NAME, ART / f"{NAME}.blend", objects, files=files, textures=textures,
                     renders=renders, problems=problems)


build()
