// The functions Chromium's loader finds by name (exports.blood gives them their public names).
#import "host.h"

typedef struct { void* view; } Shell;

void* shell_abi_create(void* parent) {
  IntraView* view = [[IntraView alloc] initIn:(__bridge NSView*)parent];
  if (!view) return NULL;
  Shell* s = calloc(1, sizeof *s);
  s->view = (__bridge_retained void*)view;
  return s;
}

void shell_abi_listen(Shell* s, TellFn fn, void* ctx) {
  IntraView* v = (__bridge IntraView*)s->view;
  v.tell = fn;
  v.tellCtx = ctx;
  NSRect r = v.hole;
  if (!fn) return;
  char json[128];
  snprintf(json, sizeof json, "{\"type\":\"page_rect\",\"x\":%d,\"y\":%d,\"w\":%d,\"h\":%d}", (int)r.origin.x, (int)r.origin.y,
           (int)r.size.width, (int)r.size.height);
  fn(ctx, json);
}

int32_t shell_abi_aim(Shell* s, const char* url, const char* token, const char* app) {
  return [(__bridge IntraView*)s->view aim:url token:token app:app] ? 0 : -1;
}

int32_t shell_abi_picture(Shell* s, const char* png) {
  return blood_ui_screenshot(((__bridge IntraView*)s->view).surface, (const uint8_t*)png, strlen(png)) ? 0 : -1;
}

void shell_abi_destroy(Shell* s) {
  IntraView* v = (__bridge_transfer IntraView*)s->view;
  [v close];
  free(s);
}
