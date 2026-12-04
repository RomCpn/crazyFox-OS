/*
 * Fenêtres ouvertes via wlr-foreign-toplevel-management (proposé par labwc).
 * Les événements Wayland arrivent par la file par défaut de GDK : aucune boucle à gérer.
 *
 * Licence : GPL-3.0-or-later
 */

#include "toplevels.h"
#include <gdk/wayland/gdkwayland.h>
#include <string.h>
#include "wlr-foreign-toplevel-management-unstable-v1-client-protocol.h"

typedef struct {
    guint id;
    struct zwlr_foreign_toplevel_handle_v1 *handle;
    char *title, *app_id;
    gboolean activated, minimized;
} Toplevel;

static struct {
    struct zwlr_foreign_toplevel_manager_v1 *manager;
    struct wl_seat *seat;
    GList *list; /* Toplevel*, dans l'ordre d'ouverture */
    guint next_id;
    guint idle;
    ToplevelsChanged changed;
    gpointer data;
    GCallback activated;
} st;

/* Plusieurs événements arrivent d'affilée : une seule notification par passage de boucle. */
static gboolean notify_idle(gpointer unused)
{
    st.idle = 0;
    char *json = toplevels_json();
    st.changed(json, st.data);
    g_free(json);
    return G_SOURCE_REMOVE;
}

static void schedule_notify(void)
{
    if (!st.idle)
        st.idle = g_idle_add(notify_idle, NULL);
}

void json_append_string(GString *out, const char *s)
{
    g_string_append_c(out, '"');
    for (const char *p = s ? s : ""; *p; p++) {
        switch (*p) {
        case '"': g_string_append(out, "\\\""); break;
        case '\\': g_string_append(out, "\\\\"); break;
        case '\n': g_string_append(out, "\\n"); break;
        case '\r': g_string_append(out, "\\r"); break;
        case '\t': g_string_append(out, "\\t"); break;
        default:
            if ((unsigned char)*p < 0x20)
                g_string_append_printf(out, "\\u%04x", *p);
            else
                g_string_append_c(out, *p);
        }
    }
    g_string_append_c(out, '"');
}

char *toplevels_json(void)
{
    GString *out = g_string_new("[");
    for (GList *l = st.list; l; l = l->next) {
        Toplevel *t = l->data;
        if (l != st.list)
            g_string_append_c(out, ',');
        g_string_append_printf(out, "{\"id\":%u,\"app_id\":", t->id);
        json_append_string(out, t->app_id);
        g_string_append(out, ",\"title\":");
        json_append_string(out, t->title);
        g_string_append_printf(out, ",\"activated\":%s,\"minimized\":%s}",
                               t->activated ? "true" : "false", t->minimized ? "true" : "false");
    }
    g_string_append_c(out, ']');
    return g_string_free(out, FALSE);
}

/* --- Événements d'une fenêtre --- */

static void on_title(void *data, struct zwlr_foreign_toplevel_handle_v1 *h, const char *title)
{
    Toplevel *t = data;
    g_free(t->title);
    t->title = g_strdup(title);
}

static void on_app_id(void *data, struct zwlr_foreign_toplevel_handle_v1 *h, const char *app_id)
{
    Toplevel *t = data;
    g_free(t->app_id);
    t->app_id = g_strdup(app_id);
}

static void on_output_enter(void *data, struct zwlr_foreign_toplevel_handle_v1 *h, struct wl_output *o) {}
static void on_output_leave(void *data, struct zwlr_foreign_toplevel_handle_v1 *h, struct wl_output *o) {}

static void on_state(void *data, struct zwlr_foreign_toplevel_handle_v1 *h, struct wl_array *states)
{
    Toplevel *t = data;
    gboolean was = t->activated;
    t->activated = t->minimized = FALSE;
    uint32_t *s;
    wl_array_for_each(s, states) {
        if (*s == ZWLR_FOREIGN_TOPLEVEL_HANDLE_V1_STATE_ACTIVATED)
            t->activated = TRUE;
        else if (*s == ZWLR_FOREIGN_TOPLEVEL_HANDLE_V1_STATE_MINIMIZED)
            t->minimized = TRUE;
    }
    if (t->activated && !was && st.activated)
        ((void (*)(void))st.activated)();
}

void toplevels_on_activated(GCallback callback)
{
    st.activated = callback;
}

static void on_done(void *data, struct zwlr_foreign_toplevel_handle_v1 *h)
{
    schedule_notify();
}

static void on_closed(void *data, struct zwlr_foreign_toplevel_handle_v1 *h)
{
    Toplevel *t = data;
    st.list = g_list_remove(st.list, t);
    zwlr_foreign_toplevel_handle_v1_destroy(t->handle);
    g_free(t->title);
    g_free(t->app_id);
    g_free(t);
    schedule_notify();
}

static void on_parent(void *data, struct zwlr_foreign_toplevel_handle_v1 *h,
                      struct zwlr_foreign_toplevel_handle_v1 *parent) {}

static const struct zwlr_foreign_toplevel_handle_v1_listener handle_listener = {
    .title = on_title,
    .app_id = on_app_id,
    .output_enter = on_output_enter,
    .output_leave = on_output_leave,
    .state = on_state,
    .done = on_done,
    .closed = on_closed,
    .parent = on_parent,
};

/* --- Gestionnaire --- */

static void on_toplevel(void *data, struct zwlr_foreign_toplevel_manager_v1 *m,
                        struct zwlr_foreign_toplevel_handle_v1 *handle)
{
    Toplevel *t = g_new0(Toplevel, 1);
    t->id = ++st.next_id;
    t->handle = handle;
    zwlr_foreign_toplevel_handle_v1_add_listener(handle, &handle_listener, t);
    st.list = g_list_append(st.list, t);
}

static void on_finished(void *data, struct zwlr_foreign_toplevel_manager_v1 *m)
{
    zwlr_foreign_toplevel_manager_v1_destroy(m);
    st.manager = NULL;
}

static const struct zwlr_foreign_toplevel_manager_v1_listener manager_listener = {
    .toplevel = on_toplevel,
    .finished = on_finished,
};

static void on_global(void *data, struct wl_registry *reg, uint32_t name, const char *iface, uint32_t version)
{
    if (strcmp(iface, zwlr_foreign_toplevel_manager_v1_interface.name) == 0 && !st.manager) {
        st.manager = wl_registry_bind(reg, name, &zwlr_foreign_toplevel_manager_v1_interface, MIN(version, 3));
        zwlr_foreign_toplevel_manager_v1_add_listener(st.manager, &manager_listener, NULL);
    }
}

static void on_global_remove(void *data, struct wl_registry *reg, uint32_t name) {}

static const struct wl_registry_listener registry_listener = {
    .global = on_global,
    .global_remove = on_global_remove,
};

gboolean toplevels_init(GdkDisplay *display, ToplevelsChanged changed, gpointer data)
{
    if (!GDK_IS_WAYLAND_DISPLAY(display))
        return FALSE;
    st.changed = changed;
    st.data = data;
    struct wl_display *wl = gdk_wayland_display_get_wl_display(display);
    st.seat = gdk_wayland_seat_get_wl_seat(gdk_display_get_default_seat(display));
    struct wl_registry *reg = wl_display_get_registry(wl);
    wl_registry_add_listener(reg, &registry_listener, NULL);
    wl_display_roundtrip(wl);
    if (!st.manager)
        g_message("le compositeur ne propose pas wlr-foreign-toplevel : pas de fenêtres dans le dock");
    return st.manager != NULL;
}

void toplevels_action(guint id, const char *action)
{
    Toplevel *t = NULL;
    for (GList *l = st.list; l && !t; l = l->next)
        if (((Toplevel *)l->data)->id == id)
            t = l->data;
    if (!t)
        return;

    if (g_strcmp0(action, "toggle") == 0)
        action = t->activated && !t->minimized ? "minimize" : "activate";

    if (g_strcmp0(action, "activate") == 0) {
        if (t->minimized)
            zwlr_foreign_toplevel_handle_v1_unset_minimized(t->handle);
        if (st.seat)
            zwlr_foreign_toplevel_handle_v1_activate(t->handle, st.seat);
    } else if (g_strcmp0(action, "minimize") == 0) {
        zwlr_foreign_toplevel_handle_v1_set_minimized(t->handle);
    } else if (g_strcmp0(action, "close") == 0) {
        zwlr_foreign_toplevel_handle_v1_close(t->handle);
    }
}
