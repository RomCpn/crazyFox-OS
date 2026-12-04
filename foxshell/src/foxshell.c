/*
 * foxshell - hôte des surfaces web de CrazyFox.
 *
 * Affiche le shell HTML/CSS/JS dans des surfaces Wayland (layer-shell) :
 * bureau, dock, lanceur, centre de contrôle, plus des fenêtres normales (réglages).
 * Suit aussi les fenêtres ouvertes (toplevels.c) pour le dock.
 *
 *   crazyfox://os/<fichier>  → fichiers du shell (lecture seule)
 *   crazyfox://os/api/...    → relayé vers foxd par son socket Unix
 *
 * Une seule instance : « foxshell --toggle control-center » pilote l'instance
 * déjà lancée (pratique pour les raccourcis clavier de labwc).
 *
 * Licence : GPL-3.0-or-later
 */

#include <errno.h>
#include <gtk/gtk.h>
#include <malloc.h>
#include <gtk4-layer-shell.h>
#include <webkit/webkit.h>
#include <libsoup/soup.h>
#include <gio/gunixsocketaddress.h>
#include <string.h>
#include "toplevels.h"
#include "greeter.h"

#define APP_ID "org.crazyfox.Shell"
#define ORIGIN "crazyfox://os"
#define CSP "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; " \
            "script-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; " \
            "form-action 'none'; frame-src 'none'; frame-ancestors 'none'"
/* Corps des requêtes vers foxd : JSON, photo de compte (PNG en base64) et profil VPN compris. */
#define MAX_BODY (1024 * 1024)
/* Un clic sur le dock juste après une fermeture automatique ne doit pas rouvrir le panneau. */
#define REOPEN_GUARD_US (250 * 1000)

typedef struct {
    const char *name;
    gboolean layer;                 /* surface layer-shell, sinon fenêtre normale */
    GtkLayerShellLayer layer_kind;
    gboolean anchor[4];             /* gauche, droite, haut, bas */
    int width, height;              /* 0 = selon les ancres */
    int exclusive;                  /* zone réservée (-1 : passer sous les autres) */
    GtkLayerShellKeyboardMode keyboard;
    int margin_left, margin_right, margin_top, margin_bottom;
    gboolean transparent;
    gboolean autohide;              /* se ferme quand il perd le focus */
    gboolean preload;               /* créée cachée au démarrage : ouverture instantanée */

    GtkWindow *win;
    WebKitWebView *view;
    gboolean was_active;
    gint64 hidden_at;
    int content_height;             /* hauteur du contenu signalée par la page (0 = inconnue) */
    char *fragment;                 /* partie de la page demandée à l'ouverture (« settings#updates ») */
    gint64 created_at;              /* création de la vue (mesure du temps de chargement) */
} Surface;

#define ANCHOR(l, r, t, b) .anchor = { l, r, t, b }

/* Les panneaux ancrés en bas sont déjà placés au-dessus de la zone réservée par le dock
 * (exclusive zone) : leur marge du bas ne doit pas rajouter la hauteur du dock. */

static Surface surfaces[] = {
    { .name = "desktop", .layer = TRUE, .layer_kind = GTK_LAYER_SHELL_LAYER_BACKGROUND,
      ANCHOR(TRUE, TRUE, TRUE, TRUE), .exclusive = -1,
      .keyboard = GTK_LAYER_SHELL_KEYBOARD_MODE_NONE },
    { .name = "dock", .layer = TRUE, .layer_kind = GTK_LAYER_SHELL_LAYER_TOP,
      ANCHOR(TRUE, TRUE, FALSE, TRUE), .height = 76, .exclusive = 76,
      .keyboard = GTK_LAYER_SHELL_KEYBOARD_MODE_ON_DEMAND, .transparent = TRUE },
    /* Créé à la première ouverture (0,1 à 0,5 s), pas préchargé : environ 7 Mo de moins (mesures du 17/10).
     * Les bulles et l'OSD restent préchargés : déclenchés par un événement ou une touche, une vue créée à ce
     * moment-là arriverait trop tard (première bulle, premier appui perdus, Orca compris). */
    { .name = "control-center", .layer = TRUE, .layer_kind = GTK_LAYER_SHELL_LAYER_OVERLAY,
      ANCHOR(FALSE, TRUE, FALSE, TRUE), .width = 400, .height = 620,
      .keyboard = GTK_LAYER_SHELL_KEYBOARD_MODE_ON_DEMAND,
      .margin_right = 12, .margin_bottom = 8, .transparent = TRUE, .autohide = TRUE },
    /* Calendrier : clic sur l'heure de la barre, au même coin que le centre de contrôle. */
    { .name = "calendar", .layer = TRUE, .layer_kind = GTK_LAYER_SHELL_LAYER_OVERLAY,
      ANCHOR(FALSE, TRUE, FALSE, TRUE), .width = 400, .height = 640,
      .keyboard = GTK_LAYER_SHELL_KEYBOARD_MODE_ON_DEMAND,
      .margin_right = 12, .margin_bottom = 8, .transparent = TRUE, .autohide = TRUE },
    { .name = "notifications", .layer = TRUE, .layer_kind = GTK_LAYER_SHELL_LAYER_OVERLAY,
      /* Hauteur fixe (la changer fige WebKit) : assez pour une bulle à quatre lignes de texte, même agrandi ;
       * transparente, la bulle collée en haut, seule la bulle capte les clics. */
      ANCHOR(FALSE, TRUE, TRUE, FALSE), .width = 384, .height = 300,
      .keyboard = GTK_LAYER_SHELL_KEYBOARD_MODE_NONE, /* une bulle ne vole jamais le clavier */
      .margin_right = 12, .margin_top = 12, .transparent = TRUE, .preload = TRUE },
    /* Centre de notifications : toute la hauteur à droite, au-dessus de la barre. Ouvert rarement :
     * créé à la première ouverture (pas de vue web de plus en mémoire avant). */
    { .name = "notification-center", .layer = TRUE, .layer_kind = GTK_LAYER_SHELL_LAYER_OVERLAY,
      ANCHOR(FALSE, TRUE, TRUE, TRUE), .width = 400,
      .keyboard = GTK_LAYER_SHELL_KEYBOARD_MODE_ON_DEMAND,
      .margin_right = 12, .margin_top = 12, .margin_bottom = 8, .transparent = TRUE, .autohide = TRUE },
    { .name = "osd", .layer = TRUE, .layer_kind = GTK_LAYER_SHELL_LAYER_OVERLAY,
      ANCHOR(FALSE, FALSE, FALSE, TRUE), .width = 420, .height = 64, /* centré en bas */
      .keyboard = GTK_LAYER_SHELL_KEYBOARD_MODE_NONE,
      .margin_bottom = 24, .transparent = TRUE, .preload = TRUE },
    /* Centré au-dessus de la barre flottante ; en mode léger, accroché à gauche (voir plus bas). */
    { .name = "launcher", .layer = TRUE, .layer_kind = GTK_LAYER_SHELL_LAYER_OVERLAY,
      ANCHOR(FALSE, FALSE, FALSE, TRUE), .width = 640, .height = 540,
      /* À la demande (et non exclusif) : labwc lui donne le clavier à l'ouverture, et un clic ailleurs
       * le lui retire, ce qui le referme (autohide). En exclusif, il restait ouvert par-dessus. */
      .keyboard = GTK_LAYER_SHELL_KEYBOARD_MODE_ON_DEMAND,
      .margin_left = 12, .margin_bottom = 8, .transparent = TRUE, .autohide = TRUE, .preload = TRUE },
    /* Enregistrement de l'écran : décompte, masque autour de la zone filmée, durée et bouton Arrêter. Tout
     * l'écran, sans clavier ; seule la zone signalée par la page (input-rect) capte les clics. */
    { .name = "capture", .layer = TRUE, .layer_kind = GTK_LAYER_SHELL_LAYER_OVERLAY,
      ANCHOR(TRUE, TRUE, TRUE, TRUE), .exclusive = -1,
      .keyboard = GTK_LAYER_SHELL_KEYBOARD_MODE_NONE, .transparent = TRUE },
    { .name = "power", .layer = TRUE, .layer_kind = GTK_LAYER_SHELL_LAYER_OVERLAY, /* extinction : tout l'écran */
      ANCHOR(TRUE, TRUE, TRUE, TRUE), .exclusive = -1,
      .keyboard = GTK_LAYER_SHELL_KEYBOARD_MODE_EXCLUSIVE, .transparent = TRUE },
    { .name = "auth", .layer = TRUE, .layer_kind = GTK_LAYER_SHELL_LAYER_OVERLAY, /* mot de passe administrateur (agent polkit) */
      ANCHOR(TRUE, TRUE, TRUE, TRUE), .exclusive = -1,
      .keyboard = GTK_LAYER_SHELL_KEYBOARD_MODE_EXCLUSIVE, .transparent = TRUE },
    { .name = "settings", .width = 960, .height = 640 },
    { .name = "store", .width = 1000, .height = 680 },   /* logithèque */
    { .name = "library", .width = 1000, .height = 680 }, /* bibliothèque hors ligne */
    { .name = "assistant", .width = 1000, .height = 720 }, /* assistant IA local */
    { .name = "copy-torrents", .width = 960, .height = 720 }, /* utilitaire torrent (copie vers un autre PC) */
    { .name = "tasks", .width = 820, .height = 640 }, /* gestionnaire de tâches (Ctrl+Maj+Échap) */
    { .name = "tools", .width = 820, .height = 680 },
    { .name = "agenda", .width = 1100, .height = 760 }, /* agenda personnel (Documents/Agenda/agenda.ics) */ /* petits outils : calculatrice, chronomètre, QR code… */
    { .name = "greeter", .width = 1280, .height = 800 }, /* écran de connexion (plein écran) */
    { .name = "welcome", .width = 1280, .height = 800 }, /* accueil du premier démarrage (plein écran) */
    { .name = "installer", .width = 1280, .height = 800 }, /* installation depuis le live (plein écran) */
};

static struct {
    char *shell_dir;
    char *socket;
    gboolean dev;
    gboolean no_gpu;
    gboolean no_layer;
    gboolean greeter;
    char *start;
} opt;

static GtkApplication *app;
static gint64 started_at;
static SoupSession *foxd;
static WebKitWebView *first_view;
static WebKitWebContext *web_ctx;
static WebKitUserContentManager *content;

static Surface *find_surface(const char *name)
{
    for (guint i = 0; i < G_N_ELEMENTS(surfaces); i++)
        if (g_strcmp0(surfaces[i].name, name) == 0)
            return &surfaces[i];
    return NULL;
}

static gboolean surface_visible(Surface *s)
{
    return s->win && gtk_widget_get_visible(GTK_WIDGET(s->win));
}

/* Prévient le dock (et les autres surfaces) qu'un panneau s'ouvre ou se ferme. */
static void broadcast_surface(Surface *s, gboolean open)
{
    char *js = g_strdup_printf(
        "dispatchEvent(new CustomEvent('fx-surface',{detail:{surface:'%s',open:%s}}))",
        s->name, open ? "true" : "false");
    /* La surface elle-même est prévenue aussi (le lanceur se réinitialise à l'ouverture). */
    for (guint i = 0; i < G_N_ELEMENTS(surfaces); i++)
        if (surfaces[i].view)
            webkit_web_view_evaluate_javascript(surfaces[i].view, js, -1, NULL, NULL, NULL, NULL, NULL);
    g_free(js);
}

/* ------------------------------------------------------------------------ */
/* Schéma crazyfox:// : fichiers du shell                                   */
/* ------------------------------------------------------------------------ */

static const char *mime_for(const char *path)
{
    static const struct { const char *ext, *mime; } types[] = {
        { ".html", "text/html" },       { ".js", "text/javascript" },
        { ".mjs", "text/javascript" },  { ".css", "text/css" },
        { ".json", "application/json" }, { ".svg", "image/svg+xml" },
        { ".webp", "image/webp" },      { ".png", "image/png" },
        { ".woff2", "font/woff2" },
    };
    for (guint i = 0; i < G_N_ELEMENTS(types); i++)
        if (g_str_has_suffix(path, types[i].ext))
            return types[i].mime;
    return "application/octet-stream";
}

static void finish(WebKitURISchemeRequest *req, GInputStream *stream, gint64 len,
                   guint status, const char *mime)
{
    WebKitURISchemeResponse *res = webkit_uri_scheme_response_new(stream, len);
    webkit_uri_scheme_response_set_status(res, status, NULL);
    webkit_uri_scheme_response_set_content_type(res, mime);
    SoupMessageHeaders *headers = soup_message_headers_new(SOUP_MESSAGE_HEADERS_RESPONSE);
    soup_message_headers_append(headers, "Content-Security-Policy", CSP);
    /* Pas de « X-Content-Type-Options: nosniff » : avec un schéma propre (crazyfox://), WebKit ne voit pas le
     * type posé par set_content_type dans ces en-têtes et refusait alors toutes les feuilles de style (vu sur
     * le PC de test : écran de connexion sans mise en forme). Les types sont fixés ici par extension (mime_for). */
    soup_message_headers_append(headers, "Cache-Control", opt.dev ? "no-cache" : "max-age=3600");
    webkit_uri_scheme_response_set_http_headers(res, headers); /* prend possession des en-têtes */
    webkit_uri_scheme_request_finish_with_response(req, res);
    g_object_unref(res);
}

static void finish_text(WebKitURISchemeRequest *req, guint status, const char *mime, const char *text)
{
    GInputStream *s = g_memory_input_stream_new_from_data(g_strdup(text), -1, g_free);
    finish(req, s, (gint64)strlen(text), status, mime);
    g_object_unref(s);
}

static void serve_file(WebKitURISchemeRequest *req, const char *path)
{
    if (g_strcmp0(path, "/") == 0 || *path == '\0')
        path = "/index.html";

    /* Chemin canonique : interdit de sortir du dossier du shell (« .. »). */
    char *file = g_canonicalize_filename(path + 1, opt.shell_dir);
    char *prefix = g_strconcat(opt.shell_dir, G_DIR_SEPARATOR_S, NULL);
    GFile *f = NULL;
    GFileInputStream *in = NULL;
    GFileInfo *info = NULL;

    if (!g_str_has_prefix(file, prefix))
        goto not_found;
    f = g_file_new_for_path(file);
    in = g_file_read(f, NULL, NULL);
    if (!in)
        goto not_found;
    info = g_file_input_stream_query_info(in, G_FILE_ATTRIBUTE_STANDARD_SIZE, NULL, NULL);
    finish(req, G_INPUT_STREAM(in), info ? g_file_info_get_size(info) : -1, 200, mime_for(file));
    goto out;

not_found:
    finish_text(req, 404, "text/plain", "introuvable");
out:
    g_clear_object(&info);
    g_clear_object(&in);
    g_clear_object(&f);
    g_free(prefix);
    g_free(file);
}

/* ------------------------------------------------------------------------ */
/* Schéma crazyfox:// : relais de l'API vers foxd                           */
/* ------------------------------------------------------------------------ */

static const char OFFLINE[] =
    "{\"ok\":false,\"error\":{\"code\":\"offline\",\"message_key\":\"errors.offline\"}}";

static void on_api_reply(GObject *src, GAsyncResult *res, gpointer data)
{
    WebKitURISchemeRequest *req = data;
    SoupMessage *msg = soup_session_get_async_result_message(SOUP_SESSION(src), res);
    GError *err = NULL;
    GInputStream *body = soup_session_send_finish(SOUP_SESSION(src), res, &err);

    if (!body) {
        g_debug("foxd injoignable : %s", err->message);
        g_error_free(err);
        finish_text(req, 503, "application/json", OFFLINE);
    } else {
        const char *mime = soup_message_headers_get_content_type(
            soup_message_get_response_headers(msg), NULL);
        /* Le flux est relayé au fil de l'eau : c'est ce qui fait marcher /api/events. */
        finish(req, body, -1, soup_message_get_status(msg), mime ? mime : "application/json");
        g_object_unref(body);
    }
    g_object_unref(req);
}

typedef struct {
    guint8 *buf;
    gsize len;
} Wiped;

static void wipe_free(gpointer data)
{
    Wiped *w = data;
    explicit_bzero(w->buf, w->len);
    g_free(w->buf);
    g_free(w);
}

static void forward_api(WebKitURISchemeRequest *req)
{
    const char *method = webkit_uri_scheme_request_get_http_method(req);
    GUri *uri = g_uri_parse(webkit_uri_scheme_request_get_uri(req), G_URI_FLAGS_ENCODED, NULL);
    if (!uri) {
        finish_text(req, 400, "text/plain", "URI invalide");
        return;
    }
    GUri *target = g_uri_build(G_URI_FLAGS_ENCODED, "http", NULL, "foxd", -1,
                               g_uri_get_path(uri), g_uri_get_query(uri), NULL);
    SoupMessage *msg = soup_message_new_from_uri(method ? method : "GET", target);

    GInputStream *in = webkit_uri_scheme_request_get_http_body(req);
    if (in) {
        /* Corps des requêtes : lus d'un coup ; trop gros, la requête est refusée (jamais tronquée). */
        guint8 *buf = g_malloc(MAX_BODY + 1);
        gsize len = 0;
        g_input_stream_read_all(in, buf, MAX_BODY + 1, &len, NULL, NULL);
        g_object_unref(in);
        if (len > MAX_BODY) {
            g_free(buf);
            g_object_unref(msg);
            g_uri_unref(target);
            g_uri_unref(uri);
            finish_text(req, 413, "application/json", "{\"ok\":false,\"error\":{\"code\":\"too_large\",\"message_key\":\"errors.too_large\"}}");
            return;
        }
        /* Corps effacé de la mémoire une fois envoyé (mots de passe : comptes, Wi-Fi, VPN). */
        Wiped *w = g_new(Wiped, 1);
        w->buf = buf, w->len = len;
        GBytes *bytes = g_bytes_new_with_free_func(buf, len, wipe_free, w);
        soup_message_set_request_body_from_bytes(msg, "application/json", bytes);
        g_bytes_unref(bytes);
    }

    soup_session_send_async(foxd, msg, G_PRIORITY_DEFAULT, NULL, on_api_reply, g_object_ref(req));
    g_object_unref(msg);
    g_uri_unref(target);
    g_uri_unref(uri);
}

static void on_scheme_request(WebKitURISchemeRequest *req, gpointer data)
{
    const char *path = webkit_uri_scheme_request_get_path(req);
    if (g_strcmp0(webkit_uri_scheme_request_get_uri(req), ORIGIN) != 0 &&
        !g_str_has_prefix(webkit_uri_scheme_request_get_uri(req), ORIGIN "/")) {
        finish_text(req, 403, "text/plain", "origine refusée");
        return;
    }
    if (opt.greeter && g_str_has_prefix(path, "/greeter/") && greeter_handle(req, path))
        return;
    if (g_str_has_prefix(path, "/api/"))
        forward_api(req);
    else
        serve_file(req, path);
}

/* ------------------------------------------------------------------------ */
/* Surfaces                                                                 */
/* ------------------------------------------------------------------------ */

static void surface_hide(Surface *s);
static void on_layout_changed(GdkDevice *kbd, GParamSpec *pspec, gpointer data);
static void apply_input_region(Surface *s);

/* Les liens externes s'ouvrent dans le navigateur, jamais dans le shell. Une surface ne quitte jamais
 * sa page : seules les pages du shell (index.html?…) sont chargées, pas une image déposée ni une URL de l'API. */
static gboolean on_decide_policy(WebKitWebView *view, WebKitPolicyDecision *decision,
                                 WebKitPolicyDecisionType type, gpointer data)
{
    if (type != WEBKIT_POLICY_DECISION_TYPE_NAVIGATION_ACTION &&
        type != WEBKIT_POLICY_DECISION_TYPE_NEW_WINDOW_ACTION)
        return FALSE;
    WebKitNavigationAction *action =
        webkit_navigation_policy_decision_get_navigation_action(WEBKIT_NAVIGATION_POLICY_DECISION(decision));
    const char *uri = webkit_uri_request_get_uri(webkit_navigation_action_get_request(action));
    if (g_str_has_prefix(uri, ORIGIN "/index.html?") && type == WEBKIT_POLICY_DECISION_TYPE_NAVIGATION_ACTION)
        return FALSE;
    /* Fichier créé par une page du shell (lien « download » vers un blob : QR code en PNG, fichier
     * chiffré) : enregistré dans Téléchargements (on_download_destination), jamais affiché. */
    if (g_str_has_prefix(uri, "blob:" ORIGIN "/")) {
        webkit_policy_decision_download(decision);
        return TRUE;
    }
    if (g_str_has_prefix(uri, "https://") || g_str_has_prefix(uri, "http://"))
        g_app_info_launch_default_for_uri(uri, NULL, NULL);
    webkit_policy_decision_ignore(decision);
    return TRUE;
}

static gboolean on_context_menu(WebKitWebView *view, WebKitContextMenu *menu,
                                WebKitHitTestResult *hit, gpointer data)
{
    return !opt.dev; /* menu contextuel (inspecteur) seulement en mode développement */
}

static gboolean reader_on; /* lecteur d'écran actif (voir a11y_watch) */

static void on_active_changed(GtkWindow *win, GParamSpec *pspec, Surface *s)
{
    /* Avec le lecteur d'écran, pas de fermeture sur perte du clavier : Orca interroge la surface au moment
     * où elle prend le focus, et la masquer pendant ce temps le figeait. Le panneau se ferme alors par
     * Échap, par sa touche ou quand une fenêtre s'ouvre. */
    if (gtk_window_is_active(win))
        s->was_active = TRUE;
    else if (s->autohide && !reader_on && s->was_active && gtk_widget_get_visible(GTK_WIDGET(win)))
        surface_hide(s);
}

static gboolean trim_memory(gpointer data);

static gboolean on_close_request(GtkWindow *win, Surface *s)
{
    /* Fenêtre normale fermée : on libère tout (mémoire), elle sera recréée au besoin. */
    s->win = NULL;
    s->view = NULL;
    g_timeout_add_seconds(2, trim_memory, NULL);
    return FALSE;
}

/* Processus web arrêté (plantage, mémoire) : toutes les vues le partagent ; chacune recharge sa page,
 * sinon l'écran reste figé sur la dernière image. */
static gboolean reload_view(gpointer data)
{
    webkit_web_view_reload(WEBKIT_WEB_VIEW(data));
    g_object_unref(data);
    return G_SOURCE_REMOVE;
}

/* Processus web arrêté : les vues sont rechargées. Toutes partagent le même processus, un plantage arrive
 * donc en plusieurs signaux à la fois (un seul « épisode »). Plantages répétés (pilote graphique, page qui
 * plante dès son chargement) : rechargement de plus en plus espacé (5 s, 10 s… 30 s au plus) au lieu d'une
 * boucle à 100 % du processeur. Arrêt demandé (fermeture de foxshell) : rien à recharger. */
static void on_web_process_terminated(WebKitWebView *view, WebKitWebProcessTerminationReason reason, Surface *s)
{
    static const char *reasons[] = { "plantage", "mémoire dépassée", "arrêt demandé" };
    static gint64 last_crash;
    static guint streak;
    if (reason == WEBKIT_WEB_PROCESS_TERMINATED_BY_API)
        return;
    gint64 now = g_get_monotonic_time();
    if (now - last_crash > 60 * G_USEC_PER_SEC)
        streak = 0;
    if (now - last_crash > 2 * G_USEC_PER_SEC) {
        streak++;
        last_crash = now;
    }
    guint delay = streak <= 1 ? 0 : MIN(30u, 5u * (streak - 1));
    g_warning("%s : processus web arrêté (%s), rechargement%s", s->name,
              (guint)reason < G_N_ELEMENTS(reasons) ? reasons[reason] : "?", delay ? " différé" : "");
    if (delay)
        g_timeout_add_seconds(delay, reload_view, g_object_ref(view));
    else
        webkit_web_view_reload(view);
}

static void on_load_changed(WebKitWebView *view, WebKitLoadEvent event, Surface *s)
{
    if (event == WEBKIT_LOAD_FINISHED)
        g_debug("%s : page chargée en %.0f ms (%.0f ms après le démarrage)", s->name,
                (g_get_monotonic_time() - s->created_at) / 1000.0, (g_get_monotonic_time() - started_at) / 1000.0);
}

/* Bureau et écrans plein écran (connexion, accueil, installeur) : ils prennent le relais de l'écran de
 * démarrage. Avant le premier affichage de la page, la fenêtre GTK (gris clair du thème) puis WebKit
 * (blanc) se voyaient un instant : ils ont d'emblée le fond sombre de l'écran de démarrage (#1c1c1c). */
static gboolean takes_over_boot(const Surface *s)
{
    static const char *names[] = { "desktop", "greeter", "welcome", "installer" };
    for (guint i = 0; i < G_N_ELEMENTS(names); i++)
        if (g_strcmp0(s->name, names[i]) == 0)
            return TRUE;
    return FALSE;
}

static WebKitWebView *create_view(Surface *s)
{
    /* Barre, bureau et panneaux (layer-shell, ouverts toute la session) partagent un même processus web
     * (« related-view ») : gros gain de RAM. Les fenêtres d'application (Réglages, logithèque…) ont chacune
     * le leur, qui s'arrête à leur fermeture et rend toute sa mémoire : dans le processus partagé, elle restait
     * prise (+75 Mo après deux ouvertures de quatre fenêtres, mesuré sur le PC de test).
     * Le gestionnaire de messages (window.webkit.messageHandlers.foxshell) n'est pas hérité par
     * « related-view » : il est passé explicitement à chaque vue. */
    gboolean shared = s->layer;
    WebKitWebView *view = shared && first_view
        ? g_object_new(WEBKIT_TYPE_WEB_VIEW, "related-view", first_view, "user-content-manager", content, NULL)
        : g_object_new(WEBKIT_TYPE_WEB_VIEW, "web-context", web_ctx, "user-content-manager", content, NULL);

    WebKitSettings *settings = webkit_web_view_get_settings(view);
    webkit_settings_set_enable_developer_extras(settings, opt.dev);
    webkit_settings_set_enable_write_console_messages_to_stdout(settings, opt.dev);
    webkit_settings_set_enable_webgl(settings, FALSE);
    webkit_settings_set_enable_back_forward_navigation_gestures(settings, FALSE);
    webkit_settings_set_hardware_acceleration_policy(settings,
        opt.no_gpu ? WEBKIT_HARDWARE_ACCELERATION_POLICY_NEVER : WEBKIT_HARDWARE_ACCELERATION_POLICY_ALWAYS);

    if (s->transparent) {
        GdkRGBA clear = { 0, 0, 0, 0 };
        webkit_web_view_set_background_color(view, &clear);
    } else if (takes_over_boot(s)) {
        GdkRGBA boot = { 0.110, 0.110, 0.110, 1 };
        webkit_web_view_set_background_color(view, &boot);
    }
    g_signal_connect(view, "decide-policy", G_CALLBACK(on_decide_policy), NULL);
    g_signal_connect(view, "load-changed", G_CALLBACK(on_load_changed), s);
    g_signal_connect(view, "web-process-terminated", G_CALLBACK(on_web_process_terminated), s);
    g_signal_connect(view, "context-menu", G_CALLBACK(on_context_menu), NULL);

    /* Vue de référence détruite (fenêtre fermée) : le pointeur repasse à NULL, la vue suivante prend le relais. */
    if (shared && !first_view) {
        first_view = view;
        g_object_add_weak_pointer(G_OBJECT(view), (gpointer *)&first_view);
    }
    return view;
}

static void surface_create(Surface *s)
{
    s->created_at = g_get_monotonic_time();
    GtkWindow *win = GTK_WINDOW(gtk_application_window_new(app));
    gtk_window_set_title(win, "CrazyFox");
    if (s->transparent)
        gtk_widget_add_css_class(GTK_WIDGET(win), "fox-transparent");
    else if (takes_over_boot(s))
        gtk_widget_add_css_class(GTK_WIDGET(win), "fox-boot");

    if (s->layer && !opt.no_layer && gtk_layer_is_supported()) {
        static const GtkLayerShellEdge edges[] = {
            GTK_LAYER_SHELL_EDGE_LEFT, GTK_LAYER_SHELL_EDGE_RIGHT,
            GTK_LAYER_SHELL_EDGE_TOP, GTK_LAYER_SHELL_EDGE_BOTTOM,
        };
        char *ns = g_strconcat("crazyfox-", s->name, NULL);
        gtk_layer_init_for_window(win);
        gtk_layer_set_namespace(win, ns);
        gtk_layer_set_layer(win, s->layer_kind);
        for (int i = 0; i < 4; i++)
            gtk_layer_set_anchor(win, edges[i], s->anchor[i]);
        if (s->exclusive != 0)
            gtk_layer_set_exclusive_zone(win, s->exclusive);
        gtk_layer_set_keyboard_mode(win, s->keyboard);
        gtk_layer_set_margin(win, GTK_LAYER_SHELL_EDGE_LEFT, s->margin_left);
        gtk_layer_set_margin(win, GTK_LAYER_SHELL_EDGE_RIGHT, s->margin_right);
        gtk_layer_set_margin(win, GTK_LAYER_SHELL_EDGE_TOP, s->margin_top);
        gtk_layer_set_margin(win, GTK_LAYER_SHELL_EDGE_BOTTOM, s->margin_bottom);
        g_free(ns);
    }
    gtk_window_set_default_size(win, s->width ? s->width : 1280, s->height ? s->height : 800);

    s->view = create_view(s);
    gtk_window_set_child(win, GTK_WIDGET(s->view));
    if (g_strcmp0(s->name, "greeter") == 0 || g_strcmp0(s->name, "welcome") == 0 || g_strcmp0(s->name, "installer") == 0) {
        gtk_window_set_decorated(win, FALSE);
        gtk_window_fullscreen(win);
    }
    /* Le titre de la fenêtre suit celui de la page (« Réglages »…). */
    g_object_bind_property(s->view, "title", win, "title", G_BINDING_DEFAULT);
    s->win = win;
    s->was_active = FALSE;

    g_signal_connect(win, "notify::is-active", G_CALLBACK(on_active_changed), s);
    g_signal_connect(win, "close-request", G_CALLBACK(on_close_request), s);

    char *uri = g_strdup_printf(ORIGIN "/index.html?surface=%s&render=%s%s%s%s", s->name,
                                opt.no_gpu ? "soft" : "gpu", opt.dev ? "&debug=1" : "",
                                s->fragment ? "#" : "", s->fragment ? s->fragment : "");
    g_clear_pointer(&s->fragment, g_free);
    webkit_web_view_load_uri(s->view, uri);
    g_free(uri);
}

/* Ferme les panneaux qui se cachent d'eux-mêmes (lanceur, centre de contrôle), sauf « keep ». */
static void hide_panels(Surface *keep)
{
    for (guint i = 0; i < G_N_ELEMENTS(surfaces); i++)
        if (surfaces[i].autohide && &surfaces[i] != keep && surface_visible(&surfaces[i]))
            surface_hide(&surfaces[i]);
}

/* Une fenêtre a pris la main (clic dessus, application qui s'ouvre) : les panneaux se ferment.
 * Le lanceur garde le clavier en exclusivité, il ne perd donc jamais le focus de lui-même. */
static void on_toplevel_activated(void)
{
    hide_panels(NULL);
}

static void surface_show(Surface *s)
{
    g_debug("%s : affichage demandé (horloge %lld ms)", s->name, (long long)(g_get_real_time() / 1000 % 100000));
    if (!s->layer)
        hide_panels(NULL); /* fenêtre (Réglages…) ouverte depuis le lanceur : jamais derrière lui */
    if (!s->win)
        surface_create(s);
    if (s->fragment) { /* page déjà chargée : elle suit le changement d'ancre (hashchange) */
        char *js = g_strdup_printf("location.hash='%s'", s->fragment);
        webkit_web_view_evaluate_javascript(s->view, js, -1, NULL, NULL, NULL, NULL, NULL);
        g_free(js);
        g_clear_pointer(&s->fragment, g_free);
    }
    s->was_active = FALSE;
    gtk_window_present(s->win);
    apply_input_region(s);
    gtk_widget_grab_focus(GTK_WIDGET(s->view));
    broadcast_surface(s, TRUE);
}

/* Après la fermeture d'une fenêtre : la mémoire libérée retourne au système (sinon glibc la garde). */
static gboolean trim_memory(gpointer data)
{
    malloc_trim(0);
    return G_SOURCE_REMOVE;
}

static void surface_hide(Surface *s)
{
    if (!surface_visible(s))
        return;
    if (!s->layer) {
        /* Fenêtre normale (accueil, réglages…) : détruite comme par le bouton ×, pour rendre la mémoire. */
        GtkWindow *win = s->win;
        s->win = NULL;
        s->view = NULL;
        gtk_window_destroy(win);
        g_timeout_add_seconds(2, trim_memory, NULL);
        s->hidden_at = g_get_monotonic_time();
        broadcast_surface(s, FALSE);
        return;
    }
    gtk_widget_set_visible(GTK_WIDGET(s->win), FALSE);
    s->hidden_at = g_get_monotonic_time();
    broadcast_surface(s, FALSE);
}

/* Partie de page : lettres minuscules, chiffres et tirets seulement (elle est insérée dans l'adresse et dans
 * du JS) ; « agenda#day-20261023 ». */
static gboolean valid_fragment(const char *f)
{
    if (!f || !*f || strlen(f) > 32)
        return FALSE;
    for (const char *c = f; *c; c++)
        if (!g_ascii_islower(*c) && !g_ascii_isdigit(*c) && *c != '-')
            return FALSE;
    return TRUE;
}

static void surface_command(const char *cmd, const char *arg)
{
    /* « settings#updates » : la fenêtre Réglages, ouverte sur la section Mises à jour. */
    char **parts = g_strsplit(arg, "#", 2);
    const char *name = parts[0], *fragment = parts[1];
    Surface *s = find_surface(name);
    g_debug("commande %s %s", cmd, arg);
    if (!s) {
        g_warning("surface inconnue : %s", name);
        g_strfreev(parts);
        return;
    }
    if (g_strcmp0(cmd, "open") == 0) {
        if (valid_fragment(fragment)) {
            g_free(s->fragment);
            s->fragment = g_strdup(fragment);
        }
        surface_show(s);
    } else if (g_strcmp0(cmd, "close") == 0) {
        surface_hide(s);
    } else if (g_strcmp0(cmd, "toggle") == 0) {
        if (surface_visible(s))
            surface_hide(s);
        else if (g_get_monotonic_time() - s->hidden_at > REOPEN_GUARD_US)
            surface_show(s);
    }
    g_strfreev(parts);
}

/* Surface à taille fixe dont le contenu est collé en bas (en haut si elle n'est ancrée qu'en haut, comme
 * les bulles de notification) : seule la zone occupée capte les clics, le reste (transparent) les laisse passer. Redimensionner la surface
 * elle-même fige le rendu de WebKit sous layer-shell, d'où cette approche. */
static void apply_input_region(Surface *s)
{
    GdkSurface *surface = s->win ? gtk_native_get_surface(GTK_NATIVE(s->win)) : NULL;
    if (!surface || s->content_height <= 0)
        return;
    int w = gtk_widget_get_width(GTK_WIDGET(s->win)), h = gtk_widget_get_height(GTK_WIDGET(s->win));
    if (w <= 0 || h <= 0)
        w = s->width, h = s->height;
    int height = MIN(s->content_height, h);
    cairo_rectangle_int_t rect = { 0, s->anchor[2] && !s->anchor[3] ? 0 : h - height, w, height };
    cairo_region_t *region = cairo_region_create_rectangle(&rect);
    gdk_surface_set_input_region(surface, region);
    cairo_region_destroy(region);
}

/* Partie cliquable d'une surface plein écran (capture) : un rectangle, ou rien (w = 0 : tout passe à travers). */
static void surface_input_rect(const char *name, int x, int y, int w, int h)
{
    Surface *s = find_surface(name);
    GdkSurface *surface = s && s->win ? gtk_native_get_surface(GTK_NATIVE(s->win)) : NULL;
    if (!surface)
        return;
    cairo_rectangle_int_t rect = { x, y, MAX(w, 0), MAX(h, 0) };
    cairo_region_t *region = cairo_region_create_rectangle(&rect);
    gdk_surface_set_input_region(surface, region);
    cairo_region_destroy(region);
}

static void surface_content_height(const char *name, int height)
{
    Surface *s = find_surface(name);
    if (!s)
        return;
    s->content_height = height;
    apply_input_region(s);
}

static void broadcast_js(const char *js)
{
    for (guint i = 0; i < G_N_ELEMENTS(surfaces); i++)
        if (surfaces[i].view)
            webkit_web_view_evaluate_javascript(surfaces[i].view, js, -1, NULL, NULL, NULL, NULL, NULL);
}

/* Fenêtres ouvertes : envoyées à toutes les surfaces (le dock les affiche). */
static void on_toplevels_changed(const char *json, gpointer data)
{
    char *js = g_strdup_printf("dispatchEvent(new CustomEvent('fx-toplevels',{detail:%s}))", json);
    broadcast_js(js);
    g_free(js);
}

static char *prop_string(JSCValue *obj, const char *name)
{
    JSCValue *v = jsc_value_object_get_property(obj, name);
    char *out = jsc_value_is_string(v) ? jsc_value_to_string(v) : NULL;
    g_object_unref(v);
    return out;
}

static int prop_int(JSCValue *obj, const char *name, int fallback)
{
    JSCValue *v = jsc_value_object_get_property(obj, name);
    int out = jsc_value_is_number(v) ? jsc_value_to_int32(v) : fallback;
    g_object_unref(v);
    return out;
}

static gboolean prop_bool(JSCValue *obj, const char *name)
{
    JSCValue *v = jsc_value_object_get_property(obj, name);
    gboolean out = jsc_value_is_boolean(v) && jsc_value_to_boolean(v);
    g_object_unref(v);
    return out;
}

/* Annonce au lecteur d'écran (événement AT-SPI « announcement », lu par Orca) au nom de la fenêtre de la
 * surface : WebKitGTK ne transmet pas les zones d'annonce des pages (voir shell/core/announce.js). */
static void announce(const char *surface, const char *text, gboolean assertive)
{
    if (!text || !*text)
        return;
    Surface *s = surface ? find_surface(surface) : NULL;
    GtkWindow *win = s && s->win ? s->win : NULL;
    if (!win) { /* écran de connexion, ou surface inconnue : la première fenêtre ouverte */
        GList *wins = gtk_application_get_windows(app);
        win = wins ? GTK_WINDOW(wins->data) : NULL;
    }
    if (win)
        gtk_accessible_announce(GTK_ACCESSIBLE(win), text,
                                assertive ? GTK_ACCESSIBLE_ANNOUNCEMENT_PRIORITY_HIGH
                                          : GTK_ACCESSIBLE_ANNOUNCEMENT_PRIORITY_MEDIUM);
}

/* Messages du JS : window.webkit.messageHandlers.foxshell.postMessage({ cmd, … }) */
static void on_script_message(WebKitUserContentManager *ucm, JSCValue *value, gpointer data)
{
    if (!jsc_value_is_object(value))
        return;
    char *cmd = prop_string(value, "cmd");
    char *surface = prop_string(value, "surface");

    if (g_strcmp0(cmd, "toplevels") == 0) {
        char *json = toplevels_json();
        on_toplevels_changed(json, NULL);
        g_free(json);
    } else if (g_strcmp0(cmd, "toplevel") == 0) {
        char *action = prop_string(value, "action");
        int id = prop_int(value, "id", 0);
        if (action && id > 0)
            toplevels_action((guint)id, action);
        g_free(action);
    } else if (g_strcmp0(cmd, "quit") == 0 && opt.greeter) {
        /* Session démarrée par greetd : l'écran de connexion se ferme. */
        g_application_quit(G_APPLICATION(app));
    } else if (g_strcmp0(cmd, "dock-edge") == 0 && !opt.no_gpu) {
        /* Barre flottante centrée : le centre de contrôle et le calendrier s'alignent sur son bord droit. */
        int right = MAX(0, prop_int(value, "right", 12));
        for (int i = 0; i < 2; i++) {
            Surface *p = find_surface(i ? "calendar" : "control-center");
            p->margin_right = right;
            if (p->win && gtk_layer_is_layer_window(p->win))
                gtk_layer_set_margin(p->win, GTK_LAYER_SHELL_EDGE_RIGHT, right);
        }
    } else if (g_strcmp0(cmd, "announce") == 0) {
        char *text = prop_string(value, "text");
        announce(surface, text, prop_bool(value, "assertive"));
        g_free(text);
    } else if (surface && g_strcmp0(cmd, "input-rect") == 0) {
        surface_input_rect(surface, prop_int(value, "x", 0), prop_int(value, "y", 0),
                           prop_int(value, "w", 0), prop_int(value, "h", 0));
    } else if (surface && g_strcmp0(cmd, "content-height") == 0) {
        surface_content_height(surface, prop_int(value, "height", 0));
    } else if (surface && cmd) {
        surface_command(cmd, surface);
    }
    g_free(cmd);
    g_free(surface);
}

/* ------------------------------------------------------------------------ */
/* Application                                                              */
/* ------------------------------------------------------------------------ */

/* ------------------------------------------------------------------------ */
/* Événements de foxd                                                       */
/* ------------------------------------------------------------------------ */

/* Une seule connexion au flux /api/events, relayée à toutes les pages par window.foxEvent().
 * Lu par les pages via crazyfox://, le flux arrivait par blocs (WebKit remplit son tampon avant de
 * le transmettre) : un réglage pouvait n'être reçu qu'à l'événement suivant. */
static struct {
    GString *type;
    GString *data;
} ev;

static void events_connect(void);

/* Événements fréquents ou volumineux (un par mot de l'assistant, progressions, catalogue entier de la
 * logithèque) : envoyés seulement à la page qui les écoute, pas à toutes (chaque envoi est une évaluation
 * JavaScript dans la page, même cachée). Une page qui se met à en écouter un autre doit être ajoutée ici. */
static const struct { const char *type, *surface; } targeted[] = {
    { "assistant.delta", "assistant" },    { "assistant.download", "assistant" },
    { "store.progress", "store" },         { "store.changed", "store" },
    { "library.progress", "library" },     { "backup.progress", "settings" },
    { "updates.progress", "settings" },    { "ssh.progress", "settings" },
};

static void events_dispatch(const char *type, const char *json)
{
    GString *js = g_string_new("window.foxEvent && window.foxEvent(");
    json_append_string(js, type);
    g_string_append_printf(js, ",%s)", json);
    const char *only = NULL;
    for (guint i = 0; i < G_N_ELEMENTS(targeted); i++)
        if (g_strcmp0(type, targeted[i].type) == 0)
            only = targeted[i].surface;
    if (!only) {
        broadcast_js(js->str);
    } else {
        Surface *s = find_surface(only);
        if (s && s->view)
            webkit_web_view_evaluate_javascript(s->view, js->str, -1, NULL, NULL, NULL, NULL, NULL);
    }
    g_string_free(js, TRUE);
}

static gboolean events_retry(gpointer data)
{
    events_connect();
    return G_SOURCE_REMOVE;
}

static void events_lost(void)
{
    events_dispatch("connection", "false");
    g_timeout_add_seconds(2, events_retry, NULL);
}

static void on_event_line(GObject *src, GAsyncResult *res, gpointer data)
{
    GDataInputStream *in = G_DATA_INPUT_STREAM(src);
    gsize len = 0;
    char *line = g_data_input_stream_read_line_finish_utf8(in, res, &len, NULL);
    if (!line) {
        g_object_unref(in);
        events_lost();
        return;
    }
    if (len == 0) {
        if (ev.data->len)
            events_dispatch(ev.type->len ? ev.type->str : "message", ev.data->str);
        g_string_truncate(ev.type, 0);
        g_string_truncate(ev.data, 0);
    } else if (g_str_has_prefix(line, "event: ")) {
        g_string_assign(ev.type, line + 7);
    } else if (g_str_has_prefix(line, "data: ")) {
        g_string_append(ev.data, line + 6);
    }
    g_free(line);
    g_data_input_stream_read_line_async(in, G_PRIORITY_DEFAULT, NULL, on_event_line, NULL);
}

static void on_events_reply(GObject *src, GAsyncResult *res, gpointer data)
{
    GInputStream *body = soup_session_send_finish(SOUP_SESSION(src), res, NULL);
    if (!body) {
        events_lost();
        return;
    }
    GDataInputStream *in = g_data_input_stream_new(body);
    g_object_unref(body);
    g_data_input_stream_set_newline_type(in, G_DATA_STREAM_NEWLINE_TYPE_LF);
    g_string_truncate(ev.type, 0);
    g_string_truncate(ev.data, 0);
    events_dispatch("connection", "true");
    g_data_input_stream_read_line_async(in, G_PRIORITY_DEFAULT, NULL, on_event_line, NULL);
}

static void events_connect(void)
{
    if (!ev.type) {
        ev.type = g_string_new(NULL);
        ev.data = g_string_new(NULL);
    }
    SoupMessage *msg = soup_message_new("GET", "http://foxd/api/events");
    soup_session_send_async(foxd, msg, G_PRIORITY_DEFAULT, NULL, on_events_reply, NULL);
    g_object_unref(msg);
}

/* ------------------------------------------------------------------------ */
/* Lecteur d'écran                                                          */
/* ------------------------------------------------------------------------ */

/* WebKit n'émet les événements d'accessibilité de ses pages (focus, zones annoncées) que si
 * org.a11y.Status.ScreenReaderEnabled était vrai au démarrage de ses processus web. Quand le lecteur
 * d'écran s'active en cours de session (Super+Alt+S, Réglages), foxshell se relance donc : sinon
 * Orca ne lirait que le nom des fenêtres. */
static char **saved_argv;
static int exit_status;
/* Écran de connexion : code de sortie qui demande une relance à crazyfox-greeter (labwc s'arrêterait si
 * foxshell, sa commande de session, se terminait sans successeur). */
#define EXIT_RESTART 75

static void on_a11y_status(GDBusProxy *proxy, GVariant *changed, GStrv invalidated, gpointer data)
{
    gboolean on = FALSE;
    if (!g_variant_lookup(changed, "ScreenReaderEnabled", "b", &on))
        return;
    if (!on || reader_on) {
        reader_on = on;
        return;
    }
    reader_on = TRUE;
    g_message("lecteur d'écran activé : relance de foxshell");
    if (opt.greeter) {
        exit_status = EXIT_RESTART;
        g_application_quit(g_application_get_default());
        return;
    }
    /* Nouveau processus (et non execv : avec le même PID, les pages restaient muettes pour Orca), lancé
     * une seconde après l'arrêt de celui-ci pour que le nom D-Bus de l'application soit libéré. */
    g_autofree char *exe = g_file_read_link("/proc/self/exe", NULL);
    if (exe && g_str_has_suffix(exe, " (deleted)")) /* binaire remplacé par une mise à jour */
        exe[strlen(exe) - strlen(" (deleted)")] = '\0';
    GPtrArray *args = g_ptr_array_new();
    g_ptr_array_add(args, "/bin/sh");
    g_ptr_array_add(args, "-c");
    g_ptr_array_add(args, "sleep 1; exec \"$0\" \"$@\"");
    g_ptr_array_add(args, exe ? exe : "foxshell");
    for (int i = 1; saved_argv[i]; i++)
        g_ptr_array_add(args, saved_argv[i]);
    g_ptr_array_add(args, NULL);
    g_autoptr(GError) err = NULL;
    if (!g_spawn_async(NULL, (char **)args->pdata, NULL, G_SPAWN_SEARCH_PATH, NULL, NULL, NULL, &err))
        g_warning("relance impossible : %s", err->message);
    else
        g_application_quit(g_application_get_default());
    g_ptr_array_free(args, TRUE);
}

static void a11y_watch(void)
{
    GDBusProxy *proxy = g_dbus_proxy_new_for_bus_sync(G_BUS_TYPE_SESSION, G_DBUS_PROXY_FLAGS_NONE, NULL,
                                                      "org.a11y.Bus", "/org/a11y/bus", "org.a11y.Status", NULL, NULL);
    if (!proxy)
        return;
    GVariant *v = g_dbus_proxy_get_cached_property(proxy, "ScreenReaderEnabled");
    if (v) {
        reader_on = g_variant_get_boolean(v);
        g_variant_unref(v);
    }
    g_signal_connect(proxy, "g-properties-changed", G_CALLBACK(on_a11y_status), NULL);
}

/* Fichiers enregistrés par les pages du shell (QR code en PNG, fichier chiffré…) : dans Téléchargements,
 * sans jamais écraser un fichier existant (« nom (2).png »). Sans ce réglage, WebKit n'enregistrait rien. */
static gboolean on_download_destination(WebKitDownload *download, const char *suggested, gpointer data)
{
    const char *dir = g_get_user_special_dir(G_USER_DIRECTORY_DOWNLOAD);
    if (!dir)
        dir = g_get_home_dir();
    g_autofree char *base = g_path_get_basename(suggested && *suggested ? suggested : "fichier");
    if (g_strcmp0(base, ".") == 0 || g_strcmp0(base, "/") == 0 || base[0] == '.') {
        g_free(base);
        base = g_strdup("fichier");
    }
    const char *dot = strrchr(base, '.');
    g_autofree char *stem = dot && dot != base ? g_strndup(base, dot - base) : g_strdup(base);
    const char *ext = dot && dot != base ? dot : "";
    char *path = g_build_filename(dir, base, NULL);
    for (int n = 2; g_file_test(path, G_FILE_TEST_EXISTS) && n < 1000; n++) {
        g_free(path);
        g_autofree char *name = g_strdup_printf("%s (%d)%s", stem, n, ext);
        path = g_build_filename(dir, name, NULL);
    }
    webkit_download_set_allow_overwrite(download, FALSE);
    webkit_download_set_destination(download, path);
    g_message("enregistrement : %s", path);
    g_free(path);
    return TRUE;
}

static void on_download_failed(WebKitDownload *download, GError *error, gpointer data)
{
    g_warning("enregistrement impossible : %s", error->message);
}

static void on_download_started(WebKitNetworkSession *session, WebKitDownload *download, gpointer data)
{
    g_signal_connect(download, "decide-destination", G_CALLBACK(on_download_destination), NULL);
    g_signal_connect(download, "failed", G_CALLBACK(on_download_failed), NULL);
}

static void setup(void)
{
    /* CRAZYFOX_WEB_MEMORY (Mo) : limite de mémoire du processus web ; au-delà, WebKit libère ses caches et
     * nettoie la mémoire de JavaScript plus tôt (mesures, voir dev/feuille-de-route.md). */
    WebKitWebContext *ctx = webkit_web_context_get_default();
    const char *mem = g_getenv("CRAZYFOX_WEB_MEMORY");
    if (mem && g_ascii_strtoull(mem, NULL, 10) > 0) {
        WebKitMemoryPressureSettings *mp = webkit_memory_pressure_settings_new();
        webkit_memory_pressure_settings_set_memory_limit(mp, (guint)g_ascii_strtoull(mem, NULL, 10));
        webkit_memory_pressure_settings_set_poll_interval(mp, 5);
        ctx = g_object_new(WEBKIT_TYPE_WEB_CONTEXT, "memory-pressure-settings", mp, NULL);
        webkit_memory_pressure_settings_free(mp);
    }
    web_ctx = ctx;
    /* Pages locales, chargées une fois : ni cache de pages ni grand cache mémoire (modèle « navigateur »
     * par défaut), de la mémoire en moins pour le processus web. */
    webkit_web_context_set_cache_model(ctx, WEBKIT_CACHE_MODEL_DOCUMENT_VIEWER);
    webkit_web_context_register_uri_scheme(ctx, "crazyfox", on_scheme_request, NULL, NULL);
    WebKitSecurityManager *sec = webkit_web_context_get_security_manager(ctx);
    webkit_security_manager_register_uri_scheme_as_secure(sec, "crazyfox");
    webkit_security_manager_register_uri_scheme_as_cors_enabled(sec, "crazyfox");
    g_signal_connect(webkit_network_session_get_default(), "download-started", G_CALLBACK(on_download_started), NULL);

    content = webkit_user_content_manager_new();
    webkit_user_content_manager_register_script_message_handler(content, "foxshell", NULL);
    g_signal_connect(content, "script-message-received::foxshell", G_CALLBACK(on_script_message), NULL);

    GSocketAddress *addr = g_unix_socket_address_new(opt.socket);
    /* Chaque surface garde un flux /api/events ouvert : sans relever la limite par défaut
     * de libsoup (2 connexions par hôte), toutes les autres requêtes resteraient bloquées. */
    foxd = soup_session_new_with_options("remote-connectable", addr, "timeout", 0,
                                         "max-conns", 64, "max-conns-per-host", 64, NULL);
    g_object_unref(addr);

    if (!opt.greeter) {
        toplevels_init(gdk_display_get_default(), on_toplevels_changed, NULL);
        toplevels_on_activated(G_CALLBACK(on_toplevel_activated));
        events_connect();
        GdkDevice *kbd = gdk_seat_get_keyboard(gdk_display_get_default_seat(gdk_display_get_default()));
        if (kbd)
            g_signal_connect(kbd, "notify::active-layout-index", G_CALLBACK(on_layout_changed), NULL);
    }
    a11y_watch();

    GtkCssProvider *css = gtk_css_provider_new();
    gtk_css_provider_load_from_string(css, "window.fox-transparent { background: transparent; }"
                                           " window.fox-boot { background: #1c1c1c; }");
    gtk_style_context_add_provider_for_display(gdk_display_get_default(), GTK_STYLE_PROVIDER(css),
                                               GTK_STYLE_PROVIDER_PRIORITY_APPLICATION);
    g_object_unref(css);
}

/* Touches multimédia (labwc : foxshell --key volume-up) : l'OSD applique et affiche le changement. */
static void key_command(const char *name)
{
    static const char *keys[] = { "volume-up", "volume-down", "mute", "brightness-up", "brightness-down", "screen-reader" };
    Surface *osd = find_surface("osd");
    for (guint i = 0; i < G_N_ELEMENTS(keys); i++) {
        if (g_strcmp0(name, keys[i]) != 0)
            continue;
        if (!osd->win)
            surface_create(osd);
        char *js = g_strdup_printf("window.foxKey && window.foxKey('%s')", keys[i]);
        webkit_web_view_evaluate_javascript(osd->view, js, -1, NULL, NULL, NULL, NULL, NULL);
        g_free(js);
        return;
    }
    g_warning("touche inconnue : %s", name);
}

/* Disposition du clavier changée (Super+Espace, plusieurs dispositions) : l'OSD l'affiche et l'annonce. */
static void on_layout_changed(GdkDevice *kbd, GParamSpec *pspec, gpointer data)
{
    Surface *osd = find_surface("osd");
    if (!osd->win)
        surface_create(osd);
    char **names = gdk_device_get_layout_names(kbd);
    int index = gdk_device_get_active_layout_index(kbd);
    const char *name = names && index >= 0 && index < (int)g_strv_length(names) ? names[index] : "";
    /* Chaîne JSON (UTF-8 intact) : g_strescape codait « ç » en octal, lu octet par octet (« FranÃ§ais »). */
    GString *js = g_string_new(NULL);
    g_string_printf(js, "window.foxLayout && window.foxLayout(%d, ", index);
    json_append_string(js, name);
    g_string_append_c(js, ')');
    webkit_web_view_evaluate_javascript(osd->view, js->str, -1, NULL, NULL, NULL, NULL, NULL);
    g_string_free(js, TRUE);
    g_strfreev(names);
}

static int on_command_line(GApplication *gapp, GApplicationCommandLine *cl, gpointer data)
{
    GVariantDict *o = g_application_command_line_get_options_dict(cl);
    const char *name;
    gboolean handled = FALSE;

    if (g_variant_dict_lookup(o, "open", "&s", &name))
        surface_command("open", name), handled = TRUE;
    if (g_variant_dict_lookup(o, "close", "&s", &name))
        surface_command("close", name), handled = TRUE;
    if (g_variant_dict_lookup(o, "toggle", "&s", &name))
        surface_command("toggle", name), handled = TRUE;
    if (g_variant_dict_lookup(o, "key", "&s", &name))
        key_command(name), handled = TRUE;

    /* Premier lancement sans commande : surfaces de départ. */
    if (!handled && !g_application_command_line_get_is_remote(cl)) {
        char **names = g_strsplit(opt.start, ",", -1);
        for (char **n = names; *n; n++)
            surface_command("open", g_strstrip(*n));
        g_strfreev(names);
        /* Surfaces préchargées (cachées) : leur ouverture est ensuite instantanée. Pas les panneaux quand le
         * lecteur d'écran est actif : Orca les annoncerait au démarrage alors qu'ils sont invisibles. */
        /* CRAZYFOX_PRELOAD : « none », ou liste des surfaces à précharger (mesures) ; par défaut, celles marquées. */
        const char *pre = g_getenv("CRAZYFOX_PRELOAD");
        for (guint i = 0; i < G_N_ELEMENTS(surfaces) && !opt.greeter; i++) {
            gboolean want = surfaces[i].preload;
            if (pre)
                want = want && g_strcmp0(pre, "none") != 0 && (g_strcmp0(pre, "all") == 0 || strstr(pre, surfaces[i].name));
            if (want && !surfaces[i].win && !(reader_on && surfaces[i].autohide))
                surface_create(&surfaces[i]);
        }
    }
    return 0;
}

static char *arg_shell_dir, *arg_socket, *arg_start;

static void on_startup(GApplication *gapp, gpointer data)
{
    /* Les options de configuration ne concernent que l'instance principale. */
    opt.shell_dir = g_canonicalize_filename(arg_shell_dir ? arg_shell_dir : "/usr/share/crazyfox/shell", NULL);
    opt.socket = arg_socket ? g_strdup(arg_socket)
                            : g_build_filename(g_get_user_runtime_dir(), "crazyfox", "foxd.sock", NULL);
    opt.start = g_strdup(opt.greeter ? "greeter" : arg_start ? arg_start : "desktop,dock");
    /* Mode choisi par crazyfox-session (sonde du GPU ou réglage) ; --no-gpu le force. */
    if (g_strcmp0(g_getenv("CRAZYFOX_RENDER"), "soft") == 0)
        opt.no_gpu = TRUE;
    /* Taille du texte : le shell l'applique lui-même (--text-scale). foxd règle aussi text-scaling-factor
     * pour les applications GTK, que WebKitGTK suit par gtk-xft-dpi : sans ce DPI fixe, le texte du shell
     * était agrandi deux fois (×4 au lieu de ×2 à 200 %). Valeur de l'application : GTK ne la remplace plus. */
    g_object_set(gtk_settings_get_default(), "gtk-xft-dpi", 96 * 1024, NULL);

    /* Mode léger (sans GPU) : WebKit ne redessine pas correctement les vues transparentes
     * sans accélération (zones qui clignotent ou disparaissent au survol). Toutes les
     * surfaces deviennent donc opaques : dock en barre pleine, panneau accroché à la barre. */
    if (opt.no_gpu) {
        Surface *dock = find_surface("dock"), *cc = find_surface("control-center");
        dock->transparent = FALSE;
        dock->height = dock->exclusive = 52;
        cc->transparent = FALSE;
        cc->margin_right = 0;
        cc->margin_bottom = 0;
        Surface *cal = find_surface("calendar");
        cal->transparent = FALSE;
        cal->margin_right = cal->margin_bottom = 0;
        Surface *launcher = find_surface("launcher");
        launcher->transparent = FALSE;
        launcher->anchor[0] = TRUE; /* barre pleine largeur : menu à gauche, sous le bouton */
        launcher->margin_left = 0;
        launcher->margin_bottom = 0;
        Surface *toast = find_surface("notifications");
        toast->transparent = FALSE;
        toast->height = 220; /* opaque : la bulle remplit la surface, sans grand vide sous les courtes */
        Surface *center = find_surface("notification-center"); /* accroché au bord, comme le centre de contrôle */
        center->transparent = FALSE;
        center->margin_right = center->margin_top = center->margin_bottom = 0;
        find_surface("osd")->transparent = FALSE;
        /* Écrans plein écran : sinon seuls les éléments survolés se dessinent (vu en live : écran de
         * confirmation invisible mais actif, Entrée validait l'action). */
        /* Enregistrement : barre en haut de l'écran (décompte, durée, Arrêter), sans masque. */
        Surface *cap = find_surface("capture");
        cap->transparent = FALSE;
        cap->anchor[2] = TRUE, cap->anchor[0] = cap->anchor[1] = cap->anchor[3] = FALSE;
        cap->width = 420, cap->height = 64, cap->margin_top = 8, cap->exclusive = 0;
        find_surface("auth")->transparent = FALSE;
        find_surface("power")->transparent = FALSE;
        cc->height = 700;
    }

    setup();
    g_application_hold(gapp); /* le shell vit même si aucune surface n'est visible */
}

/* Messages vers le journal systemd (journalctl --user -t foxshell) : la sortie d'erreur de la session part
 * sur la console graphique, où personne ne la lit. Mêmes filtres que GLib (g_debug avec G_MESSAGES_DEBUG). */
static GLogWriterOutput log_writer(GLogLevelFlags level, const GLogField *fields, gsize n, gpointer data)
{
    const char *domain = NULL;
    for (gsize i = 0; i < n; i++)
        if (g_strcmp0(fields[i].key, "GLIB_DOMAIN") == 0)
            domain = fields[i].value;
    if (g_log_writer_default_would_drop(level, domain))
        return G_LOG_WRITER_HANDLED;
    if (g_log_writer_journald(level, fields, n, data) == G_LOG_WRITER_HANDLED)
        return G_LOG_WRITER_HANDLED;
    return g_log_writer_standard_streams(level, fields, n, data);
}

int main(int argc, char **argv)
{
    g_set_prgname("foxshell");
    g_log_set_writer_func(log_writer, NULL, NULL);
    saved_argv = argv;
    /* Options lues localement (arg_data renseigné). */
    const GOptionEntry config[] = {
        { "shell-dir", 0, 0, G_OPTION_ARG_FILENAME, &arg_shell_dir, "Dossier du shell web", "DOSSIER" },
        { "socket", 0, 0, G_OPTION_ARG_FILENAME, &arg_socket, "Socket de foxd", "CHEMIN" },
        { "start", 0, 0, G_OPTION_ARG_STRING, &arg_start, "Surfaces affichées au démarrage", "desktop,dock" },
        { "dev", 0, 0, G_OPTION_ARG_NONE, &opt.dev, "Mode développement (inspecteur, sans cache)", NULL },
        { "no-gpu", 0, 0, G_OPTION_ARG_NONE, &opt.no_gpu, "Mode léger forcé (sinon : variable CRAZYFOX_RENDER)", NULL },
        { "no-layer-shell", 0, 0, G_OPTION_ARG_NONE, &opt.no_layer, "Fenêtres normales (tests)", NULL },
        { "greeter", 0, 0, G_OPTION_ARG_NONE, &opt.greeter, "Écran de connexion (lancé par greetd)", NULL },
        { NULL },
    };
    /* Commandes transmises à l'instance déjà lancée (arg_data NULL → dictionnaire d'options). */
    const GOptionEntry commands[] = {
        { "open", 0, 0, G_OPTION_ARG_STRING, NULL, "Ouvrir une surface", "NOM" },
        { "close", 0, 0, G_OPTION_ARG_STRING, NULL, "Fermer une surface", "NOM" },
        { "toggle", 0, 0, G_OPTION_ARG_STRING, NULL, "Basculer une surface", "NOM" },
        { "key", 0, 0, G_OPTION_ARG_STRING, NULL, "Touche multimédia (volume-up, volume-down, mute, brightness-up, brightness-down)", "TOUCHE" },
        { NULL },
    };

    started_at = g_get_monotonic_time();
    /* Identifiant distinct pour l'écran de connexion (pas d'instance partagée avec une session). */
    gboolean greeter = FALSE;
    for (int i = 1; i < argc; i++)
        greeter = greeter || g_strcmp0(argv[i], "--greeter") == 0;
    app = gtk_application_new(greeter ? "org.crazyfox.Greeter" : APP_ID, G_APPLICATION_HANDLES_COMMAND_LINE);
    g_application_add_main_option_entries(G_APPLICATION(app), config);
    g_application_add_main_option_entries(G_APPLICATION(app), commands);
    g_signal_connect(app, "startup", G_CALLBACK(on_startup), NULL);
    g_signal_connect(app, "command-line", G_CALLBACK(on_command_line), NULL);

    int status = g_application_run(G_APPLICATION(app), argc, argv);
    g_object_unref(app);
    return status ? status : exit_status;
}
