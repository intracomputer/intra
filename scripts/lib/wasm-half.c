// The two conversions of a packed f16 colour, which clang 19 asks its builtins for on wasm32, and few packages of clang
// have those for wasm. Weak: a newer one brings its own. A half is passed as its bits.
#include <stdint.h>

static float as_float(uint32_t bits) { union { uint32_t u; float f; } x = {bits}; return x.f; }
static uint32_t as_bits(float value) { union { float f; uint32_t u; } x = {value}; return x.u; }

__attribute__((weak)) float __extendhfsf2(uint16_t half) {
    uint32_t sign = (uint32_t)(half & 0x8000) << 16, exponent = half >> 10 & 31, part = half & 1023;
    if (exponent == 31) return as_float(sign | 0x7f800000 | part << 13);
    if (exponent) return as_float(sign | (exponent + 112) << 23 | part << 13);
    float small = (float)part * 0x1p-24f;
    return sign ? -small : small;
}

// To the nearest, a tie to the even one.
__attribute__((weak)) uint16_t __truncsfhf2(float value) {
    uint32_t bits = as_bits(value), sign = bits >> 16 & 0x8000, size = bits & 0x7fffffff;
    if (size > 0x7f800000) return sign | 0x7e00;
    if (size >= 0x477ff000) return sign | 0x7c00;
    if (size < 0x38800000) return sign | (as_bits(as_float(size) + 0.5f) - as_bits(0.5f));
    uint32_t moved = size - (112u << 23);
    return sign | (moved + 0xfff + (moved >> 13 & 1)) >> 13;
}
