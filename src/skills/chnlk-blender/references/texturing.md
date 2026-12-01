# Texturing for Roblox

From reference colors to baked maps: how to build materials with the `clmodel` node helpers, how `unwrap_atlas` and `bake_atlas` work, and what Roblox does with the result.

## Contents

- What arrives in Roblox
- The texture workflow
- Masks
- Material recipes
- CC0 texture sets
- Stylized looks
- Atlas layout, texel density and kits
- Baking
- Checking the bake
- Vertex colors instead
- Not handled by the helper

## What arrives in Roblox

An FBX whose material is a Principled BSDF fed by image textures uploads through `chainlink assets` as a MeshPart with a `SurfaceAppearance` child holding `ColorMap`, `NormalMap`, `RoughnessMap` and `MetalnessMap`; each map becomes its own image asset automatically. `MeshPart.TextureID` stays empty. This was verified with all four maps; a color-only bake is expected to arrive the same way with just `ColorMap`, so confirm it in the Studio check the first time.

Consequences for game code:

- SurfaceAppearance maps cannot be changed by scripts at runtime. To recolor in game, either use vertex colors and `MeshPart.Color`, or set `SurfaceAppearance.Color` (a tint multiplied over the color map).
- With the default `AlphaMode = Overlay`, `MeshPart.Color` only shows where the color map is transparent. `bake_atlas` writes opaque maps.
- Swapping looks (skins) means separate model files, one per look.
- Every map costs memory on the player's device, and low-end devices get lower resolutions. Four 1024 maps on a pickup is waste.

## The texture workflow

1. **Sample base colors** from the references with `cl.sample_colors` (see `review.md`), two or three evenly lit spots per material. Photos carry lighting: lift samples taken in shade, pull down highlights, keep albedo between about sRGB 30 and 240, and desaturate slightly if the photo is sunlit (warm light adds saturation).
2. **Build each material in layers**, base first, each later layer mixed in by a mask: tone variation, then dirt in cavities, then edge wear, then top-facing moss or dust, then streaks or decals. Put each layer where the references show it, not everywhere.
3. **Set roughness and metalness per layer.** Roughness separates materials more than color: chipped paint over steel is the same grey as the paint at a glance, but the bare metal is shiny and metallic.
4. **Add relief** with `node_bump` when the surface has it (grain, hammered metal, bark, stone pits) and bake a normal map; skip both for smooth materials.
5. **Unwrap and bake** at the size the on-screen size earns, then check the bake.

Bake previews before committing to a size: a 256 bake takes seconds and shows whether the layers read.

## Masks

All return a socket you can feed to `node_mix` as the factor, combine with `node_math`, or reshape with `node_ramp` (a ramp from (0.4, 0) to (0.5, 1) turns a soft mask into a hard-edged one, as for paint chips).

| Mask | Gives | Typical layers |
|---|---|---|
| `node_noise(mat, scale, detail, stretch, seed)` | 0-1 fractal noise in object space | Tone variation (scale 0.3-1), grain (stretched), speckle (scale 6-20), breaking up other masks |
| `node_cavity(mat, distance)` | Crevices, seams, inside corners | Dirt, grime, rust bloom, moss in cracks, darker plank gaps |
| `node_edges(mat, width)` | Edges and corners | Chipped paint, rubbed wood, bare metal, highlights in stylized looks |
| `node_facing_up(mat)` | Top faces (-1 to 1) | Moss, snow, dust, sun bleaching, bird mess |
| `node_height(mat, bottom, top)` | 0 at the bottom, 1 at the top | Damp dark base, dirt splash, faded tops, stylized gradients |
| `node_image(mat, path, scale, data)` | A tiled image, box-projected | CC0 color, roughness or height maps |

`node_edges` and `node_cavity` are Cycles nodes: they appear in the bake and in Cycles renders, not in EEVEE previews of the unbaked material. Multiply `node_edges` by noise to break it up; raw edge masks look like an outline. Combine with `MULTIPLY` (both must be true), `MAXIMUM` (either), `SUBTRACT` (one but not the other).

## Material recipes

Starting points to adapt, not to paste unchanged: take the colors from the references. Each function returns a material to pass to `mesh_object`.

```python
def weathered_wood(name, along=(1.0, 1.0, 0.1), base=(128, 88, 54), seed=0):
    """Planks, beams, crates, barrels. `along` stretches the grain along the plank."""
    mat = cl.material(name, base, roughness=0.8)
    grain = cl.node_noise(mat, scale=3.0, detail=8.0, stretch=along, seed=seed)
    color = cl.node_ramp(mat, grain, [(0.25, (96, 64, 38)), (0.75, (152, 108, 68))])
    faded = cl.node_ramp(mat, cl.node_noise(mat, scale=0.4, detail=2.0, seed=seed + 1), [(0.5, 0.0), (0.8, 0.6)])
    color = cl.node_mix(mat, faded, color, (150, 138, 118))                 # sun-bleached patches
    rubbed = cl.node_math(mat, "MULTIPLY", cl.node_edges(mat, 0.03), 0.6)
    color = cl.node_mix(mat, rubbed, color, (184, 148, 104))                # worn paler on edges
    color = cl.node_mix(mat, cl.node_cavity(mat, 0.3), color, (52, 38, 26))  # grime in seams
    cl.wire(mat, "Base Color", color)
    cl.node_bump(mat, grain, strength=0.3)
    return mat


def painted_metal(name, paint=(150, 42, 36), seed=0):
    """Machines, vehicles, lockers, signs: paint chipped to bare steel on edges."""
    mat = cl.material(name, paint, roughness=0.5)
    chips = cl.node_math(mat, "MULTIPLY", cl.node_edges(mat, 0.04),
                         cl.node_noise(mat, scale=6.0, detail=4.0, seed=seed))
    chips = cl.node_ramp(mat, chips, [(0.35, 0.0), (0.45, 1.0)])           # hard-edged chips
    color = cl.node_mix(mat, chips, paint, (150, 150, 148))
    color = cl.node_mix(mat, cl.node_cavity(mat, 0.25), color, (46, 40, 34))
    cl.wire(mat, "Base Color", color)
    cl.wire(mat, "Metallic", chips)
    cl.wire(mat, "Roughness", cl.node_ramp(mat, chips, [(0.0, 0.5), (1.0, 0.28)]))
    return mat


def rusty_metal(name, steel=(118, 120, 124), seed=0):
    """Old iron and steel: rust blooms in cavities and patches, streaks downward."""
    mat = cl.material(name, steel, roughness=0.4, metallic=1.0)
    patches = cl.node_noise(mat, scale=1.5, detail=6.0, seed=seed)
    streaks = cl.node_noise(mat, scale=4.0, detail=3.0, stretch=(1.0, 1.0, 0.08), seed=seed + 1)
    amount = cl.node_math(mat, "ADD", cl.node_math(mat, "MULTIPLY", patches, 0.6),
                          cl.node_math(mat, "MULTIPLY", cl.node_cavity(mat, 0.4), 0.7))
    amount = cl.node_math(mat, "ADD", amount, cl.node_math(mat, "MULTIPLY", streaks, 0.25))
    rust = cl.node_ramp(mat, amount, [(0.5, 0.0), (0.62, 1.0)])
    rust_color = cl.node_ramp(mat, patches, [(0.3, (92, 46, 24)), (0.7, (150, 82, 40))])
    cl.wire(mat, "Base Color", cl.node_mix(mat, rust, steel, rust_color))
    cl.wire(mat, "Metallic", cl.node_ramp(mat, rust, [(0.0, 1.0), (1.0, 0.0)]))
    cl.wire(mat, "Roughness", cl.node_ramp(mat, rust, [(0.0, 0.4), (1.0, 0.9)]))
    cl.node_bump(mat, cl.node_math(mat, "MULTIPLY", rust, patches), strength=0.3)
    return mat


def stone(name, base=(128, 124, 116), seed=0):
    """Rock, concrete, plaster, cut stone: tone blotches, speckle, dark cracks.
    Add moss on top with node_facing_up (scripts/example_rock.py)."""
    mat = cl.material(name, base, roughness=0.9)
    tone = cl.node_noise(mat, scale=0.6, detail=3.0, seed=seed)
    color = cl.node_ramp(mat, tone, [(0.3, (100, 96, 90)), (0.7, (150, 146, 138))])
    speckle = cl.node_ramp(mat, cl.node_noise(mat, scale=14.0, detail=2.0, seed=seed + 1), [(0.6, 0.0), (0.7, 0.35)])
    color = cl.node_mix(mat, speckle, color, (70, 68, 64))
    color = cl.node_mix(mat, cl.node_cavity(mat, 0.5), color, (54, 50, 46))
    color = cl.node_mix(mat, cl.node_ramp(mat, cl.node_height(mat, 0.0, 0.8), [(0.0, 0.5), (1.0, 0.0)]), color, (78, 72, 62))  # damp base
    cl.wire(mat, "Base Color", color)
    cl.node_bump(mat, cl.node_noise(mat, scale=5.0, detail=8.0, seed=seed + 2), strength=0.35)
    return mat


def bark(name, base=(92, 70, 52), seed=0):
    """Trunks, branches, logs: deep ridges along the trunk (Z)."""
    mat = cl.material(name, base, roughness=0.92)
    ridges = cl.node_noise(mat, scale=4.0, detail=6.0, roughness=0.6, stretch=(1.0, 1.0, 0.15), seed=seed)
    cl.wire(mat, "Base Color", cl.node_ramp(mat, ridges, [(0.35, (48, 38, 30)), (0.6, (112, 90, 68))]))
    cl.node_bump(mat, ridges, strength=0.6)
    return mat


def plastic(name, color=(220, 190, 40), seed=0):
    """Moulded plastic: flat color, mid roughness, scuffed duller on edges."""
    mat = cl.material(name, color, roughness=0.4)
    scuff = cl.node_math(mat, "MULTIPLY", cl.node_edges(mat, 0.03), cl.node_noise(mat, scale=8.0, seed=seed))
    cl.wire(mat, "Base Color", cl.node_mix(mat, cl.node_math(mat, "MULTIPLY", scuff, 0.4), color, (235, 230, 220)))
    cl.wire(mat, "Roughness", cl.node_ramp(mat, scuff, [(0.0, 0.4), (1.0, 0.75)]))
    return mat


def fabric(name, color=(70, 82, 120), seed=0):
    """Cloth, canvas, sacks, upholstery; for leather use roughness about 0.55."""
    mat = cl.material(name, color, roughness=0.88)
    weave = cl.node_noise(mat, scale=30.0, detail=2.0, seed=seed)
    tone = cl.node_noise(mat, scale=0.8, detail=2.0, seed=seed + 1)
    cl.wire(mat, "Base Color", cl.node_mix(mat, cl.node_math(mat, "MULTIPLY", tone, 0.3), color, (40, 40, 44)))
    cl.node_bump(mat, weave, strength=0.15)
    return mat
```

## CC0 texture sets

Scanned or authored texture sets (Poly Haven, ambientCG and similar CC0 libraries) give realistic surfaces fast. Downloading is the user's call: show them the set's page and size, and ask first. Keep the files in `art/<name>/source/` (not `assets/`) with the source and license in `refs.md`.

```python
color = cl.node_image(mat, ART / "source/planks_diff_1k.jpg", scale=0.5)            # repeats per stud
rough = cl.node_image(mat, ART / "source/planks_rough_1k.jpg", scale=0.5, data=True)
height = cl.node_image(mat, ART / "source/planks_disp_1k.png", scale=0.5, data=True)
cl.wire(mat, "Base Color", cl.node_mix(mat, cl.node_cavity(mat, 0.3), color, (40, 30, 22)))
cl.wire(mat, "Roughness", rough)
cl.node_bump(mat, height, strength=0.4)
```

`node_image` box-projects in object space, so no UVs are needed and the result bakes into the model's own atlas: the CC0 files are never uploaded, only the baked maps. Use the set's height (displacement) map through `node_bump` rather than its normal map, because a tangent-space normal map is only valid on the UVs it was made for. Pick a 1K or 2K source; larger only slows the bake. Match the scale to the real size of the surface (planks a few studs long, bricks about 1 x 0.5 studs).

## Stylized looks

Most Roblox games are stylized. The references show *what*; the game's style decides *how*.

- **Flat low-poly**: vertex colors, 3-6 colors per object, no texture. Shape and color blocks carry everything; a darker band at the base and a lighter top face are enough shading. Use more faces (not more colors) where a color border is needed.
- **Stylized painted**: color atlas only (no roughness, metallic or normal maps), `ao=0.5-0.6` in the bake, a soft top-to-bottom gradient (`node_height` or `node_facing_up` into `node_mix`), edges picked out lighter (`node_edges` without noise), large soft noise only. Saturated but not neon; colors from the game's palette.
- **Realistic PBR**: all four maps, `ao=0` (Roblox lighting does it), sampled colors, full layer stack.

Simplify references toward the style: a photo of a rusty barrel becomes, in a painted style, a red barrel with lighter edges, a few large rust patches and dark hoops, not every speck of rust.

## Atlas layout, texel density and kits

`unwrap_atlas(objects, margin=0.02, angle=66)` gives every object a UV map and packs all islands of all objects into one 0-1 square, so a multi-part model still needs a single texture set. It is automatic (Smart UV Project): good for hard-surface and chunky stylized shapes, wasteful for organic ones (many small islands). For a part that needs hand-placed islands, mark seams (`edge.seam = True` in bmesh) and run `bpy.ops.uv.unwrap` on it, then `bpy.ops.uv.pack_islands` over everything. Unwrap after `decimate`, never before.

Texture size follows on-screen size, not ambition. Roblox's own guide: 256 for an object about 5 studs across, 512 for 10, 1024 for 20. A fighter that fills a third of the screen earns 1024; a pickup earns 256. Sizes must be powers of two.

**Kits**: pieces that always appear together (a market stall's parts, a set of wall segments, crates of three sizes) can go in one FBX as separate meshes sharing one atlas: one bake, one set of maps uploaded, each piece still its own MeshPart for placement. Keep a kit small enough that each piece's share of the atlas still meets its texel density.

## Baking

`bake_atlas(objects, name, out_dir, size, maps, ao, high, cage, samples, margin)` bakes with Cycles on the CPU and then replaces the objects' materials with one material named `name` wired to the baked images.

| Map | Source | Notes |
|---|---|---|
| `color` | Principled Base Color, including any node tree feeding it | Baked through an Emission shader, so metals keep their color (a diffuse bake turns them black) |
| `roughness`, `metallic` | The Principled inputs | Grayscale, non-color data |
| `normal` | Bump/normal nodes in the material, or `high=` meshes | Tangent space, OpenGL (+Y) convention, which is what Roblox expects |

- `ao` (0-1) multiplies baked ambient occlusion into the color map. Flat palette and stylized models read much better with 0.4-0.6; leave it at 0 for PBR-realistic assets, where Roblox lighting does the work.
- A normal map is only worth its memory when there is detail to capture. Either give the materials bump (`node_bump`), or build a detailed version of the model and pass it as `high=[...]`: each low-poly object then catches rays from the high-poly meshes within `cage` studs. Keep high and low overlapping in place.
- Use object-space patterns (`node_noise`, `node_image`) so textures do not depend on the UV layout.
- Bakes are deterministic on one machine, which is what lets `export_model` detect an unchanged model. Changing `samples` or `size` changes the texture and therefore the upload.

## Checking the bake

Read the baked color PNG every time:

- Large black areas: wasted space. Delete hidden faces, raise `angle`, or lower `size`.
- Islands of very different detail density: a part is stretched or squashed; check it in a close render.
- Hard color steps at island borders in the render (seams): raise `margin`, or mark seams where they will not be seen (underneath, behind, along hard edges).
- Layers that disappeared (no edge wear, no grime): the mask is too weak at this size, or a Cycles-only node was judged from an EEVEE preview before baking.

## Vertex colors instead

`vertex_colors(objects)` writes each face's material color into a `Color` attribute and the FBX exporter stores it (`colors_type="SRGB"`). In Roblox the mesh shows those colors multiplied by `MeshPart.Color`, so game code should set the part color to white, or use it deliberately as a tint (team colors, hit flashes, VFX). Hard color borders need an edge between the faces; gradients need vertices where the color changes. Node-based materials are not captured: only each material's flat Base Color.

## Not handled by the helper

Transparency (alpha in the color map plus `AlphaMode`), emissive masks, and tiling textures for very large surfaces (unwrap by hand at a fixed texel density, or leave big flat areas to Roblox Parts, Terrain and their materials and MaterialVariants).
