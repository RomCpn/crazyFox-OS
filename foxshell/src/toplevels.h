/* Fenêtres ouvertes (protocole wlr-foreign-toplevel) — pour le dock. Licence : GPL-3.0-or-later */
#pragma once
#include <gtk/gtk.h>

typedef void (*ToplevelsChanged)(const char *json, gpointer data);

/* Renvoie FALSE si le compositeur ne propose pas le protocole. */
gboolean toplevels_init(GdkDisplay *display, ToplevelsChanged changed, gpointer data);

/* Appelé quand une fenêtre devient active (clic sur une fenêtre, ouverture d'une application). */
void toplevels_on_activated(GCallback callback);

/* Liste courante en JSON : [{"id":1,"app_id":"thunar","title":"…","activated":true,"minimized":false}] */
char *toplevels_json(void);

/* action : activate, minimize, toggle (clic sur le dock), close */
void toplevels_action(guint id, const char *action);

/* Ajoute une chaîne JSON échappée (avec guillemets). */
void json_append_string(GString *out, const char *s);
