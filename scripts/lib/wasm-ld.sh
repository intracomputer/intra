#!/bin/sh
# wasm-ld with our two half-float conversions (wasm-half.c), for a clang that has none on wasm32.
# `page_width` is the page's own (ui/webchat/measure.blood). scripts/web-screen.sh sets the variables.
exec "$INTRA_WASM_LD" "$@" "$INTRA_WASM_HALF" --allow-undefined-file="$INTRA_WASM_LENT"
