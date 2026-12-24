# Fonts for labels

Static instances of two variable fonts, both under the SIL Open Font License 1.1
(`Fraunces-OFL.txt`, `Figtree-OFL.txt`; neither reserves a font name). The server turns text
into outlines with them (ADR 0025); they are never sent to anybody.

| File | From | Instance |
|---|---|---|
| `Fraunces-SemiBold.ttf` | `ofl/fraunces/Fraunces[SOFT,WONK,opsz,wght].ttf`, version 1.000 | `wght=600 opsz=14 SOFT=0 WONK=0` |
| `Figtree-Regular.ttf`, `Figtree-SemiBold.ttf` | `ofl/figtree/Figtree[wght].ttf`, version 2.002 | `wght=400`, `wght=600` |

Source: <https://github.com/google/fonts>, revision `ba5b6e57f9ba58c967fbe54dafb5eaa12fcc77c9`. Made with
fonttools 4.60.1: `fontTools.varLib.instancer` at the axes above, then `fontTools.subset` with every
mapped character kept, the layout feature `kern` only, and no hinting.
