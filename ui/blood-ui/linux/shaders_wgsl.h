#pragma once

// .inc sources are also dependencies of Blood's native object cache.
static const char ui_shaders_wgsl[] = {
#embed "shaders.wgsl.inc" suffix(,)
    0
};

// The app's own boxes, put after the above when one is first drawn.
static const char ui_shades_wgsl[] = {
#embed "shades.wgsl.inc" suffix(,)
    0
};
