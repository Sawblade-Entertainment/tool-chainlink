# ChainLink x VS Code: Video Script

Target length: about 60-90 seconds. Lines in **bold** are your required lines, word for word.
`[brackets]` are on-screen / B-roll notes. `[CONFIRM]` marks anything the repo doesn't spell out, so check it against the extension before recording.

---

## HOOK

**I JUST GOT DIVORCED, Here's what you need to know!**

[Hard cut. Beat of silence. Then deadpan:]

...from my old Roblox workflow. Let's get into it.
*(optional payoff line, cut it if you want the hook to stand alone)*

---

## THE NEWS

**ChainLink just received a VS Code extension!**

[Screen: the VS Code Marketplace / Open VSX page for `sawblade-entertainment.chainlink-vscode`, then the "Install" button]

**Now ChainLink is right in your editor.**

[Screen: VS Code open on a ChainLink project, `chain.toml` in the sidebar next to `client/`, `server/`, `shared/`]

---

## WHAT YOU CAN DO

**Here's what you can do:**

1. **It sets ChainLink up for you.**
   Install the extension and it installs ChainLink itself. No hunting for binaries, no PATH fiddling.
   [Screen: extension installing, then `chainlink` available in the terminal]

2. **Manage tools and packages from one file.**
   Everything lives in `chain.toml`: your linter, your formatter, your libraries.
   Everyone on the team gets the exact same versions, so "works on my machine" goes away.
   [Screen: `chain.toml` with `[Tools]` and `[Packages]`, then `chainlink install`]

3. **Live sync into Roblox Studio.**
   Write Luau in VS Code, and `chainlink serve` pushes every change into Studio as you type.
   [Screen: split view, VS Code on the left, Studio on the right, a change landing instantly]

4. **Catch bugs before you hit Play.**
   `chainlink check` type-checks and lints your whole project in strict mode, with no Studio needed.
   [Screen: red squiggle in the editor, then a clean `chainlink check` run]

5. **Write less boilerplate.**
   ChainLink's Luau flavor gives you `use`, `new` and `asset` macros, plus Services and Controllers that start up for you.
   [Screen: `local Players = use "Players"` and `part.Texture = asset "textures/grass.png"`]

6. **Ship it.**
   Upload your assets and publish your place straight to Roblox with Open Cloud: `chainlink assets`, `chainlink publish-place`.
   Publish your own packages for other people to use too.
   [Screen: terminal output of an upload finishing]

7. **Built for AI coding agents.**
   `chainlink skills` installs ChainLink's Claude Code skills, so your agent already knows your project.
   [Screen: a quick agent edit syncing into Studio]

[CONFIRM] The extension's own commands, panels and buttons aren't in this repo, so items 1-7 are described from the ChainLink CLI the extension sits on top of, plus the download page's note that the extension installs ChainLink for you. Swap in anything the extension does on its own (sidebar views, command palette entries, status bar, etc.) and cut anything it doesn't surface yet.

---

## OUTRO

**ChainLink is free open source software.**

[Screen: GitHub repo, github.com/Sawblade-Entertainment/tool-chainlink]

**Come on down, get involved, and show us what you make!**

[End card: download page, extension link, GitHub link, Discord/socials if you have them]

---

## NOTES

- Your lines are unchanged except for adding a comma in "Come on down, get involved" and the "a" in "VS Code extension" casing. Easy to revert if you read it differently.
- Everything outside the bold lines is a draft; trim list items to fit your runtime. Items 2, 3 and 4 are the strongest, so keep them if you cut.
