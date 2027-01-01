# pkg/ui — the one frame engine (`ui` / `ui.engine`): layout, motion, accessibility, theming.

## The first check
Branch in Git (`git checkout -b <topic>`, using a separate `--db` per worktree) and run the tests that reach the change:
```sh
blood test pkg/ui/slab_tests.blood pkg/ui/slab_layout_tests.blood pkg/ui/slab_motion_tests.blood pkg/ui/a11y_tests.blood
```

## Landing and traps
- **Ratchet:** Edit files on disk and run `blood check pkg/ui/` (zero new refusals). An edit that leaves a new rejected definition is not finished.
- **Check callers:** after a signature or trait change, inspect `blood show --callers SYM` and run targeted tests.
- **Stage headless first:** prove a frame by stepping it into `ui.FakeShell` and replaying a `ui.Tape` (`pkg/ui/slab_tests.blood`), with no terminal or window; `warm_frames` enforces `@budget(max_heap_allocs: 0)` at runtime.
- **Motion, theme, text:** retarget mid-flight springs from current `(x, v)` (`ui.motion`), read colors from `ui.Theme`. Text on a spring is a run at its rest, `TextRun.shifted` by what is left: a run rect moved every frame steps a whole pixel at a time.

## Pointers
- `pkg/ui/slab/slab.blood`, `slab/layout.blood`, `slab/motion.blood`, `step.blood`, `a11y.blood`, `slab/fenwick.blood` — the 4-phase engine, its layout kernel, motion tracks, window step, accessibility tree, and the virtual list index.
- `pkg/ui/motion/motion.blood` + `pkg/ui/motion/spring.blood` — the canonical `Spring`/`Pose`/`Segment` model every other widget samples.
- `pkg/ui/gpu/abi.blood` + `pkg/ui/host/abi.blood` + `pkg/ui/window/shell.blood` + `pkg/ui/window/display.blood` — the `@repr(C, nopad)` GPU ABI structs, single `encode_gpu` encoder (`IconRun` via `View.icon`/`View.system_symbol`, custom `GlassRim`/`CornerShape`/`Gradient`/`QUAD_FROST` optics, full `FACE_*` typography including `FACE_LIGHT` & `FACE_TABULAR_MONO`), and in-process `Window.open` (`SurfaceMode.{Standard,FloatingPanel,OverlayHud,Headless}`, `screenshot`, external textures via `ImageId.external`).
- `pkg/ui/inspect/audit.blood` — pure-Blood post-encode layout auditor (`audit_frame_panes`).
- `pkg/ui/canvas.blood` — strokes and their `Drift`, which phase 3 (`paint_live`) moves to each frame's time.
