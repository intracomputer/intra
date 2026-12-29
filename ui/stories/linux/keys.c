// The Linux part of a story's keys: a headless window, in whose queue one press puts the events the Mac's view (../mac/keys.m) and
// this host's own displays put there: the modifiers, the key or its letter, the key let go, the modifiers. From the queue on, the way
// to the screen is the app's. There is no keyboard's layout, no input method and no pasteboard: what needs one of them is answered as
// the Mac's, so that the run names it (`Keyboard.left`).
#include "../../blood-ui/ui_host_abi.h"
#include <string.h>

extern uint64_t blood_linux_post_event(uint64_t host, uint64_t kind, uint64_t mods, int64_t a, int64_t b);

enum { KEY = 7, TEXT = 8 };                       // HostEvent.kind: a key has its code in `a`, a text its letter in `b`
enum { COMMAND = 1, SHIFT = 2, OPTION = 4, CONTROL = 8 };
enum { NONE = 0, PRESSED = 1, MAC_ONLY = 2, NO_BOARD = 3 };  // what a press answers (keyboard.blood)

static uint64_t gHost;

static const struct { const char* name; int32_t code; } kKeys[] = {
  {"enter", UI_KEY_ENTER}, {"return", UI_KEY_ENTER}, {"tab", UI_KEY_TAB}, {"space", UI_KEY_SPACE}, {" ", UI_KEY_SPACE},
  {"esc", UI_KEY_ESCAPE}, {"escape", UI_KEY_ESCAPE}, {"delete", UI_KEY_BACKSPACE}, {"backspace", UI_KEY_BACKSPACE},
  {"forwarddelete", UI_KEY_DELETE}, {"left", UI_KEY_LEFT}, {"right", UI_KEY_RIGHT}, {"down", UI_KEY_DOWN}, {"up", UI_KEY_UP},
  {"home", UI_KEY_HOME}, {"end", UI_KEY_END}, {"pageup", UI_KEY_PAGE_UP}, {"pagedown", UI_KEY_PAGE_DOWN},
  {"f1", UI_KEY_F1}, {"f2", UI_KEY_F2}, {"f3", UI_KEY_F3}, {"f4", UI_KEY_F4}, {"f5", UI_KEY_F5}, {"f6", UI_KEY_F6},
  {"f7", UI_KEY_F7}, {"f8", UI_KEY_F8}, {"f9", UI_KEY_F9}, {"f10", UI_KEY_F10}, {"f11", UI_KEY_F11}, {"f12", UI_KEY_F12},
};

static int32_t named(const char* name, size_t len) {
  for (size_t i = 0; i < sizeof kKeys / sizeof *kKeys; i++)
    if (strlen(kKeys[i].name) == len && !memcmp(kKeys[i].name, name, len)) return kKeys[i].code;
  return 0;
}

static bool put(uint32_t kind, uint32_t mods, int32_t a, int32_t b) { return blood_linux_post_event(gHost, kind, mods, a, b) != 0; }

// The modifiers go down one after the other, or up again, in the order of the Mac's.
static bool hold(uint32_t held, bool down) {
  static const uint32_t order[] = {CONTROL, OPTION, SHIFT, COMMAND};
  uint32_t now = down ? 0 : held;
  for (int i = 0; i < 4; i++)
    if (held & order[i]) { now ^= order[i]; if (!put(UI_EV_MODS, now, 0, 0)) return false; }
  return true;
}

uint64_t stories_keys_open(void) {
  if (!gHost) gHost = blood_ui_open(1200, 800, NULL, 0, UI_WINDOW_STANDARD | UI_WINDOW_HEADLESS_DAEMON);
  return gHost;
}

void stories_keys_begin(uint32_t w, uint32_t h) { (void)blood_ui_set_logical_size(gHost, w, h); }

uint32_t stories_keys_press(const char* name, size_t len, uint32_t held, uint32_t times) {
  int32_t code = named(name, len);
  unsigned char letter = !code && len == 1 ? (unsigned char)name[0] : 0;
  // Of a letter with an accent, and of an accent by itself, the Mac's input method makes one of two presses.
  if (!code && len > 1 && (unsigned char)name[0] >= 0xc2) return MAC_ONLY;
  if (!code && (letter < 0x21 || letter > 0x7e)) return NONE;
  bool capital = letter >= 'A' && letter <= 'Z';
  int32_t base = code ? code : capital ? letter + 32 : letter;
  if (capital) held |= SHIFT;
  bool chord = (held & (COMMAND | CONTROL | OPTION)) != 0;
  bool ok = hold(held, true);
  for (uint32_t i = 0; i < (times < 2 ? 1 : times); i++) {
    uint32_t mods = held | (i ? UI_MOD_REPEAT : 0u);
    ok = ok && (code || chord ? put(KEY, mods, base, 0) : put(TEXT, mods, 0, letter));
  }
  ok = ok && put(UI_EV_KEY_UP, held, base, 0) && hold(held, false);
  if (!ok) return NONE;
  return held == COMMAND && (letter == 'c' || letter == 'x' || letter == 'v') ? NO_BOARD : PRESSED;
}
