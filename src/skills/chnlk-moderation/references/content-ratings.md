# Content ratings and audiences

Builds on section 6 of `SKILL.md`. Source pages: `production/promotion/content-ratings`, `production/publishing/kids-and-select`, `projects/configure-games` (strong language), `production/promotion/social-media-links`. These change often; re-check them before advising.

## Filling it in

- Creator Hub ⟩ the game ⟩ Publish settings ⟩ Content ratings. The game needs a name, description and genre first.
- Four parts: app type (choose Game; social or communication apps aren't supported), IARC questions, Roblox questions, preview.
- Answer for the most extreme content a player can meet, as often as it can happen. Only your content counts, not avatar items players bring.
- Resubmit whenever an update changes an answer. Inaccurate answers get ratings replaced or removed, the game restricted, and repeat cases the account moderated. Appeals: Creator Hub ⟩ the game ⟩ Safety ⟩ Issues & appeals.
- An unrated game is restricted for all players.
- Every game answers yes to blocking, reporting and chat moderation (Roblox provides them), and yes to "interactions limited to invited friends" when it has private servers.

## Maturity ratings and who can play

| Roblox rating | Audience |
|---|---|
| Minimal, Mild | Roblox Kids (5–8), Roblox Select (9–15), Roblox (16+) |
| Moderate | Roblox Select (9–15) and Roblox (16+) |
| Content May Vary (answered "no restricted content" to the first question only) | Age-checked 16+ |
| Restricted | ID-verified 18+ |

Reaching Kids and Select (under 16) also needs: an age-checked, verified creator (face estimation under 18, government ID 18+) with 2-Step Verification; a one-time refundable fee or a Roblox Plus/Premium subscription held 2 months; a full questionnaire; and an evaluation (a 16+ trial until 100 unique plays by highly engaged age-checked players within 60 days, or a refundable 50,000 Robux expedited review). Kids and Select games need accepted IARC ratings by January 26, 2027 to stay in the Australian catalog.

## Features in code that set a floor

| Feature | Questionnaire | Effect |
|---|---|---|
| Freehand drawing, painting, spray paint, pixel canvases or grids others see, even per-round | Free-form user creation | 16+ only. Building from your 3D assets, outfits, or anything moderated by Roblox before it replicates doesn't count |
| Players share gameplay media (captures, posts) others see, with in-game tools | Media sharing | 16+ only; must respect `IsContentSharingAllowed` |
| Viewing screenshots or recordings captured in other games (`CaptureService`), or game recommendations (`RecommendationService`) | Cross-experience content | 13+ |
| Main activity is talking (hangout, vibe game, sad room) | Social hangout | 16+; 18+ ID-verified if it has private spaces (bedrooms, bathroom stalls, small tents) |
| Players interact with a generative AI model | AI interaction | Disclosed; cross-session memory or endless companion chat makes it 18+ ID-verified |
| Paid random items or boosts to them | IARC digital purchases with random items | Disclosed; odds shown; `ArePaidRandomItemsRestricted` respected |
| Feeds that load as you scroll, or media that autoplays endlessly | Continuous feed and autoplay | Disclosed; check `IsEndlessContentLoadAllowed` / `IsEndlessContentAutoplayAllowed` |
| Primary theme is a polarizing social, political or religious issue | Sensitive issues | 16+, not recommended unless age-verified |
| Player-to-player text, voice, emotes or shared content | Communication (miscellaneous) | Disclosed; nearly every game says yes |

Prohibited regardless of rating, so they block submitting the questionnaire: real-world dating, nudity or sexual content, real graphic violence, extremist symbols or propaganda, detailed techniques for crimes, cash-convertible rewards and NFTs.

## Language

- Mild language ("damn", "heck") and strong language in your own content are questionnaire answers; strong language is allowed only with a Restricted rating.
- With a Restricted rating, Creator Hub ⟩ Audience ⟩ Communication Settings ⟩ Allow Strong Language relaxes the chat filter between players and tags the game page.
- Assets (images, audio, meshes, names) and game metadata (title, description, thumbnails) may never contain strong language, whatever the rating.

## Links and metadata

- Social links (up to three: Facebook, Twitter, YouTube, Twitch, Discord, Guilded, a Roblox community) go on the game page only, set by a creator age-verified 16+, and are shown only to age-checked 16+ users.
- Inside the game, refer to them as "Links on our game page". No URLs, handles, invite codes or emails, in UI, signs, assets or NPC dialogue.
- A title or description that mentions hanging out classifies the game as a social hangout.
