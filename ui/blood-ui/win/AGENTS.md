# pkg/ui/win — the Windows host behind `ui.Window` (`pkg/ui/window/shell.blood`).

Win32 + DirectComposition shell, a D3D12 renderer (`shaders.hlsl`, offline DXIL in `shaders_dxil.inc`), DirectWrite text and UIA.
It reads `../mac/ui_types.h` (derived from `../gpu/abi.blood`). Upstream's `pkg/ui/win` at v0.0.19, with our patches.

## In this copy
`shaders.hlsl` has what our patches draw (`../PATCHES.md`), with the maths of `../mac/shaders.metal.inc`: change one and change the
other. D3D12 has dual-source blending, so the blends are the Mac's: `quad_fs` writes a mask (a vibrancy hole is no pipeline of its
own) and a frost is one draw. The blur's passes are `../linux`'s. The light, the melting end and the turn of words are the text
host's, in `text_win.c`. After a change to the shader run `build-dxil.sh` with DXC's open source release
(`DXC=<dir>/bin/dxc LD_LIBRARY_PATH=<dir>/lib`), and commit `shaders_dxil.inc` with it.

Drawn otherwise than on the Mac, or not at all:
- Words are DirectWrite's, in grayscale. Emoji are the COLR layers `TranslateColorGlyphRun` gives (Segoe UI Emoji), in one atlas of
  1,024 squared; a layer in the text's own colour is black.
- A variable font file is asked for the instance of its weight. Never seen on Windows; under Wine every weight is Regular.
- `Window.open_picture` reads what Windows' own codecs read (`picture_win.c`); no SVG. Movies and HTML on the clipboard answer
  that they failed.
- `Window.shader` takes the Metal source the app has and compiles it as HLSL (`shade_win.h`): write what both read.
- No pinch. A hand and a zoom pointer (`UI_CURSOR_GRAB` and after) answer 0.

## Embedding in another window
`shell_win.c` opens only windows of its own: there is no `blood_mac_embed`. What is there to build on:
- a DirectComposition target on its HWND (`CreateTargetForHwnd`, topmost) with one visual, whose content is a premultiplied
  `CreateSwapChainForComposition` swapchain (`UI_WIN_SURFACE_DCOMP`, `ui_gpu_swapchain`);
- a swapchain on a given HWND (`UI_WIN_SURFACE_HWND`), so a child HWND needs a shell that makes it `WS_CHILD` and takes its events;
- no shared texture: nothing creates or opens a shared handle, and external slots take pixels only.

## The first check
`smoke_win.c` (drawing) and `smoke_shell_win.c` (window, keys, clipboard, UIA). On Linux, `scripts/blood.sh test ui blood-ui -k
win_shell_tests` holds the sources to their rules (it wants a `clang-23` in `/usr/bin`); it compiles no Windows code.

Under Wine, with no Microsoft tool (tried on Ubuntu 24.04, Wine 9.0, Mesa's lavapipe):
1. Compile the four `*_win.c` and a smoke with llvm-mingw's `x86_64-w64-mingw32-clang` and the flags of `package.blood`; link
   `-ld3d12 -ldxgi -ldwrite -ldcomp -ldwmapi -limm32 -lole32 -loleaut32 -ldxguid -luser32 -lgdi32 -static` (the shell also
   `-lshell32 -luiautomationcore`).
2. Put vkd3d-proton's `d3d12.dll` and `d3d12core.dll` (2.14.1) and, for a window, DXVK's `dxgi.dll` (2.5.3) in the prefix's
   `system32`; `WINEDLLOVERRIDES="d3d12,d3d12core,dxgi=n;winedbg.exe=d"`.
3. Run under `Xvfb` with `env -i` (keep `HOME`, `PATH`, `DISPLAY`, `WINEPREFIX`, `LANG=C.UTF-8`):
   `smoke_win.exe --headless-render --hw --png out.png`.

Wine has no Windows fonts, so the text half of `smoke_win` and the `font` check of `smoke_shell_win` fail, and no DWM, so `dwm` does.

A Blood program runs there too: `blood build <entry> --target x86_64-pc-windows-msvc --emit ir -o <dir>`, each shard compiled by
llvm-mingw's `clang --target=x86_64-w64-windows-gnu`, linked with the host's objects, `-lws2_32 -lsynchronization`. `ui/pictures`
drawn so matches Linux's but for the letters.

## Traps
- Never pass a `blood_f16x4` or `blood_f16x2` to a function by value: at `-O0` clang corrupts it, for the MSVC target too. Returning
  one (`ui_f16x4`) is sound.
- MinGW's `isfinite` traps on a `_Float16`: cast to float first.
- A ring section of `d3d12_win.c` starts on a multiple of every element's size (`RING_ALIGN`), or its view reads off its place.
- Wine 9.0 aborts (`free(): invalid pointer`) when `TMPDIR` is set.
