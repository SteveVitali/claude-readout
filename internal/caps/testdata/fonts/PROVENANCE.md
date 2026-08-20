# testdata/fonts

Transcribed character maps, not fonts. Each file is a minimal sfnt carrying a
`cmap` and a `name` table and nothing else: no outlines, no hinting, no
bytes from the source file. They record **which codepoints the source font
maps**, which is the only question `internal/caps` asks a font (§6.3).

Regenerate with:

    go test ./internal/caps -update-fonts

The source fonts are not in this repository. Point the generator at your own
copies with `CLAUDE_READOUT_FONT_<FIXTURE>` (e.g.
`CLAUDE_READOUT_FONT_CASCADIA_CODE`); it refuses any file whose SHA-256 does
not match the one recorded below.

| Fixture | Family | Source | SHA-256 of source | cmap format |
|---|---|---|---|---|
| `monaco.ttf` | Monaco | macOS 14.4 (Sonoma) system font | `e110b2fb6248c654878dee87e9805ac0b2afc8fab19099cf92bfe12ea085c028` | 4 |
| `dejavu-sans-mono.ttf` | DejaVu Sans Mono | dejavu-fonts-ttf-2.37 | `b4a6c3e4faab8773f4ff761d56451646409f29abedd68f05d38c2df667d3c582` | 4 |
| `cascadia-code.ttf` | Cascadia Code | microsoft/cascadia-code v2407.24 | `54eae6e26961e980eb3e1ec4ee30f6d3ba7a932a2028832baceb91cc65844a65` | 4 |
| `cascadia-code-nf.ttf` | Cascadia Code NF | microsoft/cascadia-code v2407.24, nerd-font build | `16d00fae9fc289cda8c9ee4c578ccb4d410f3fa54ec0e5a3901c059b0248a970` | 12 |

`monaco.ttf` is the F2 fixture: Monaco maps U+2588, U+2592 and U+2502 and
none of the eighth-blocks or U+2591, which is why a meter drawn from
eighth-blocks came out jagged and why `unicode` is the default tier.
