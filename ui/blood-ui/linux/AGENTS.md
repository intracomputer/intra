# pkg/ui/linux — the Linux host behind `ui.Window` (`pkg/ui/window/shell.blood`).

Wayland (xdg-shell, X11 fallback) or headless shell, a wgpu-native v29 Vulkan renderer (`shaders.wgsl.inc`, the port of
`../mac/shaders.metal.inc`), and HarfBuzz + FreeType + Fontconfig text. It reads `../mac/ui_types.h` (derived from
`../gpu/abi.blood`) and speaks the Mac host's `HostEvent` codes: Ctrl arrives as Cmd (bit 0), Super as the Mac's Ctrl (bit 3).

## In this copy
`shaders.wgsl.inc` has what our patches draw (`../PATCHES.md`), with the maths of `../mac/shaders.metal.inc`: change one and change the
other. `UI_BLEND_SRGB` (`package.blood`) is the shader's `ui_blend_srgb`. A headless window asks for a device when it first draws, so what
only measures and lays out (the stories without `--picture`) needs no Vulkan driver; without one a frame, a screenshot and its pixels fail.
Drawn otherwise than on the Mac, or not at all:
- Words are FreeType's; emoji are Noto Color Emoji's, one atlas of 1,024 squared.
- A picture (`Window.open_picture`) is decoded by gdk-pixbuf, which is opened when the first one is, on the main thread. With no
  gdk-pixbuf it has its size and no pixels. A GIF shows its first frame.
- A shader of the app (`Window.shader`) is Metal's language, so `shades.wgsl.inc` has the same ones in WGSL, by slot
  (`ui_shade_entry` in `wgpu_linux.c`): change one in `ui/kit/*_metal.blood` and change it here. A slot with none draws nothing.
  The digits are read out of the Metal source, not copied.
- Movies, `IconRun`s (an app's icon) and HTML on the clipboard.

### A browser that draws with this file (`pkg/ui/web/js/render.js`)
It is WGSL that Chromium takes without a word. Beside upstream's uniforms, quads and clips a host gives:
- `ClipRect` of 48 bytes, `GlyphInst` of 40. A canvas of `round(points * scale)` pixels: `frag_pt` counts on it.
- Blending in sRGB: a view of the canvas's own format, not of its `-srgb` one, and `constants: { ui_blend_srgb: 1 }` in every fragment stage.
- Quads of kind 1 one at a time, `vibrancy_fs` then `vibrancy_alpha_fs`; an overlay quad that frosts, `frost_fs` then `frost_alpha_fs`. Their
  blends are at the top of the file. `quad_fs` alone leaves a vibrancy hole filled.
- A blur between the base layer and the overlay: two textures, and `draw(3, 1, 3 * pass, quad)` with `blur_vs` and `blur_fs`, passes 0 and 1
  at a texel a point for `Style.blur`, 2 to 7 at half that for a frost (`blur_painted` in `wgpu_linux.c`). The canvas is configured with
  `TEXTURE_BINDING`.
- Group 1 is a texture and a linear sampler: an image (`rgba8unorm-srgb`, straight alpha), the emoji atlas (`bgra8unorm`, encoded and
  premultiplied) or what a blur reads. Triangles (binding 8) are six corners, as all else.
- The light, the melting end and the turn of words (`TextRun.sheen_at`, `melt_at`, `bend`) are the text host's, in `text_linux.c`, and
  the browser's in `web/js/text.js`: change one and change the other.

A window on a display is built and tried by `ui/host/try/linux/build.sh`; it has no pointer shapes and no input method.
`blood_ui_embed` draws for a program that owns the window, which also owns its clipboard: what is copied waits for
`blood_ui_embed_copied` (`../../host/embed/README.md`).

## The first check
Here: `scripts/blood.sh test ui blood-ui -k "headless window on Linux"`, and `smoke_linux.c` by hand. Upstream's:
`blood test pkg/ui/linux_shell_tests.blood` (plain and `BLOOD_RT_SCRUB=1`): clang-23 `-std=c23 -Wall -Wextra -Wshadow -Werror`
on the translation units in `linux_c()` (`shell_linux.c` includes the Wayland and X11 backends), then `smoke_linux.c` headless through real Vulkan into a checked PNG. On Linux these need
`libwayland-dev libfreetype-dev libharfbuzz-dev libfontconfig-dev libxkbcommon-dev libxcb1-dev` (plus optional `libxcb-randr0-dev`), wgpu-native v29 in
`/usr/local/{include/webgpu,lib}`; the compile check skips without the pkg-config flags or `webgpu.h`, and the render check skips without the flags or `libwgpu_native.so`. The smoke also needs a Vulkan driver (`mesa-vulkan-drivers` gives lavapipe).

## Traps
- `shaders_wgsl.h` embeds `shaders.wgsl.inc` directly with C23 `#embed`: clang 19 (`BLOOD_CC` in `scripts/blood.sh`). Keep the `.inc` suffix: the native object cache tracks it as a header dependency.
- `third_party/` is `wayland-scanner` 1.22 output for xdg-shell and xdg-decoration-unstable-v1; regenerate, never hand-edit. The optional text-input-v3 bindings are absent. AT-SPI stays off by default (`UI_LINUX_A11Y_ENABLED = 0`).
- WebGPU has no dual-source blending in its core: what needs it on the Mac is two draws here.
- WGSL storage carries no f16: each `f16x4` is `vec2<u32>` read by `unpack2x16float`; `meta` is `info` (reserved word).
- App-specific desktop host pieces (icons, SVG, dictionary, media, notifications, tabs, file watching, daemon socket) stay in each app's own host layer.
