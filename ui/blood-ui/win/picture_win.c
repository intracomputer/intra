// picture_win.c: a picture of a file or a data URL, decoded by Windows' own codecs (WIC) into the pixels of its image,
// as picture_raster does on the Mac (mac/metal_mac.m). No SVG: WIC reads none. A program (`.exe`) is its own icon.
#ifndef COBJMACROS
#define COBJMACROS
#endif
#include "ui_win.h"
#include "../mac/ui_abi.h"

#include <windows.h>
#include <shlobj.h>
#include <wincodec.h>
#include <math.h>
#include <stdlib.h>
#include <string.h>

#define PICTURE_BYTES_MAX (64u * 1024u * 1024u)
#define PICTURE_PIXELS_MAX (100.0 * 1000.0 * 1000.0)

static int hex_of(char c) {
    return c >= '0' && c <= '9' ? c - '0' : c >= 'a' && c <= 'f' ? c - 'a' + 10 : c >= 'A' && c <= 'F' ? c - 'A' + 10 : -1;
}

static int six_of(char c) {
    if (c >= 'A' && c <= 'Z') return c - 'A';
    if (c >= 'a' && c <= 'z') return c - 'a' + 26;
    if (c >= '0' && c <= '9') return c - '0' + 52;
    return c == '+' ? 62 : c == '/' ? 63 : -1;
}

// The bytes of a `data:...;base64,` URL; NULL for any other, and for more than PICTURE_BYTES_MAX.
static uint8_t *data_bytes(const char *src, size_t len, DWORD *n) {
    const char *comma = memchr(src, ',', len < 256u ? len : 256u);
    if (!comma || comma - src < 7 || memcmp(comma - 7, ";base64", 7) != 0) return NULL;
    size_t left = len - (size_t)(comma + 1 - src);
    if (left / 4u * 3u > PICTURE_BYTES_MAX) return NULL;
    uint8_t *out = malloc(left / 4u * 3u + 3u);
    if (!out) return NULL;
    uint32_t bits = 0u, held = 0u, made = 0u;
    for (const char *p = comma + 1; p < src + len; p++) {
        int six = six_of(*p);
        if (six < 0) continue;
        bits = bits << 6 | (uint32_t)six;
        held += 6u;
        if (held >= 8u) { held -= 8u; out[made++] = (uint8_t)(bits >> held); }
    }
    *n = made;
    return out;
}

// A file on a drive, named by its path or a file:/// URL. Never a share or a device: opening one can sign in to another
// machine with the person's own name.
static bool drive_path(const char *src, size_t len, wchar_t *path, int room) {
    char plain[2048];
    size_t at = 0u;
    bool url = len > 8u && memcmp(src, "file:///", 8) == 0;
    for (size_t i = url ? 8u : 0u; i < len; i++) {
        char c = src[i];
        if (url && c == '%' && i + 2u < len && hex_of(src[i + 1u]) >= 0 && hex_of(src[i + 2u]) >= 0) {
            c = (char)(hex_of(src[i + 1u]) * 16 + hex_of(src[i + 2u]));
            i += 2u;
        }
        if (c == '\0' || at + 1u >= sizeof plain) return false;
        plain[at++] = c;
    }
    plain[at] = '\0';
    bool letter = (plain[0] >= 'A' && plain[0] <= 'Z') || (plain[0] >= 'a' && plain[0] <= 'z');
    if (at < 3u || !letter || plain[1] != ':' || (plain[2] != '\\' && plain[2] != '/')) return false;
    return MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, plain, -1, path, room) > 0;
}

// How the camera was held, as EXIF says it, turned back.
static WICBitmapTransformOptions turn_of(IWICBitmapFrameDecode *frame) {
    IWICMetadataQueryReader *reader = NULL;
    PROPVARIANT said;
    PropVariantInit(&said);
    UINT way = 1u;
    if (SUCCEEDED(IWICBitmapFrameDecode_GetMetadataQueryReader(frame, &reader))) {
        if (SUCCEEDED(IWICMetadataQueryReader_GetMetadataByName(reader, L"/app1/ifd/{ushort=274}", &said)) && said.vt == VT_UI2) way = said.uiVal;
        PropVariantClear(&said);
        IWICMetadataQueryReader_Release(reader);
    }
    switch (way) {
    case 2u: return WICBitmapTransformFlipHorizontal;
    case 3u: return WICBitmapTransformRotate180;
    case 4u: return WICBitmapTransformFlipVertical;
    case 5u: return (WICBitmapTransformOptions)(WICBitmapTransformRotate270 | WICBitmapTransformFlipHorizontal);
    case 6u: return WICBitmapTransformRotate90;
    case 7u: return (WICBitmapTransformOptions)(WICBitmapTransformRotate90 | WICBitmapTransformFlipHorizontal);
    case 8u: return WICBitmapTransformRotate270;
    default: return WICBitmapTransformRotate0;
    }
}

// A program's icon at its largest, as an app's on the Mac. Reading it runs nothing of the program.
static IWICBitmap *icon_of(IWICImagingFactory *wic, const wchar_t *path) {
    size_t n = wcslen(path);
    if (n < 4u || _wcsicmp(path + n - 4u, L".exe") != 0) return NULL;
    HICON icon = NULL;
    IWICBitmap *bitmap = NULL;
    if (SHDefExtractIconW(path, 0, 0u, &icon, NULL, 256u) == S_OK && icon) {
        if (FAILED(IWICImagingFactory_CreateBitmapFromHICON(wic, icon, &bitmap))) bitmap = NULL;
    }
    if (icon) DestroyIcon(icon);
    return bitmap;
}

uint64_t ui_win_picture(const uint8_t *src, uint64_t len, uint32_t w, uint32_t h, uint32_t fit, const float part[4], double most, uint8_t *rgba) {
    IWICImagingFactory *wic = NULL;
    IWICStream *stream = NULL;
    IWICBitmapDecoder *decoder = NULL;
    IWICBitmapFrameDecode *frame = NULL;
    IWICFormatConverter *converter = NULL;
    IWICBitmapFlipRotator *turned = NULL;
    IWICBitmapScaler *scaler = NULL;
    IWICBitmap *icon = NULL;
    IWICBitmapSource *read = NULL;
    uint8_t *bytes = NULL;
    wchar_t path[2048];
    uint64_t size = UI_PICTURE_FAILED;

    if (FAILED(CoCreateInstance(&CLSID_WICImagingFactory, NULL, CLSCTX_INPROC_SERVER, &IID_IWICImagingFactory, (void **)&wic))) return size;
    if (len > 5u && memcmp(src, "data:", 5) == 0) {
        DWORD n = 0u;
        bytes = data_bytes((const char *)src, (size_t)len, &n);
        if (!bytes || FAILED(IWICImagingFactory_CreateStream(wic, &stream)) || FAILED(IWICStream_InitializeFromMemory(stream, bytes, n)) ||
            FAILED(IWICImagingFactory_CreateDecoderFromStream(wic, (IStream *)stream, NULL, WICDecodeMetadataCacheOnDemand, &decoder))) goto done;
    } else {
        WIN32_FILE_ATTRIBUTE_DATA is;
        if (!drive_path((const char *)src, (size_t)len, path, 2048) || !GetFileAttributesExW(path, GetFileExInfoStandard, &is) ||
            (is.dwFileAttributes & (FILE_ATTRIBUTE_DIRECTORY | FILE_ATTRIBUTE_DEVICE)) || is.nFileSizeHigh) goto done;
        icon = icon_of(wic, path);
        if (!icon && (is.nFileSizeLow > PICTURE_BYTES_MAX ||
            FAILED(IWICImagingFactory_CreateDecoderFromFilename(wic, path, NULL, GENERIC_READ, WICDecodeMetadataCacheOnDemand, &decoder)))) goto done;
    }
    UINT nw = 0u, nh = 0u;
    if (icon) read = (IWICBitmapSource *)icon;
    else if (SUCCEEDED(IWICBitmapDecoder_GetFrame(decoder, 0u, &frame))) read = (IWICBitmapSource *)frame;
    if (!read || FAILED(IWICBitmapSource_GetSize(read, &nw, &nh)) ||
        !nw || !nh || (double)nw * nh > PICTURE_PIXELS_MAX) goto done;
    // Premultiplied while it is scaled, so that what one sees through gives no colour to its neighbours. In blue-green-red, which is
    // what WIC's scaler hands out whatever it is given; the channels are turned below.
    if (FAILED(IWICImagingFactory_CreateFormatConverter(wic, &converter)) ||
        FAILED(IWICFormatConverter_Initialize(converter, read, &GUID_WICPixelFormat32bppPBGRA, WICBitmapDitherTypeNone, NULL, 0.0, WICBitmapPaletteTypeCustom))) goto done;
    IWICBitmapSource *from = (IWICBitmapSource *)converter;
    WICBitmapTransformOptions turn = frame ? turn_of(frame) : WICBitmapTransformRotate0;
    if (turn != WICBitmapTransformRotate0) {
        if (FAILED(IWICImagingFactory_CreateBitmapFlipRotator(wic, &turned)) || FAILED(IWICBitmapFlipRotator_Initialize(turned, from, turn))) goto done;
        from = (IWICBitmapSource *)turned;
        IWICBitmapSource_GetSize(from, &nw, &nh);
    }

    double by = fit == UI_PICTURE_PART ? w / (nw * fmax(part[2], 1e-6))
        : fit == UI_PICTURE_OVER ? fmax((double)w / nw, (double)h / nh) : fmin((double)w / nw, (double)h / nh);
    if (fit == UI_PICTURE_OWN) by = fmin(by, most);
    double sw = fmax(round(nw * by), 1.0), sh = fmax(round(nh * by), 1.0);
    if (sw > 65536.0 || sh > 65536.0) goto done;
    if (FAILED(IWICImagingFactory_CreateBitmapScaler(wic, &scaler)) ||
        FAILED(IWICBitmapScaler_Initialize(scaler, from, (UINT)sw, (UINT)sh, WICBitmapInterpolationModeFant))) goto done;

    // Where the scaled picture stands in w x h, and the part of it that is inside.
    long x = fit == UI_PICTURE_PART ? lround(-part[0] * nw * by) : lround((w - sw) * 0.5);
    long y = fit == UI_PICTURE_PART ? lround(-part[1] * nh * by) : lround((h - sh) * 0.5);
    long left = x > 0 ? x : 0, top = y > 0 ? y : 0;
    long right = x + (long)sw < (long)w ? x + (long)sw : (long)w, bottom = y + (long)sh < (long)h ? y + (long)sh : (long)h;
    memset(rgba, 0, (size_t)w * h * 4u);
    if (right > left && bottom > top) {
        WICRect inside = { (INT)(left - x), (INT)(top - y), (INT)(right - left), (INT)(bottom - top) };
        size_t first = ((size_t)top * w + (size_t)left) * 4u;
        if (FAILED(IWICBitmapScaler_CopyPixels(scaler, &inside, w * 4u, (UINT)((size_t)w * h * 4u - first), rgba + first))) goto done;
    }
    // An uploaded image has straight alpha.
    bool clear = false;
    for (long row = top; row < bottom; row++) {
        for (long col = left; col < right; col++) {
            uint8_t *px = rgba + ((size_t)row * w + (size_t)col) * 4u;
            uint8_t blue = px[0];
            px[0] = px[2];
            px[2] = blue;
            uint32_t a = px[3];
            if (a == 255u) continue;
            if (row > top && row < bottom - 1 && col > left && col < right - 1) clear = true;
            if (a == 0u) continue;
            for (int c = 0; c < 3; c++) {
                uint32_t v = (px[c] * 255u + a / 2u) / a;
                px[c] = (uint8_t)(v > 255u ? 255u : v);
            }
        }
    }
    size = (uint64_t)nw << 32 | (uint64_t)(nh < UI_PICTURE_CLEAR - 1u ? nh : UI_PICTURE_CLEAR - 1u) | (clear ? UI_PICTURE_CLEAR : 0u);
done:
    if (scaler) IWICBitmapScaler_Release(scaler);
    if (turned) IWICBitmapFlipRotator_Release(turned);
    if (converter) IWICFormatConverter_Release(converter);
    if (frame) IWICBitmapFrameDecode_Release(frame);
    if (icon) IWICBitmap_Release(icon);
    if (decoder) IWICBitmapDecoder_Release(decoder);
    if (stream) IWICStream_Release(stream);
    IWICImagingFactory_Release(wic);
    free(bytes);
    return size;
}
