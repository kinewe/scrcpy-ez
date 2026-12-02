#include "common.h"

#include <assert.h>

#include "window_geometry.h"

static void
test_initial_and_programmatic_ignored(void) {
    struct sc_window_geometry_tracker t;
    sc_window_geometry_init(&t, true, true);

    sc_tick now = SC_TICK_FROM_SEC(10);
    sc_window_geometry_on_shown(&t, (struct sc_size) {1280, 720},
                                (struct sc_point) {200, 120}, now);

    // Queued resize/move matching initial window must be ignored
    sc_window_geometry_on_window_resized(&t, (struct sc_size) {1280, 720},
                                         true, now + SC_TICK_FROM_MS(10));
    assert(!t.user_resize_pending);
    assert(!sc_window_geometry_on_window_moved(&t, (struct sc_point) {200, 120},
                                               true, now + SC_TICK_FROM_MS(10)));

    // Programmatic resize (e.g. app rotation) must not trigger user write-back
    sc_window_geometry_note_programmatic_resize(&t, (struct sc_size) {720, 1280},
                                                now + SC_TICK_FROM_MS(50));
    sc_window_geometry_on_window_resized(&t, (struct sc_size) {720, 1280},
                                         true, now + SC_TICK_FROM_MS(80));
    assert(!t.user_resize_pending);

    struct sc_size out_size = {0, 0};
    struct sc_point out_pos = {0, 0};
    assert(!sc_window_geometry_on_frame_size_applied(
        &t, (struct sc_size) {720, 1280}, (struct sc_point) {200, 120},
        true, now + SC_TICK_FROM_MS(100), &out_size, &out_pos));
}

static void
test_flex_drag_resize_and_pipelining(void) {
    struct sc_window_geometry_tracker t;
    sc_window_geometry_init(&t, true, true);

    sc_tick now = SC_TICK_FROM_SEC(10);
    sc_window_geometry_on_shown(&t, (struct sc_size) {1280, 720},
                                (struct sc_point) {100, 80}, now);

    // Dragging top-left changes both position and size
    assert(sc_window_geometry_on_window_moved(&t, (struct sc_point) {140, 90},
                                              true, now + SC_TICK_FROM_MS(50)));
    sc_window_geometry_on_window_resized(&t, (struct sc_size) {1050, 1080},
                                         true, now + SC_TICK_FROM_MS(50));
    // User continues dragging before first resized frame arrives
    sc_window_geometry_on_window_resized(&t, (struct sc_size) {963, 1081},
                                         true, now + SC_TICK_FROM_MS(90));

    // Intermediate frame arrives -> reports it, keeps pending for latest target
    struct sc_size out_size = {0, 0};
    struct sc_point out_pos = {0, 0};
    assert(sc_window_geometry_on_frame_size_applied(
        &t, (struct sc_size) {1048, 1080}, (struct sc_point) {140, 90},
        true, now + SC_TICK_FROM_MS(110), &out_size, &out_pos));
    assert(out_size.width == 1048 && out_size.height == 1080);
    assert(out_pos.x == 140 && out_pos.y == 90);
    assert(t.user_resize_pending);
    assert(!t.user_move_pending);

    // Final aligned frame arrives -> reports and clears pending
    assert(sc_window_geometry_on_frame_size_applied(
        &t, (struct sc_size) {960, 1080}, (struct sc_point) {140, 90},
        true, now + SC_TICK_FROM_MS(190), &out_size, &out_pos));
    assert(out_size.width == 960 && out_size.height == 1080);
    assert(!t.user_resize_pending);

    // Subsequent app rotation does not falsely report
    assert(!sc_window_geometry_on_frame_size_applied(
        &t, (struct sc_size) {1080, 960}, (struct sc_point) {140, 90},
        true, now + SC_TICK_FROM_MS(400), &out_size, &out_pos));
}

static void
test_non_windowed_and_restore_ignored(void) {
    struct sc_window_geometry_tracker t;
    sc_window_geometry_init(&t, true, true);

    sc_tick now = SC_TICK_FROM_SEC(10);
    sc_window_geometry_on_shown(&t, (struct sc_size) {900, 1200},
                                (struct sc_point) {300, 150}, now);

    // Maximized / fullscreen events (windowed == false) are ignored
    sc_window_geometry_on_window_resized(&t, (struct sc_size) {1920, 1080},
                                         false, now + SC_TICK_FROM_MS(100));
    assert(!sc_window_geometry_on_window_moved(&t, (struct sc_point) {0, 0},
                                               false, now + SC_TICK_FROM_MS(100)));
    assert(!t.user_resize_pending);
    assert(!t.user_move_pending);

    // Restoring back to original windowed size/pos must not trigger write-back
    sc_window_geometry_on_window_resized(&t, (struct sc_size) {900, 1200},
                                         true, now + SC_TICK_FROM_MS(500));
    assert(!sc_window_geometry_on_window_moved(&t, (struct sc_point) {300, 150},
                                               true, now + SC_TICK_FROM_MS(500)));
    assert(!t.user_resize_pending);
    assert(!t.user_move_pending);
}

static void
test_move_debounce_negative_coords_and_quit_flush(void) {
    struct sc_window_geometry_tracker t;
    // Non-flex secondary window still reports moves, never resizes
    sc_window_geometry_init(&t, false, true);

    sc_tick now = SC_TICK_FROM_SEC(20);
    sc_window_geometry_on_shown(&t, (struct sc_size) {800, 1200},
                                (struct sc_point) {100, 100}, now);

    sc_window_geometry_on_window_resized(&t, (struct sc_size) {900, 1200},
                                         true, now + SC_TICK_FROM_MS(10));
    assert(!t.user_resize_pending);

    // Move to secondary monitor on the left (negative X)
    assert(sc_window_geometry_on_window_moved(&t, (struct sc_point) {-1200, 150},
                                              true, now + SC_TICK_FROM_MS(50)));
    struct sc_point out_pos = {0, 0};
    assert(!sc_window_geometry_take_move_report(
        &t, now + SC_TICK_FROM_MS(200), false, &out_pos));
    assert(sc_window_geometry_take_move_report(
        &t, now + SC_TICK_FROM_MS(360), false, &out_pos));
    assert(out_pos.x == -1200 && out_pos.y == 150);
    assert(!t.user_move_pending);

    // Quick move immediately followed by quit flushes forcibly
    assert(sc_window_geometry_on_window_moved(&t, (struct sc_point) {0, 0},
                                              true, now + SC_TICK_FROM_MS(400)));
    assert(sc_window_geometry_take_move_report(
        &t, now + SC_TICK_FROM_MS(420), true, &out_pos));
    assert(out_pos.x == 0 && out_pos.y == 0);
}

static void
test_main_display_never_reports(void) {
    struct sc_window_geometry_tracker t;
    sc_window_geometry_init(&t, true, false);

    sc_tick now = SC_TICK_FROM_SEC(10);
    sc_window_geometry_on_shown(&t, (struct sc_size) {1280, 720},
                                (struct sc_point) {100, 100}, now);
    sc_window_geometry_on_window_resized(&t, (struct sc_size) {900, 700},
                                         true, now + SC_TICK_FROM_MS(50));
    assert(!sc_window_geometry_on_window_moved(&t, (struct sc_point) {400, 300},
                                               true, now + SC_TICK_FROM_MS(50)));
    assert(!t.user_resize_pending);
    assert(!t.user_move_pending);
}

static void
test_quit_flushes_pending_flex_resize(void) {
    struct sc_window_geometry_tracker t;
    sc_window_geometry_init(&t, true, true);

    sc_tick now = SC_TICK_FROM_SEC(10);
    sc_window_geometry_on_shown(&t, (struct sc_size) {1280, 720},
                                (struct sc_point) {100, 100}, now);
    assert(sc_window_geometry_on_window_moved(&t, (struct sc_point) {240, 180},
                                              true, now + SC_TICK_FROM_MS(20)));
    sc_window_geometry_on_window_resized(&t, (struct sc_size) {1000, 900},
                                         true, now + SC_TICK_FROM_MS(20));

    struct sc_size out_size = {0, 0};
    struct sc_point out_pos = {0, 0};
    assert(sc_window_geometry_take_pending_resize_on_quit(&t, &out_size, &out_pos));
    assert(out_size.width == 1000 && out_size.height == 900);
    assert(out_pos.x == 240 && out_pos.y == 180);
    assert(!t.user_resize_pending && !t.user_move_pending);
}

int
main(void) {
    test_initial_and_programmatic_ignored();
    test_flex_drag_resize_and_pipelining();
    test_non_windowed_and_restore_ignored();
    test_move_debounce_negative_coords_and_quit_flush();
    test_main_display_never_reports();
    test_quit_flushes_pending_flex_resize();
    return 0;
}
