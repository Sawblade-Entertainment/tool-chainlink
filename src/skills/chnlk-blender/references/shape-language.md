# Shape language: natural and manufactured

How to build objects that read as grown or as made, inside a Roblox budget. The snippets use `clmodel` (`cl`) and `bmesh` in model space (studs, Z up, front faces -Y) and were run in Blender 5.3.

## Contents

- Construction logic first
- Manufactured objects
- Natural objects
- Hybrids
- Common objects

## Construction logic first

Before the first vertex, say in one line how the thing came to exist, and put it in the brief. "Oak staves bent and held by two iron hoops, lid set into a groove." "Granite boulder, split along two faces, the rest rounded by weather, half sunk in soil." That line decides the primitives, where edges are sharp or soft, where it wears, and what the texture shows. Most models that look wrong ignore it: a barrel with no hoops, a rock with no fracture faces, a sword with no guard.

Work from big to small. The **primary form** (the overall mass and outline) carries recognition and gets most of the triangles. **Secondary forms** (handles, hoops, branches, lumps) get geometry when they change the silhouette or are seen up close. **Tertiary detail** (grain, rivets, cracks, scratches, bark) goes in the texture.

## Manufactured objects

**Build to numbers.** Turn the brief's ratios into dimensions in studs and keep them as named constants at the top of the generator, so "make the handle longer" is one edit. Repeated features (planks, bolts, rungs, slats) are computed from a count and a spacing, never placed by eye.

**Primitives** (all in `clmodel`, each returns its faces and takes a material index):

```python
cl.box(bm, center, size, mat, bevel=0.03)          # planks, panels, frames, bricks
cl.lathe(bm, [(r0, z0), (r1, z1), ...], 16, mat)   # turned: barrels, bottles, posts, wheels
cl.tube(bm, points, radii, 8, mat)                 # pipes, rails, handles, cables
```

A flat outline given thickness (blades, axe heads, signs, brackets): draw it in the XZ plane, front facing -Y, and extrude.

```python
T = 0.08                                              # thickness in studs
half = [(0, 0), (0.18, 0), (0.18, 2.6), (0.06, 3.0), (0, 3.1)]
outline = half + [(-x, z) for x, z in reversed(half[1:-1])]   # mirror the half outline
face = bm.faces.new([bm.verts.new((x, -T / 2, z)) for x, z in outline])
ext = bmesh.ops.extrude_face_region(bm, geom=[face])
bmesh.ops.translate(bm, vec=(0, T, 0),
                    verts=[g for g in ext["geom"] if isinstance(g, bmesh.types.BMVert)])
```

Recessed panels and doors: inset a face, then push it in (`depth` negative is inward).

```python
faces = cl.box(bm, (0, 0, 1), (1.2, 0.4, 2), mat)
bm.normal_update()
front = [f for f in faces if f.normal.y < -0.9]
bmesh.ops.inset_region(bm, faces=front, thickness=0.12, depth=-0.05)
```

Symmetric parts: build one side, then `bmesh.ops.mirror(bm, geom=verts + edges + faces, axis="X", merge_dist=0.0)` mirrors across the origin's X plane (pass `merge_dist` > 0 to weld a half that touches the plane).

**Bevel every edge a player sees up close.** A real edge is never mathematically sharp; a 1-segment bevel at 2-5% of the part's smallest dimension catches a highlight, and without it a model reads as CG. `cl.box(..., bevel=...)` or `bmesh.ops.bevel(bm, geom=edges, offset=..., segments=1, affect="EDGES")`. Two segments for big rounded corners (a moulded plastic case); skip bevels on edges nobody sees.

**Shading.** Smooth shading plus `cl.sharpen(bm, 30)` before `mesh_object` keeps flat panels flat, curved surfaces smooth and bevels soft. Pure box assemblies can use `smooth=False`. Dark smears across a flat face mean a long thin n-gon or a missing sharp edge: sharpen, or split the face.

**Thickness.** Sheet metal, cloth and paper are far thinner than a stud. At Roblox viewing distances anything under about 0.05 studs flickers or vanishes; model it thicker than real, or as a single sided plane only if both sides are never seen (back faces are culled).

**Joins sell it.** Show how parts connect: hoops over staves, bolts at a bracket's corners, a weld bead, hinge knuckles, nails in a plank's ends, a lashing on a handle. Big ones are geometry; small ones are texture (a dark ring with a light highlight reads as a bolt head at 512 px).

**Where it wears.** Edges and corners that get knocked (paint chipped to bare metal, wood rubbed paler), surfaces hands touch (grips, handles, rails polished), crevices and seams (grime, rust bloom), the bottom (dirt splash), below fixings (rust streaks running down). `references/texturing.md` has the masks.

**It looks wrong when**: edges are razor sharp or blobby; repeated parts are unevenly spaced; something that should be straight wobbles; the object has no visible way it was put together; it is perfectly clean in a game where everything else is worn.

## Natural objects

**No exact symmetry, no regular repetition, irregular at several scales.** Every noise or offset is seeded, so rebuilds produce the same mesh (and the same asset ID).

**Decimate before the crisp details.** `decimate()` collapses whatever costs least to remove, which includes small deliberate shapes: an inset rim, a raised lip around a cut, a groove. Build those after decimating, or keep them with `decimate(obj, tris, protect=lambda co: ...)` (True for vertices to keep; all the reduction then comes from the rest). Deleting buried faces leaves an open shell, which is fine: `mesh_object` only re-orients closed shells, and the previews cull back faces, so a flipped open surface shows up as a hole there.

**Rocks** (`scripts/example_rock.py`): dense icosphere, scaled out of round (wider than tall: rocks settle), `cl.organic()` twice (large amount at a large scale for the silhouette, small at a small scale for the surface), a few flat fracture planes (clamp vertices past a plane onto it), sink it into the ground and delete the buried faces, then `cl.decimate(obj, budget)`. Variants:

- Slab or ledge: scale Z down hard, more fracture planes, horizontal strata in the texture (`node_noise` stretched along X and Y: `stretch=(0.1, 0.1, 1)`).
- Pebbles and rubble: icosphere subdivisions 1-2, `organic` once, no decimate; 20-80 triangles each.
- Cliffs: several rock meshes overlapping, not one giant displaced mesh; each stays within budget and streams separately.
- Freshly broken rock has sharp edges and flat faces; weathered rock is rounded on exposed edges and darker and mossier low down and in cracks.

**Trees and branches**: `cl.tube` with radii that taper (each segment 0.8-0.9 of the last), a flared base (first one or two radii 1.3-1.6x the trunk), and a slight curve in the path, never a straight cylinder. Branches start inside the trunk (no cap at the start), leave at 30-60 degrees, and are at most about 0.6 of their parent's radius. Six to eight sides for trunks, four to five for thin branches.

Canopies in a stylized game: three to seven clumps of displaced low icospheres (subdivisions 2, `organic`), overlapping, flattened a little at the bottom, varied in size (one big, two or three medium, a few small). Realistic leaf cards need alpha cut-out textures, which `bake_atlas` does not produce (it writes opaque maps); build cards by hand with a leaf texture and `SurfaceAppearance.AlphaMode = Transparency` set in Studio, and check them there.

**Logs and stumps**: `cl.lathe` or `cl.tube` with a little `organic` (bark is never round), end caps with ring texture (a Wave texture set to Rings, or rings in a `node_ramp`), root flare on stumps.

**Ground**: Roblox Terrain usually beats meshes for walkable ground and grass; use meshes for rocks, cliffs, roots, logs and other features that sit on it.

**Variety without more models**: one rock or tree mesh, placed in game with random rotation about Z, scale (0.8-1.25) and a slight `Color` tint (vertex-color models) or `SurfaceAppearance.Color` (textured), reads as many. Two or three variants of a mesh beat ten.

**It looks wrong when**: it is symmetric; noise is the same size everywhere; every lump is the same size; a rock floats on the ground instead of sinking into it; a tree is a straight cylinder with a sphere on top; branches end in flat caps you can see.

## Hybrids

Natural materials in manufactured forms (crates, barrels, log cabins, stone walls, leather goods): build the form precisely with bevels and exact repeats, texture the material naturally, and orient the texture with the form. Wood grain runs along each plank, so planks in different directions use different materials (`scripts/example_crate.py`: `wood_side` with `stretch=(1, 1, 0.1)`, `wood_top` with `(1, 0.1, 1)`). Stone blocks in a wall are cut (flat faces, chipped edges) but each block varies slightly in size and color. Hand-made things (a rough wooden club, a clay pot) sit between the two: near-symmetric, slightly irregular.

## Common objects

Starting points. The references and the brief override them.

| Object | Class | Defining features to get right | Build | Triangles |
|---|---|---|---|---|
| Wooden barrel | Hybrid | Bulge (widest at mid-height), 2-4 hoops, stave seams, inset lid | `lathe` 12-16 sides, hoop rings as separate lathes | 300-700 |
| Steel drum | Manufactured | Straight sides, two rolling ridges, rolled rim, bung on the lid | `lathe` 16 sides | 300-600 |
| Crate | Hybrid | Plank pattern, frame or battens, nail heads, gaps | `box` with bevels | 300-1,500 |
| Sword | Manufactured | Blade profile, fuller, guard, wrapped grip, pommel; origin in the grip | extruded outline + `lathe` grip and pommel | 300-1,000 |
| Lamp post | Manufactured | Flared base, tapering shaft, arm, lamp head | `lathe` + `tube` | 400-1,200 |
| Fence segment | Manufactured or hybrid | Post spacing, rails, caps | `box`; repeat segments in game | 100-300 |
| Door | Manufactured | Frame, inset panels, handle, hinges | `box` + `inset_region` | 200-800 |
| Boulder | Natural | Mass, fracture faces, sunk base, moss on top | `example_rock.py` | 300-1,000 |
| Stylized tree | Natural | Trunk flare and taper, branch angles, clumped canopy | `tube` + displaced icospheres | 400-1,500 |
| Stump or log | Natural | Rings, bark ridges, root flare | `lathe`/`tube` + `organic` | 200-600 |
