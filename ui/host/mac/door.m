// The drive's lookups, from C strings to door.blood's slices.
#import "host.h"

bool shell_named(uint64_t shell, const uint8_t* key, size_t n, float* out, size_t four);
uint64_t shell_said(uint64_t shell, uint8_t* out, size_t cap);
uint64_t shell_seen(uint64_t shell, uint8_t* out, size_t cap);

unsigned shell_door_rect(uint64_t shell, const char* key, float* out) {
  return shell_named(shell, (const uint8_t*)key, strlen(key), out, 4);
}

unsigned shell_door_find(uint64_t shell, const char* key, float* x, float* y) {
  float r[4];
  if (!shell_door_rect(shell, key, r)) return 0;
  *x = r[0] + r[2] / 2;
  *y = r[1] + r[3] / 2;
  return 1;
}

uint64_t shell_door_state(uint64_t shell, char* out, uint64_t cap) {
  uint64_t n = shell_said(shell, (uint8_t*)out, cap - 1);
  out[n] = 0;
  return n;
}

// Asked twice: with no room, for the length, and then with a byte more than that.
uint64_t shell_door_see(uint64_t shell, char* out, uint64_t cap) {
  uint8_t none;
  uint64_t n = shell_seen(shell, cap ? (uint8_t*)out : &none, cap ? cap - 1 : 0);
  if (cap) out[n < cap - 1 ? n : cap - 1] = 0;
  return n;
}
