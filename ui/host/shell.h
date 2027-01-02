#pragma once
// exports.blood, as both hosts call it: the Mac's (mac/host.h) and Linux's and Windows' (embed/host.c). Each had its own copy,
// and one that changed on the Mac alone left the others reading the old numbers.
#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

uint64_t shell_open(uint64_t surface, float w, float h, const uint8_t* fonts, size_t n, bool still, bool night, bool fresh, const uint8_t* root, size_t root_n);
void shell_about(uint64_t shell, const uint8_t* engine, size_t engine_n, const uint8_t* browser, size_t browser_n);
void shell_called(uint64_t shell, const uint8_t* name, size_t n, bool is_private);
void shell_again(uint64_t shell, bool stays);
void shell_dusk(uint64_t shell, bool night);
void shell_bars(uint64_t shell, bool stay);
void shell_unseen(uint64_t shell, bool unseen);
void shell_away(uint64_t shell, bool away);
void shell_under(uint64_t shell, bool under);
void shell_full(uint64_t shell, bool full);
void shell_ends(uint64_t shell, bool large);
void shell_tools(uint64_t shell, float w);
void shell_close(uint64_t shell);
bool shell_aim(uint64_t shell, const uint8_t* url, size_t url_n, const uint8_t* token, size_t token_n, const uint8_t* app, size_t app_n);
int32_t shell_bell(uint64_t shell);
// What `shell_step` fills: 1 for a dark theme, what tints the ground under ours (linear r, g, b and how much of it covers), and
// a space's further ground (live.blood `ground`). `n` is
// how many floats there are.
typedef struct { float dark, tint[4], ground[8]; } ShellLook;
#define SHELL_LOOK (sizeof(ShellLook) / sizeof(float))
double shell_step(uint64_t shell, ShellLook* look, size_t n);
// A tab's page as `shell_web_pages` tells it (live.blood `web_pages`): its slot, the tab's number, -1 for the active one, where
// it shows, its corners, how wide it is laid out, 0 when just as wide, and 1 for the one in use. `n` is how many doubles there are.
typedef struct { double slot, tab, x, y, w, h, round, wide, used; } ShellPage;
enum { SHELL_PAGE_ROW = sizeof(ShellPage) / sizeof(double), SHELL_PAGES_MOST = 64 };
uint64_t shell_web_pages(uint64_t shell, ShellPage* out, size_t n);
bool shell_present(uint64_t shell);
bool shell_moving(uint64_t shell);
uint32_t shell_at(uint64_t shell, float x, float y);
uint32_t shell_keys(uint64_t shell);  // a page's slot, 0 for ours
enum { SHELL_SLOT_PAGE = 1, SHELL_SLOT_PAGES = 256, SHELL_SLOT_PAGES_END = 512 };  // kit is_page; the other slots are IntraPages'
bool shell_private(uint64_t shell);
bool shell_chord(uint64_t shell, int32_t key, uint32_t mods, bool repeat, bool run);
int64_t shell_menu_key(uint64_t shell, int64_t tag, bool runs, int32_t key, uint32_t mods);
int64_t shell_menu_item(uint32_t at);
int64_t shell_menu_after(int64_t tag);
uint64_t shell_menu_title(int64_t tag, uint8_t* out, size_t n);
bool shell_menu_ours(int64_t tag);
bool shell_menu(uint64_t shell, int64_t tag, bool run);
bool shell_page_pressed(uint64_t shell, float x, float y);
bool shell_page_took(uint64_t shell, uint32_t slot);
// edge_panel.blood: a link is held over the window, how wide a side is asked about, and a press let go; whether that needs a step.
bool shell_carried(uint64_t shell, float x, float y, bool over, const uint8_t* link, uint64_t n);
bool shell_let_in(uint64_t shell);
float shell_edge(uint64_t shell);
bool shell_released(uint64_t shell, float x, float y);
void shell_page_used(uint64_t shell);
bool shell_tab(uint64_t shell, bool back);
bool shell_let_go(uint64_t shell);
bool shell_pages(uint64_t shell);
uint32_t shell_wants(uint64_t shell);
bool shell_carries(uint64_t shell);
enum { SHELL_WEB_ROW = 15 };  // live.blood WEB_ROW
uint64_t shell_webs(uint64_t shell, double* out, size_t n);
uint64_t shell_web_page(uint64_t shell, uint32_t slot, uint8_t* out, size_t n);
void shell_web_says(uint64_t shell, uint32_t slot, double tall);
// The page of `slot` says what the person would send.
void shell_web_answers(uint64_t shell, uint32_t slot, const uint8_t* words, size_t n);
uint64_t shell_sites(uint64_t shell, double* out, size_t n);
uint64_t shell_site_url(uint64_t shell, uint32_t slot, uint8_t* out, size_t n);
enum { SHELL_SITE_ELSEWHERE = 1, SHELL_SITE_SILENT };  // web.blood NoSite
void shell_site_says(uint64_t shell, uint32_t slot, uint32_t what);
void shell_site_went(uint64_t shell, uint32_t slot, const uint8_t* url, size_t n);
uint64_t shell_apps(uint64_t shell, double* out, size_t n);
uint64_t shell_app_page(uint64_t shell, uint32_t slot, uint8_t* out, size_t n);
enum { SHELL_APP_CAME = 1, SHELL_APP_FAILED, SHELL_APP_STOPPED };  // app.blood AppIs
void shell_app_is(uint64_t shell, uint32_t slot, uint32_t what);
// `pressed`: the person just pressed in it. Answers whether that press was used up.
bool shell_app_says(uint64_t shell, uint32_t slot, const uint8_t* json, size_t n, bool pressed);
// What is next to be told to an app, 0 when nothing is. It is taken when `out` has room for it.
uint64_t shell_app_word(uint64_t shell, uint32_t* slot, uint8_t* out, size_t n);
size_t shell_link(uint64_t shell, uint8_t* out, size_t n);
void shell_gives(uint64_t shell, uint32_t what, const uint8_t* json, size_t n);

enum { SHELL_AT_PAGE, SHELL_AT_OURS, SHELL_AT_STRIP };      // live.blood AT_*
enum { SHELL_FILES_NONE, SHELL_FILES_PICK, SHELL_FILES_PASTE, SHELL_FILES_OVER, SHELL_FILES_OUT, SHELL_FILES_DROP, SHELL_FILES_LINK, SHELL_FILES_SHOW, SHELL_FILES_SAVE, SHELL_FILES_COPY_PICTURE, SHELL_FILES_COPY_FILE, SHELL_FILES_CARRY, SHELL_FILES_TRASH, SHELL_FILES_BACK, SHELL_FILES_FOLDER, SHELL_FILES_MINIMIZE, SHELL_FILES_MAXIMIZE, SHELL_FILES_CLOSE, SHELL_FILES_FRONT };  // files.blood
