# Brief and review

The brief says what the model must look like; the review checks the model against it and the references. Both live in `art/<name>/` next to the generator's outputs, so the next change to the model starts from them.

## Contents

- brief.md template
- Measuring the references
- Matching the reference cameras
- The rubric
- review.md template
- A second opinion

## brief.md template

```markdown
# <Name> brief

Questions / assumptions: <only if you could not ask the user>

- Purpose: <what it is in the game; camera distance (held / close / mid / background); moves, breaks, is picked up?>
- Class: <natural | manufactured | hybrid>: <how it was made or grew, in one line>
- Style: <the game's style: flat low-poly | stylized painted | realistic PBR>; <how the references translate>
- Size: <W x D x H studs>, from <what you measured against>
- Budget: <tris> triangles, <parts> part(s), <route> at <texture size>

## Defining features (ranked)
1. <the thing that makes it read as this object first, e.g. "bulging barrel profile, widest at mid-height (1.18x the end diameter)">
2. ...

## Proportions
- <ratio>: <value> (ref1, ref2)

## Materials
| Material | Color (sampled) | Roughness | Metal | Where |
|---|---|---|---|---|
| oak staves | (128, 88, 54) ref1 @ (0.45, 0.55) | 0.8 | 0 | body |

## Surface story
- <wear / dirt / moss / rust / damage, and where: "rims worn lighter, dark grime in the plank seams, rust bloom under the hoops">

## Simplified for budget
- <what is dropped or moved into the texture, and why>
```

Keep it short: it is a checklist for the review, not an essay. The defining features carry the most weight; if you can only get three things right, they are those three.

## Measuring the references

- **Proportions.** Read each image and note where the object's extremes and key features sit as fractions of the image (x from the left, y from the top). Ratios come from those: height / width of the silhouette, a hoop at 0.18 of the height, a handle 0.6 of the blade length. Prefer the most orthographic reference (a front or side view, long lens) for ratios; perspective exaggerates whatever is nearest the camera.
- **Absolute size.** References rarely give it. Use an object of known size in the shot (a hand, a door, a person) or the real-world size of the thing (a standard oil drum is about 0.9 m tall), then convert with the game's scale (SKILL.md §2).
- **Colors.** `cl.sample_colors(path, [(x, y), ...])` averages a small patch at each point (fractions from the top-left). Sample each material in two or three evenly lit places and use the middle one. The same call on the matching render, at the spot showing the same surface, tells you how far off the model is.

Run these from a short script with Blender's Python, headless or through `execute_blender_code`:

```python
import sys; sys.path.insert(0, "/abs/path/tools")
import clmodel as cl
for s in cl.sample_colors("/abs/path/art/barrel/refs/ref1.jpg", [(0.45, 0.55), (0.52, 0.18)]):
    print(s)
```

## Matching the reference cameras

`render_previews(..., views={"ref1": {"az": .., "el": .., "lens": ..}})` puts the camera on a sphere around the model's bounds, looking at its centre:

| Setting | How to estimate it from the reference |
|---|---|
| `az` | 0 if you look straight at the front; 90 if you see the model's left side (+X in Blender); 35-45 for a typical three-quarter view; 180 for the back. Negative values go round the other way |
| `el` | 0 at the object's mid-height; 15-30 for a photo taken standing above a waist-high prop; 60+ for a top-down shot; negative from below |
| `lens` | Leave it out for orthographic drawings and concept turnarounds. Phone photos: 26-35. Product shots: 50-85. Strong converging lines mean a short lens; nearly parallel edges mean a long one |
| `size` | Match the reference's aspect, e.g. `size=(1200, 800)` for a landscape photo, so the sheet rows line up |

Framing is automatic (the bounding sphere fills the frame) and `compare_sheet` crops each render to the model, so the object's size in the render will not match the photo exactly; compare shapes and ratios, not pixel positions. Use `transparent=True` so the sheet shows the silhouette against a neutral background and the crop finds the model's edges.

For the blockout check, render the same views before texturing; grey makes silhouette problems easier to see.

## The rubric

Score each criterion 1-5 with one line of evidence from the sheet. Write the differences first, then score; the score summarises the differences, not your intent.

| Criterion | 5 | 3 | 1 |
|---|---|---|---|
| Silhouette and proportions | Outline matches every reference view; measured ratios within about 5% | Recognisably the same shape; one ratio or outline feature clearly off | A different shape or proportions |
| Defining features | Every ranked feature present and placed right | Top features present, one misplaced or missing lower down | A top-ranked feature missing |
| Materials and color | Each material reads as itself; sampled colors close in hue and value; roughness/metal right | Right materials, colors noticeably off (too saturated, too dark) or roughness flat | Wrong materials or colors |
| Surface story | Wear, dirt, moss or damage where the references show it and only there | Present but uniform, or in the wrong places | Clean where the reference is worn, or noisy where it is clean |
| Natural / manufactured read | Reads as grown or made the way the references do | Mostly right; some machined or melted areas | The opposite read (a rock that looks cast, a crate that looks melted) |
| Style fit | Sits with the game's other assets | Slightly off in detail level or palette | Clashes |

Budget facts are pass/fail, from the `CLMODEL_REPORT` and `validate`: triangles within the budget per part and total; texture size as planned; no `validate` problems; size in studs as briefed.

Done means: every criterion 4 or more, the budget passes, and each remaining difference is accepted with a reason. A 3 or lower is a fix, unless the user has accepted it.

## review.md template

```markdown
# <Name> review, round <n>

Sheet: art/<name>/compare.png (ref1 | render, ref2 | render, ...)

## Differences
- ref1: <difference> -> fixed in round <n> | accepted: <reason>
- ref2: ...

## Scores
| Criterion | Score | Evidence |
|---|---|---|
| Silhouette and proportions | 4 | height/width 1.31 vs 1.36 in ref2; bulge right |
| ... | | |

## Budget
- Triangles: <n> / <budget> (pass)
- Texture: <route>, <size> (pass)
- validate(): no problems
- Size: <W x D x H> studs (briefed <...>)

## Next
<the biggest remaining difference and the planned fix, or "done: shown to the user">
```

Keep earlier rounds in the file (newest first): they show the user what changed and stop you from undoing a fix.

## A second opinion

If you can start a subagent, give it a fresh look: the paths to `compare.png`, the reference images and `brief.md`, without your review or your intentions, and ask:

> Compare each reference (left) with the render of a 3D model beside it (right). The brief lists what matters. List every visible difference in shape, proportion, features, materials, colors and wear, most important first. Do not suggest fixes and do not say what matches.

Merge its list into your differences. Where it saw something you did not, look again at the sheet before deciding.
