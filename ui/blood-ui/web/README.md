# `ui.web`

Reusable browser host adapter for `ui.App` (`namespace ui.web`; `caps: []`, depends on `ui` and `abi`). Provides a zero-import, growable 12-plane frame snapshot, accessibility projection, portal placement, and input/edit bridge alongside browser JavaScript modules.

## Key files

- `package.blood` — package manifest
- `surface.blood` — Blood-side `Surface` over headless `ui.Scene` and `ui.Window`, exposing `FrameHeader` and plane reads
- `surface_tests.blood` — Blood unit tests
- `js/abi.js`, `js/abi_check.js` — JS wire contract and drift check against `pkg/ui` and `surface.blood`
- `js/window.js`, `js/host.js` — WebAssembly window loader (`openWindow`), scheduling, overlay canvas, and host entry (`start`)
- `js/render.js`, `js/text.js` — paint a frame whole, words and all, onto `#back` and `#overlay`: with WebGPU by `../linux/shaders.wgsl.inc`, as `../linux/wgpu_linux.c` does, else with Canvas 2D (no blur, soft edge, stroke, triangle or picture)
- `js/editor.js`, `js/trap.js` — UTF-16/UTF-8 DOM editor bridge, and wasm32 trap decoder
- `js/window_render_test.js` — standalone JS regression suite (`bun pkg/ui/web/js/window_render_test.js` or `node`)

## Traps

- `#labels` and `#overlay-labels` are upstream's canvases for words. `host.js` still asks for them; nothing paints there.
- Chromium drops the device at a canvas's first texture when it can't share memory between WebGPU and what shows the page. `render.js`
  tries that once, and takes Canvas 2D then. On a machine without a GPU the flags in `ui/webchat/prove.mjs` put both on one Vulkan.
- A letter is drawn by itself, without kerning, as `ui/webchat/measure.blood` measured it; Arabic and the like by the word. Several
  right-to-left words in one run stand in the order they are read, from the left.
- A picture shows once `renderer`'s fourth answer, `picture(id, ImageBitmap)`, has it. Nothing calls it yet: `Stage.frame_apart` opens no
  picture. It needs `kit.wanted` handed to the page, and the size of what came handed back (`Kept.hang`). File icons and
  attached pictures are such pictures; an app's icon (`IconRun`) is the Mac's own.

## Check & test

```sh
blood check pkg/ui/web/
blood test pkg/ui/web/
```
