---
name: chnlk-blender
description: Model 3D assets in Blender (Blender MCP or headless) for Roblox games built with ChainLink - props, weapons, characters, buildings, rocks, trees. Works from 2-3 reference images, keeps triangles and textures in budget, shapes natural vs manufactured objects, textures and bakes, exports FBX to assets/ and reviews the result against the references. Use whenever the user wants to make, change, texture or re-export a 3D model or mesh for a Roblox game, even if they only say "make a barrel".
---

# ChainLink Blender modeling

Build 3D models for a ChainLink Roblox project in Blender. A finished model does three things: it reads as what the user asked for, checked against their reference images; it fits the game's performance budget; and it arrives in Roblox at the right size, facing and pivot, with its textures.

The usual ways this goes wrong, and what this skill does about each:

- **Modeling a generic idea of the object** instead of the one the user has in mind. Collect references and write a brief before building (§1, §2).
- **Detail in the wrong place**: hundreds of triangles on rivets nobody sees, while the silhouette is a hexagon. Spend triangles on the outline, put interior detail in textures (§3).
- **Natural things that look machined** (perfect symmetry, even noise) and **manufactured things that look melted** (no bevels, wobbly lines) (§7).
- **Flat, single-color materials** where the reference shows wear, dirt and variation (§8).
- **Grading your own work generously.** Review against the references with a fixed rubric, looking for differences (§9).

```
art/<name>/refs/ + brief.md         what it should look like (references, measured brief)
tools/<name>_model.py               generator script: the source of truth
  -> art/<name>/<Name>.blend, previews, textures, compare.png, review.md
  -> assets/<category>/<Name>.fbx -> chainlink assets -> asset "<category>/<Name>.fbx"
```

The generator script is the source of truth; the `.blend`, textures and FBX are regenerated outputs. A script can be diffed, reviewed and rerun, and a tweak ("make the handle longer") is a one-line change instead of a manual sculpt. Edit a `.blend` by hand only when the user's model was made by hand (then inspect before changing anything and keep their structure).

Pair this with `chnlk` (CLI, `asset` macro, project layout) and `chnlk-performance` (game-wide budgets). Models and rigs only: animation belongs to `chnlk-animation`.

## Workflow

1. Read what the project has: `tools/*_model.py` (copy its conventions), `art/`, `assets/`, design docs, and the game data that fixes sizes (character height, collision boxes). The model matches the game, not the other way round. If `tools/clmodel.py` is missing, copy `scripts/clmodel.py` from this skill there so the project builds without the skill.
2. References (§1), then the brief and budget (§2, §3). Confirm the brief with the user.
3. Blockout: shapes and proportions only, grey. Compare against the references (§9) before adding detail.
4. Detail and texture (§7, §8).
5. Review against the references and iterate (§9).
6. Export, upload after asking, check in Studio (§11). Report (§12).

A change to an existing model skips to editing its generator, then re-runs the review against the references already in `art/<name>/refs/`.

## 1. Reference images

Ask for 2-3 reference images before modeling. "A barrel" has hundreds of valid shapes; the references pin down the one the user means and give you something objective to check the result against. In one message, ask for:

- 2-3 images of the subject, ideally from different angles (front or side, plus a three-quarter view), and a close-up if the surface matters. Photos, concept art, or a screenshot of the look they want all work.
- What matters most ("the lid shape", "the rust") and anything to ignore (the background, a sticker).
- Whether to match the reference closely or translate it into the game's art style.

Save them as `art/<name>/refs/ref1.jpg`, `ref2.png`, ... and write `art/<name>/refs/refs.md`: per image, its source (the user, or URL and license), the view it shows, and what it is for. Images pasted into the chat are visible to you but not to scripts: ask the user to save them there or give file paths. Convert HEIC first (`sips -s format png in.heic --out ref1.png` on macOS). References are for looking at; never put them in `assets/` or upload them.

**No references.** Offer to find some. Search for 2-3 images from sources that allow reuse (Wikimedia Commons, Poly Haven, Unsplash, Pexels, museum open-access collections), show the user the links and what each one shows, and download only the ones they pick. Record source and license in `refs.md`. If they would rather skip references, write the brief from their description and confirm it; the review then checks the model against the brief, and the final report says there were no references.

**Nobody to ask** (an unattended run): write the questions you would have asked and your assumptions at the top of `brief.md`, and carry on.

## 2. The brief

Read every reference image before building, and write `art/<name>/brief.md` (template in `references/review.md`). It is the spec the review checks against:

- **Purpose**: what it is in the game, how close the camera gets, whether it moves, breaks or is held.
- **Class**: natural, manufactured or hybrid (§7), and how it was made or grew.
- **Defining features**: the 3-6 things that make it read as *this* object, ranked. A barrel's might be: bulge profile, two dark hoops near each end, plank seams, lighter worn rims.
- **Proportions**: ratios measured from the references (height : width : depth, hoop positions as fractions of height), and the size in studs.
- **Materials and colors**: per material, colors sampled from the references with `cl.sample_colors`, plus roughness and metalness.
- **Surface story**: wear, dirt, moss, rust, damage, and where each sits.
- **Simplified for budget**: what you will leave out or carry in the texture instead of geometry.
- **Style**: the game's art style (look at existing assets and screenshots: flat low-poly, stylized painted, realistic PBR) and how the references translate into it.
- **Budget**: triangles, texture route and size, number of parts (§3).

Show the user a short summary (defining features, size, budget, style) and get a yes. A misread caught here costs a sentence; caught after texturing it costs the model.

**Scale.** Size things against the game's characters, not real-world meters: measure a character or an existing asset in the project. A default R15 avatar is about 5 studs tall, so for a game without a reference, a real 1.8 m person maps to about 5 studs (roughly 2.8 studs per meter). Things players walk through, stand on or pick up often need to be a bit bigger than real for gameplay; follow the game's existing assets.

## 3. Budget

Starting points; the project's docs and target devices win.

| Type | Triangles | Texture | Notes |
|---|---|---|---|
| Small prop / pickup (under 3 studs) | 100-600 | 256, or vertex colors | Silhouette first; details are texture |
| Prop / weapon | 300-1,500 | 256-512 | Origin in the grip or at the base; one mesh unless parts move |
| Large prop / vehicle part | 1,000-4,000 | 512-1024 | Split only where parts move or recolor |
| Character (about 5-6 studs) | 3k-8k total, under 2k per part | 1024 | Exaggerate hands, feet and head for small on-screen sizes |
| Rock / tree / foliage clump | 200-1,500 | 256-512 | Many copies: keep it low, vary in game (rotate, scale, tint) |
| Building / stage piece | up to 10k per mesh | 1024 or a shared kit atlas | Align to the sim's collision; split big scenery so it can stream; keep gameplay collision in simple Parts |
| VFX mesh | 50-500 | none or small grayscale | White/gray vertex colors so code tints via `Color`; unit size so code scales it |

Roblox hard limits: 20,000 triangles per mesh, 4 bone influences per vertex; textures up to 1024 are safe.

How to stay accurate inside the budget:

- **Spend triangles on the silhouette.** Edges seen against the background need enough segments to read round; detail inside the outline (planks, rivets, bark, panel lines) goes in the color and normal maps. A cylinder seen close up needs 12-16 sides, a small or distant one 6-8.
- **Delete faces that are never seen**: buried bottoms, insides, backs against walls.
- **Reuse meshes.** Copies of one mesh share one asset and render cheaply; five variations of a barrel are one mesh plus rotation, scale and `Color` tint in game, not five models.
- **One mesh unless there is a reason** (it moves, it needs its own color, it needs separate collision). Every MeshPart costs a draw call and a physics part.
- **Texture size follows on-screen size** (§8), and four PBR maps are four textures. Vertex colors cost no texture memory.
- **The brief's budget is a cap.** When a review round wants more triangles, take them from somewhere less visible or ask the user; don't quietly raise the total.
- Leave distance LOD to Roblox (`MeshPart.RenderFidelity = Automatic`) and collision shape to game code (`CollisionFidelity` Box or Hull for props).

## 4. Conventions

Everything here was measured on real uploads (Blender 5.3, `chainlink assets`, Nov 2026).

| In Blender | In Roblox |
|---|---|
| 1 unit | 1 stud (FBX exported with `global_scale=0.01`; the default export arrives 100x too big) |
| +Z up, front faces -Y, character's left is +X | +Y up, front faces -Z (`LookVector`), left is -X |
| Object name | `MeshPart.Name`, which game code looks up: PascalCase, no `.001` |
| Object origin | `MeshPart.PivotOffset` (the part's `Position` is its bounding-box centre) |
| Root empty with child meshes | `Model` (file name) > `Model` (empty's name) > MeshParts |
| Meshes with no root | `Model` (file name) > MeshParts |
| Baked Principled textures embedded in the FBX | `SurfaceAppearance` under the MeshPart (color, normal, roughness, metalness) |
| `Color` color attribute, no texture | Vertex colors on the mesh, multiplied by `MeshPart.Color` |
| Sharp edges (`edge.smooth = False`) | Hard shading edges (they survive the FBX export) |
| Armature + weights | One MeshPart with a `Bone` tree, `AnimationController` and `InitialPoses` |

Put the ground at Z = 0 and each origin where the part should rotate or attach: between the feet for a character, on the joint for a limb, in the grip for a weapon, at the emission point for VFX. Keep rotation 0 and scale 1 on every object (bake transforms into the mesh). Parts arrive unanchored, collidable and grey (`163, 162, 165`); game code sets `Anchored`, `CanCollide` and `Color` (white for true vertex colors). Back faces are culled, so flipped normals look like holes.

## 5. The generator script

One file per model, runnable headless and inside a live Blender. Build geometry with `bmesh` in model space (studs), then hand it to `clmodel`. `scripts/example_crate.py` (manufactured, PBR) and `scripts/example_rock.py` (natural, displaced and decimated, layered masks) are complete, verified generators to start from.

```python
import sys
from pathlib import Path
import bmesh
sys.path.insert(0, str(Path(__file__).resolve().parent))
import clmodel as cl

ROOT = Path(__file__).resolve().parent.parent
NAME, ART = "Crate", ROOT / "art" / "crate"

def build():
    cl.begin(ART / f"{NAME}.blend")                      # empty scene (safe in a live session)
    col = cl.collection(NAME)
    wood = cl.material("wood", (150, 100, 58), roughness=0.85)   # sRGB 0-255
    bm = bmesh.new()
    ...                                                  # build faces, set face.material_index
    part = cl.mesh_object(NAME, bm, [wood], col, origin=(0, 0, 0))
    objects = [part]
    cl.unwrap_atlas(objects)
    textures = cl.bake_atlas(objects, NAME, ART / "textures", size=512, ao=0.5)
    problems = cl.validate(objects, textured=True, tri_budget=1500)
    files = [cl.export_model(ROOT / "assets" / "props" / f"{NAME}.fbx", None, objects, textured=True)]
    renders = cl.render_previews(ART, NAME, objects)
    return cl.finish(NAME, ART / f"{NAME}.blend", objects, files=files,
                     textures=textures, renders=renders, problems=problems)

build()
```

| `clmodel` | Does |
|---|---|
| `begin(blend)` | Empties the scene. Live, it refuses to wipe a file that is not this model's own `.blend` or the default startup scene (`SceneInUse`): ask the user, then `begin(blend, force=True)` |
| `material(name, rgb, roughness, metallic)` / `principled(mat)` | Flat Principled material (sRGB 0-255) |
| `node_noise`, `node_ramp`, `node_mix`, `node_math`, `node_image` | Procedural layers: object-space noise, color ramps, blends, mask math, tiled CC0 images (box projection) |
| `node_facing_up`, `node_edges`, `node_cavity`, `node_bump`, `wire` | Masks for moss/dust (top faces), edge wear (corners), dirt (crevices); relief into the normal map; connect to the BSDF |
| `mesh_object(name, bm, mats, col, origin, parent, smooth)` | bmesh -> object with its origin at `origin` (model space); turns closed shells outward, leaves open shells as built |
| `sharpen(bm, angle)` | Manufactured shading: smooth surfaces, hard edges above `angle` degrees |
| `organic(bm, amount, scale, seed)` / `decimate(obj, tris, protect)` | Natural shaping: seeded noise displacement, then reduce to the budget (`protect` keeps chosen vertices) |
| `empty(name, col)` / `collection(name)` | Root empty for multi-part models (its name must differ from every part) |
| `vertex_colors(objects)` | Untextured route: face material colors -> `Color` attribute |
| `unwrap_atlas(objects)` / `bake_atlas(...)` | One shared UV layout and texture set (§8) |
| `armature(name, bones, col)` / `skin(obj, arm, weights)` | Skinned route (§10) |
| `validate(objects, arm, textured, tri_budget)` | List of import problems, including inside-out shells; fix them, do not ship them |
| `render_previews(dir, name, objects, views, size, transparent)` | Orthographic turnaround, or views matched to reference cameras (§9); back faces culled as in Roblox |
| `sample_colors(image, points)` / `compare_sheet(pairs, out)` | Colors from a reference; reference-beside-render sheet for the review, renders cropped to the model (§9) |
| `export_model(path, root, objects, arm, textured)` | `.fbx` (or `.glb`) with correct scale and embedded textures |
| `finish(name, blend, objects, arm, **extra)` | Saves the `.blend`, prints `CLMODEL_REPORT {json}` (size, tris, pivots, bones, exports) |

Randomness must be seeded (`organic(seed=...)`, `node_noise(seed=...)`, `random.Random(SEED)`). `export_model` skips writing when nothing it depends on changed (fingerprint stored beside the `.blend`), because Blender stamps the time into every FBX, `chainlink assets` uploads any file whose hash changed, and a changed file gets a new asset ID. An unseeded generator would re-upload on every run. For the same reason, never build geometry by looping over a Python `set` of bmesh elements: its order changes from run to run, and so would the mesh. Use lists, or `dict.fromkeys(...)` to drop duplicates in order. Commit `art/` including the `.fingerprint` files.

## 6. Running it and looking at it

**Live (Blender MCP connected).** Load the Blender tools with ToolSearch ("blender") if they aren't listed; names differ between Blender MCPs. On the Blender Lab MCP, `get_blendfile_summary_path_info` shows the connection is up and what file is open. Then run the generator in the session and read the report:

```python
# execute_blender_code
import runpy, sys
sys.modules.pop("clmodel", None)   # pick up edits to the helper
ns = runpy.run_path("/abs/path/tools/crate_model.py")
result = sys.modules["clmodel"].LAST_REPORT
```

Look with the MCP's viewport screenshot (`get_screenshot_of_area_as_image` with `VIEW_3D` on the Blender Lab MCP) or Read the preview PNGs; the user watches the same scene and can point at things. `finish` switches the viewport to Material Preview so screenshots show the textures; frame the model first (`jump_to_view3d_object_by_name`). Never call `bpy.ops.wm.read_factory_settings` or open another file in a live session: it disables the MCP add-on and drops the connection (`begin` avoids this).

**Headless (no connection).** Works without the add-on:

```bash
/Applications/Blender.app/Contents/MacOS/Blender --background --python tools/crate_model.py
```

Grep the output for `CLMODEL_REPORT` and Read the PNGs. If the live connection fails, say so once (the Blender Lab add-on comes from `https://lab.blender.org/` and its server must be started) and carry on headless.

**Other starting points.** A downloaded model (Sketchfab, Poly Haven) or an AI-generated mesh (a Blender MCP's generator, Studio's `generate_mesh`) can replace the blockout: check that the license allows use in a game and ask before downloading, keep the source file in `art/<name>/source/`, import it in the generator, then decimate to the budget, unwrap, re-bake into one atlas and review it like anything else. These are usually far too dense and have unusable UVs.

## 7. Natural and manufactured

Decide which the object is before building, because it changes how you shape, shade and texture it. Ask how it came to exist: grown and weathered, or designed, cut, cast and assembled.

| | Natural (rock, tree, root, terrain, bone, creature) | Manufactured (crate, barrel, weapon, machine, building) |
|---|---|---|
| Shape | Irregular at several scales, no exact symmetry, tapers and flares | Exact dimensions, symmetry, repetition, consistent thickness |
| Build | Dense primitive, squash, `organic()` at 2 scales, cuts, `decimate()` | Primitives at measured sizes, mirror, `bmesh.ops.bevel` on visible edges |
| Edges | Soft and rounded; flat fracture planes on rock | Chamfered, never razor sharp: a 1-segment bevel catches the light |
| Shading | Smooth; sharp only at fractures and cracks | `sharpen(bm, 30)`, or flat for boxy pieces |
| Color | Many hues within one material, gradients, noise at 2-3 scales | Flat base color per part; variation comes from wear |
| Aging | Moss and dust on top faces, dark damp base, dirt in cracks | Worn edges, grime in seams, rust streaking down, scratches where hands touch |
| Looks wrong when | Machined: perfect sphere, even noise, mirrored | Melted: no bevels, soft blobs, wobbly lines, uneven repeats |

**Hybrid** objects (crate, barrel, log cabin, stone wall) have a manufactured form in a natural material: build the form precisely, texture the material naturally, and run the grain along each plank.

Include the construction details: how parts join (nails, bolts, welds, hinges, hoops, lashings) is what sells a manufactured object, and how it grew (branches taper and thin, roots flare, rock splits along planes and rounds where exposed) is what sells a natural one. Recipes and common objects: `references/shape-language.md`.

## 8. Texturing

Pick the route from the game's style and the budget; ask if unsure.

| Route | When | How |
|---|---|---|
| Vertex colors | Flat-colored stylized models, VFX, anything tinted in code | `vertex_colors(objects)`, export with `textured=False`. No UVs, no texture memory |
| Color atlas | Painted or gradient detail, baked shading | `unwrap_atlas` + `bake_atlas(maps=("color",), ao=0.5)` |
| PBR | Realistic materials: metal, varied roughness, surface relief | `bake_atlas(maps=("color", "roughness", "metallic", "normal"))`; arrives as a `SurfaceAppearance` |

Texture work, in order:

1. **Base colors from the references.** Sample them (`sample_colors`) on evenly lit areas. Photos include lighting: lift shadowed samples, pull down highlights, and keep albedo between about sRGB 30 and 240 (nothing is pure black or white).
2. **Layer the surface story** with masks: variation noise at 2-3 scales, dirt in cavities (`node_cavity`), wear on edges (`node_edges` times noise), moss/dust/snow on top faces (`node_facing_up`), streaks running down. Each layer is a `node_mix` of a color by a mask. Match where the references show them, not everywhere.
3. **Roughness tells materials apart** more than color does: bare metal low, painted metal mid, wood, stone and fabric high, wet or polished areas lower.
4. **Relief** (grain, cracks, hammered metal) goes through `node_bump` into a baked normal map, only when there is detail to capture.
5. **Bake** at the size the on-screen size earns (256 for an object about 5 studs across, 512 for 10, 1024 for 20), then look at the baked color PNG: large black areas are wasted space.

Recipes for wood, painted and rusty metal, stone, bark, plastic and fabric, CC0 texture sets, stylized looks, shared kit atlases and Roblox `SurfaceAppearance` behavior: `references/texturing.md`. The baked maps are embedded in the FBX and uploaded with it; do not also put the PNGs in `assets/`. Never mix vertex colors with a texture (Roblox multiplies them; `bake_atlas` removes the attribute).

## 9. Review against the references

The review is how you know the model is done, and how the user sees why. Your own renders will look fine to you because you know what you meant; the comparison sheet and rubric exist to find the differences anyway.

1. **Match the cameras.** For each reference, estimate its view: azimuth (0 = front, 90 = the model's left side), elevation, and lens (phone photos about 26-35 mm, product shots 50-85 mm, concept art and orthographic drawings without a lens). Render those views:
   ```python
   views = {"ref1": {"az": 35, "el": 20, "lens": 35}, "ref2": {"az": 90, "el": 5}}
   renders = cl.render_previews(ART / "review", NAME, objects, views=views, transparent=True)
   sheet = cl.compare_sheet([(ART / "refs/ref1.jpg", renders[0]), (ART / "refs/ref2.png", renders[1])],
                            ART / "compare.png")
   ```
2. **Blockout check.** Do this first with the grey blockout: silhouette and proportions only. Fixing proportions after texturing means re-baking.
3. **Full review** after texturing: Read `compare.png`. For each row describe the reference, then the render, then list every difference you can see, before scoring anything. Sample colors at the same spots on both and compare.
4. **Score** with the rubric in `references/review.md` (silhouette and proportions, defining features, materials and color, surface story, natural/manufactured read, style fit; budget facts as pass/fail) and write `art/<name>/review.md`. Each difference is either fixed or accepted with a reason (budget, style, the user said to ignore it).
5. **Iterate**, biggest difference first: silhouette, then features, then color, then surface. Stop when every score is 4 or more and what remains is accepted, or after about three rounds; then show the user `compare.png` and the open differences and ask.
6. A second opinion is cheap if you can start a subagent: give it `compare.png` and `brief.md` (not your review) and ask it to list the differences.
7. After upload, add a Studio capture to the review (§11): Roblox lighting is not Blender's.

## 10. Rigging

| Route | When | Blender side |
|---|---|---|
| Rigid parts | Default. Chunky/stylized characters, anything animated by code-driven `Motor6D`s | Separate objects per segment under a root empty, each origin on its joint. No armature |
| Skinned | Capes, tails, hair, soft bodies, smooth elbows | One mesh + `armature()` + `skin()`; root bone at the origin, unweighted |

A character can mix both: rigid body parts plus one skinned cape. Joint placement, weights, the Luau that builds Motor6Ds from pivots and drives bones: `references/rigging.md`.

## 11. Upload and Studio check

Uploading changes the user's live Roblox inventory, so follow the `chnlk` skill's rule: dry-run, then ask.

1. `chainlink assets --dry-run` and confirm only the files you meant to change are listed.
2. Ask the user, then `chainlink assets`. The ID lands in `assets.lock.json`; commit it.
3. Check the import in the Studio the user already has open (synced by `chainlink serve`) through the Studio MCP: structure, size, pivots, textures, bones, and a capture from a reference angle for the review. Recipe and Luau: `references/studio-check.md`.
4. Wire it into the game the way the project already loads models (`asset "<category>/<Name>.fbx"` gives `rbxassetid://<id>`; the server loads it with `InsertService:LoadAsset`). Reuse the project's loader rather than writing a second one.

If loading fails with `Requester does not have permission for Asset`, the asset's owner (`[Roblox] UserId`/`GroupId` in `chain.toml`) is not the experience's owner. Inserting it once in Studio (the Studio MCP's `insert_asset`) grants that experience access; for a group game, uploading under `GroupId` avoids the problem. Tell the user which happened.

## 12. Final report

End with: what was built (size in studs, triangles per part against the budget, texture route and size, rig); the review scores, the path to `compare.png` and the differences you accepted and why; files written; upload status and asset ID; what the Studio check showed; and anything not verified.
