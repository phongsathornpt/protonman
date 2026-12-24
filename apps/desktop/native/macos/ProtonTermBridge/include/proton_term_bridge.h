#ifndef PROTON_TERM_BRIDGE_H
#define PROTON_TERM_BRIDGE_H

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

typedef struct {
    uint32_t bg;
    uint32_t fg;
    uint32_t cursor;
    uint32_t selection;
    uint32_t ansi[16];
} pt_theme_t;

typedef void (*pt_input_cb)(uintptr_t ctx_id, const char *term_id, const uint8_t *data, size_t len);
typedef void (*pt_resize_cb)(uintptr_t ctx_id, const char *term_id, int32_t cols, int32_t rows);
typedef void (*pt_shortcut_cb)(uintptr_t ctx_id, int32_t shortcut_id);

void *pt_create(
    void *ns_window_ptr,
    uintptr_t ctx_id,
    pt_input_cb on_input,
    pt_resize_cb on_resize,
    pt_shortcut_cb on_shortcut
);
void pt_destroy(void *handle);
void pt_set_visible(void *handle, bool visible);
void pt_set_frame(void *handle, double x, double y, double width, double height);
void pt_select_session(void *handle, const char *term_id);
void pt_close_session(void *handle, const char *term_id);
void pt_feed_bytes(void *handle, const char *term_id, const uint8_t *data, size_t len);
void pt_clear(void *handle, const char *term_id);
void pt_set_theme(void *handle, const uint32_t *colors, size_t count);
void pt_focus(void *handle, const char *term_id);
bool pt_has_session(void *handle, const char *term_id);

#ifdef __cplusplus
}
#endif

#endif
