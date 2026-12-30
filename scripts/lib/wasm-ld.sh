#!/bin/sh
# wasm-ld with our two half-float conversions (wasm-half.c), for a clang that has none on wasm32.
# scripts/web-screen.sh sets both variables.
exec "$INTRA_WASM_LD" "$@" "$INTRA_WASM_HALF"
