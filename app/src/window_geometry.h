#ifndef SC_WINDOW_GEOMETRY_H
#define SC_WINDOW_GEOMETRY_H

#include <stdbool.h>
#include <stdint.h>

#include "coords.h"
#include "util/tick.h"

#define SC_WINDOW_GEOMETRY_PROGRAMMATIC_GRACE_MS 3000
#define SC_WINDOW_GEOMETRY_RESIZE_TTL_MS 2000
#define SC_WINDOW_GEOMETRY_MOVE_DEBOUNCE_MS 300
#define SC_WINDOW_GEOMETRY_ALIGN_TOLERANCE 16

struct sc_window_geometry_tracker {
    bool initialized;
    bool flex_display;
    bool report_enabled;

    struct sc_size programmatic_size;
    sc_tick programmatic_size_until;
    struct sc_size last_windowed_size;
    struct sc_point last_known_pos;

    bool user_resize_pending;
    struct sc_size user_resize_requested;
    sc_tick user_resize_until;

    bool user_move_pending;
    struct sc_point user_move_pos;
    sc_tick user_move_deadline;
};

static inline void
sc_window_geometry_init(struct sc_window_geometry_tracker *t,
                        bool flex_display, bool report_enabled) {
    *t = (struct sc_window_geometry_tracker) {
        .flex_display = flex_display,
        .report_enabled = report_enabled,
    };
}

static inline void
sc_window_geometry_on_shown(struct sc_window_geometry_tracker *t,
                            struct sc_size size, struct sc_point pos,
                            sc_tick now) {
    t->initialized = true;
    t->programmatic_size = size;
    t->programmatic_size_until =
        now + SC_TICK_FROM_MS(SC_WINDOW_GEOMETRY_PROGRAMMATIC_GRACE_MS);
    t->last_windowed_size = size;
    t->last_known_pos = pos;
    t->user_resize_pending = false;
    t->user_move_pending = false;
}

static inline void
sc_window_geometry_note_programmatic_resize(
        struct sc_window_geometry_tracker *t, struct sc_size size,
        sc_tick now) {
    t->programmatic_size = size;
    t->programmatic_size_until =
        now + SC_TICK_FROM_MS(SC_WINDOW_GEOMETRY_PROGRAMMATIC_GRACE_MS);
    t->last_windowed_size = size;
}

static inline void
sc_window_geometry_note_programmatic_move(struct sc_window_geometry_tracker *t,
                                          struct sc_point pos) {
    t->last_known_pos = pos;
}

static inline void
sc_window_geometry_on_window_resized(struct sc_window_geometry_tracker *t,
                                     struct sc_size size, bool windowed,
                                     sc_tick now) {
    if (!t->initialized || !t->report_enabled || !t->flex_display || !windowed
            || !size.width || !size.height) {
        return;
    }

    if (t->programmatic_size_until && now >= t->programmatic_size_until) {
        t->programmatic_size_until = 0;
    }
    if (t->programmatic_size_until
            && t->programmatic_size.width == size.width
            && t->programmatic_size.height == size.height) {
        t->programmatic_size_until = 0;
        return;
    }
    if (size.width == t->last_windowed_size.width
            && size.height == t->last_windowed_size.height) {
        return;
    }

    t->last_windowed_size = size;
    t->user_resize_pending = true;
    t->user_resize_requested = size;
    t->user_resize_until =
        now + SC_TICK_FROM_MS(SC_WINDOW_GEOMETRY_RESIZE_TTL_MS);
}

static inline bool
sc_window_geometry_on_window_moved(struct sc_window_geometry_tracker *t,
                                   struct sc_point pos, bool windowed,
                                   sc_tick now) {
    if (!t->initialized || !t->report_enabled || !windowed) {
        return false;
    }

    if (pos.x == t->last_known_pos.x && pos.y == t->last_known_pos.y) {
        return false;
    }

    t->last_known_pos = pos;
    t->user_move_pending = true;
    t->user_move_pos = pos;
    t->user_move_deadline =
        now + SC_TICK_FROM_MS(SC_WINDOW_GEOMETRY_MOVE_DEBOUNCE_MS);
    return true;
}

static inline bool
sc_window_geometry_on_frame_size_applied(struct sc_window_geometry_tracker *t,
                                         struct sc_size content_size,
                                         struct sc_point pos, bool windowed,
                                         sc_tick now,
                                         struct sc_size *out_size,
                                         struct sc_point *out_pos) {
    if (!t->initialized || !t->report_enabled || !t->flex_display || !windowed
            || !t->user_resize_pending
            || !content_size.width || !content_size.height) {
        return false;
    }

    if (now > t->user_resize_until) {
        t->user_resize_pending = false;
        return false;
    }

    t->last_known_pos = pos;
    t->user_move_pending = false;

    int32_t dw = (int32_t) content_size.width
               - (int32_t) t->user_resize_requested.width;
    int32_t dh = (int32_t) content_size.height
               - (int32_t) t->user_resize_requested.height;
    if (dw < 0) {
        dw = -dw;
    }
    if (dh < 0) {
        dh = -dh;
    }
    if (dw <= SC_WINDOW_GEOMETRY_ALIGN_TOLERANCE
            && dh <= SC_WINDOW_GEOMETRY_ALIGN_TOLERANCE) {
        t->user_resize_pending = false;
    }

    *out_size = content_size;
    *out_pos = pos;
    return true;
}

static inline bool
sc_window_geometry_take_move_report(struct sc_window_geometry_tracker *t,
                                    sc_tick now, bool force,
                                    struct sc_point *out_pos) {
    if (!t->initialized || !t->report_enabled || !t->user_move_pending) {
        return false;
    }
    if (!force && now < t->user_move_deadline) {
        return false;
    }

    t->user_move_pending = false;
    *out_pos = t->user_move_pos;
    return true;
}

static inline bool
sc_window_geometry_take_pending_resize_on_quit(
        struct sc_window_geometry_tracker *t, struct sc_size *out_size,
        struct sc_point *out_pos) {
    if (!t->initialized || !t->report_enabled || !t->flex_display
            || !t->user_resize_pending
            || !t->user_resize_requested.width
            || !t->user_resize_requested.height) {
        return false;
    }

    t->user_resize_pending = false;
    t->user_move_pending = false;
    *out_size = t->user_resize_requested;
    *out_pos = t->last_known_pos;
    return true;
}

#endif
