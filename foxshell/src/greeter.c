/*
 * Mode écran de connexion (foxshell --greeter, lancé par greetd sous _greetd).
 *
 *   crazyfox://os/greeter/users  → comptes de l'ordinateur + langue du système (JSON)
 *   crazyfox://os/greeter/look   → thème, accent et taille du texte du dernier compte (JSON, foxd-helper)
 *   crazyfox://os/greeter/avatar/<compte> → photo du compte (/var/lib/AccountsService/icons)
 *   crazyfox://os/greeter/ipc    → relais d'un message JSON vers greetd ($GREETD_SOCK)
 *   crazyfox://os/greeter/power  → extinction ou redémarrage
 *
 * Toute la logique de connexion (create_session, mot de passe, start_session) est en
 * JavaScript (apps/greeter) ; ce fichier ne fait que relayer.
 *
 * Licence : GPL-3.0-or-later
 */

#include "greeter.h"
#include "toplevels.h"
#include <gio/gunixsocketaddress.h>
#include <stdlib.h>
#include <string.h>

static GSocketConnection *greetd; /* une seule connexion : greetd y rattache la session en cours */

static void finish_json(WebKitURISchemeRequest *req, guint status, const char *json)
{
    GInputStream *s = g_memory_input_stream_new_from_data(g_strdup(json), -1, g_free);
    WebKitURISchemeResponse *res = webkit_uri_scheme_response_new(s, (gint64)strlen(json));
    webkit_uri_scheme_response_set_status(res, status, NULL);
    webkit_uri_scheme_response_set_content_type(res, "application/json");
    webkit_uri_scheme_request_finish_with_response(req, res);
    g_object_unref(res);
    g_object_unref(s);
}

static char *read_body(WebKitURISchemeRequest *req, gsize *len)
{
    GInputStream *in = webkit_uri_scheme_request_get_http_body(req);
    *len = 0;
    if (!in)
        return g_strdup("");
    /* 16 Ko au plus : au-delà, corps refusé (vide) plutôt que coupé en silence. */
    char *buf = g_malloc0(16 * 1024 + 2);
    g_input_stream_read_all(in, buf, 16 * 1024 + 1, len, NULL, NULL);
    g_object_unref(in);
    if (*len > 16 * 1024) {
        explicit_bzero(buf, *len);
        *len = 0;
    }
    return buf;
}

#define AVATAR_DIR "/var/lib/AccountsService/icons"

/* Photo d'un compte (fichier PNG écrit par foxd-helper). Le nom peut contenir un point (« jean.dupont ») ;
 * seuls « / », « . » et « .. » sont refusés : la photo reste dans AVATAR_DIR. */
static void serve_avatar(WebKitURISchemeRequest *req, const char *name)
{
    char *path = NULL, *data = NULL;
    gsize len = 0;
    if (*name && !strchr(name, '/') && strcmp(name, ".") != 0 && strcmp(name, "..") != 0 && (path = g_build_filename(AVATAR_DIR, name, NULL)) &&
        g_file_get_contents(path, &data, &len, NULL)) {
        GInputStream *in = g_memory_input_stream_new_from_data(data, len, g_free);
        webkit_uri_scheme_request_finish(req, in, len, "image/png");
        g_object_unref(in);
    } else {
        GError *err = g_error_new_literal(G_IO_ERROR, G_IO_ERROR_NOT_FOUND, "photo absente");
        webkit_uri_scheme_request_finish_error(req, err);
        g_error_free(err);
    }
    g_free(path);
}

/* Comptes humains (UID 1000–59999, shell de connexion) et langue du système. */
static void serve_users(WebKitURISchemeRequest *req)
{
    GString *out = g_string_new("{\"lang\":");
    char *locale = NULL, *lang = g_strdup("fr");
    if (g_file_get_contents("/etc/default/locale", &locale, NULL, NULL)) {
        const char *p = strstr(locale, "LANG=");
        if (p) {
            p += 5;
            if (*p == '"')
                p++;
            if (g_ascii_isalpha(p[0]) && g_ascii_isalpha(p[1])) {
                g_free(lang);
                lang = g_strndup(p, 2);
            }
        }
    }
    json_append_string(out, lang);
    g_string_append(out, ",\"users\":[");
    char *passwd = NULL;
    gboolean first = TRUE;
    if (g_file_get_contents("/etc/passwd", &passwd, NULL, NULL)) {
        char **lines = g_strsplit(passwd, "\n", -1);
        for (char **l = lines; *l; l++) {
            char **f = g_strsplit(*l, ":", -1);
            if (g_strv_length(f) >= 7) {
                long uid = strtol(f[2], NULL, 10);
                gboolean shell_ok = !g_str_has_suffix(f[6], "nologin") && !g_str_has_suffix(f[6], "false");
                if (uid >= 1000 && uid < 60000 && shell_ok) {
                    char **gecos = g_strsplit(f[4], ",", 2);
                    if (!first)
                        g_string_append_c(out, ',');
                    g_string_append(out, "{\"name\":");
                    json_append_string(out, f[0]);
                    g_string_append(out, ",\"full_name\":");
                    json_append_string(out, gecos[0] ? gecos[0] : "");
                    char *icon = g_build_filename(AVATAR_DIR, f[0], NULL);
                    if (g_file_test(icon, G_FILE_TEST_IS_REGULAR))
                        g_string_append(out, ",\"avatar\":true");
                    g_free(icon);
                    g_string_append_c(out, '}');
                    g_strfreev(gecos);
                    first = FALSE;
                }
            }
            g_strfreev(f);
        }
        g_strfreev(lines);
    }
    g_string_append(out, "]}");
    finish_json(req, 200, out->str);
    g_string_free(out, TRUE);
    g_free(passwd);
    g_free(locale);
    g_free(lang);
}

/* Apparence écrite (et vérifiée) par foxd-helper ; objet vide sans elle : thème par défaut. */
static void serve_look(WebKitURISchemeRequest *req)
{
    char *look = NULL;
    if (!g_file_get_contents("/var/lib/crazyfox/login-look.json", &look, NULL, NULL) || look[0] != '{') {
        g_free(look);
        look = g_strdup("{}");
    }
    finish_json(req, 200, look);
    g_free(look);
}

/* Relais : longueur (32 bits, ordre de la machine) puis JSON, dans les deux sens. L'échange se fait dans un
 * fil de travail : greetd peut mettre plusieurs secondes à répondre (vérification du mot de passe), et un
 * fil principal bloqué rendait l'interface muette pour le lecteur d'écran (« process appears to be hung »). */
static GMutex greetd_lock; /* une seule conversation à la fois sur la connexion partagée */

static char *greetd_exchange(const char *body, gsize len)
{
    const char *path = g_getenv("GREETD_SOCK");
    char *reply = NULL;
    GError *err = NULL;
    g_mutex_lock(&greetd_lock);
    for (int attempt = 0; attempt < 2 && !reply; attempt++) {
        if (!greetd) {
            GSocketClient *client = g_socket_client_new();
            GSocketAddress *addr = g_unix_socket_address_new(path);
            greetd = g_socket_client_connect(client, G_SOCKET_CONNECTABLE(addr), NULL, &err);
            g_object_unref(addr);
            g_object_unref(client);
            if (!greetd)
                break;
        }
        GOutputStream *os = g_io_stream_get_output_stream(G_IO_STREAM(greetd));
        GInputStream *is = g_io_stream_get_input_stream(G_IO_STREAM(greetd));
        guint32 n = (guint32)len, rlen = 0;
        gsize got = 0;
        if (g_output_stream_write_all(os, &n, 4, NULL, NULL, &err) &&
            g_output_stream_write_all(os, body, len, NULL, NULL, &err) &&
            g_input_stream_read_all(is, &rlen, 4, &got, NULL, &err) && got == 4 && rlen < 1 << 20) {
            reply = g_malloc0(rlen + 1);
            if (!g_input_stream_read_all(is, reply, rlen, &got, NULL, &err) || got != rlen)
                g_clear_pointer(&reply, g_free);
        }
        if (!reply) { /* connexion fermée : on la rouvre une fois */
            g_clear_object(&greetd);
            g_clear_error(&err);
        }
    }
    g_mutex_unlock(&greetd_lock);
    g_clear_error(&err);
    return reply;
}

typedef struct {
    char *body;
    gsize len;
} IpcJob;

static void ipc_job_free(IpcJob *job)
{
    explicit_bzero(job->body, job->len); /* mot de passe de connexion : effacé de la mémoire */
    g_free(job->body);
    g_free(job);
}

static void ipc_thread(GTask *task, gpointer source, gpointer data, GCancellable *cancel)
{
    IpcJob *job = data;
    g_task_return_pointer(task, greetd_exchange(job->body, job->len), g_free);
}

static void ipc_done(GObject *source, GAsyncResult *res, gpointer data)
{
    WebKitURISchemeRequest *req = data;
    char *reply = g_task_propagate_pointer(G_TASK(res), NULL);
    if (reply)
        finish_json(req, 200, reply);
    else
        finish_json(req, 502, "{\"type\":\"error\",\"error_type\":\"error\",\"description\":\"greetd injoignable\"}");
    g_free(reply);
    g_object_unref(req);
}

static void serve_ipc(WebKitURISchemeRequest *req)
{
    if (!g_getenv("GREETD_SOCK")) {
        finish_json(req, 503, "{\"type\":\"error\",\"error_type\":\"error\",\"description\":\"GREETD_SOCK absent\"}");
        return;
    }
    IpcJob *job = g_new0(IpcJob, 1);
    job->body = read_body(req, &job->len);
    GTask *task = g_task_new(NULL, NULL, ipc_done, g_object_ref(req));
    g_task_set_task_data(task, job, (GDestroyNotify)ipc_job_free);
    g_task_run_in_thread(task, ipc_thread);
    g_object_unref(task);
}

static void serve_power(WebKitURISchemeRequest *req)
{
    gsize len;
    char *body = read_body(req, &len);
    const char *action = strstr(body, "\"reboot\"") ? "reboot" : strstr(body, "\"poweroff\"") ? "poweroff" : NULL;
    if (action) {
        /* Attendu : systemctl rend la main aussitôt. Refus (installation en cours : foxd-helper bloque
         * l'extinction auprès de logind) : la page le dit au lieu de ne rien faire. */
        char *argv[] = { "systemctl", (char *)action, "--no-wall", NULL };
        int status = 0;
        gboolean ran = g_spawn_sync(NULL, argv, NULL, G_SPAWN_SEARCH_PATH | G_SPAWN_STDOUT_TO_DEV_NULL | G_SPAWN_STDERR_TO_DEV_NULL,
                                    NULL, NULL, NULL, NULL, &status, NULL);
        if (ran && g_spawn_check_wait_status(status, NULL))
            finish_json(req, 200, "{\"ok\":true}");
        else
            finish_json(req, 409, "{\"ok\":false,\"busy\":true}");
    } else {
        finish_json(req, 400, "{\"ok\":false}");
    }
    g_free(body);
}

gboolean greeter_handle(WebKitURISchemeRequest *req, const char *path)
{
    if (g_strcmp0(path, "/greeter/users") == 0)
        serve_users(req);
    else if (g_strcmp0(path, "/greeter/look") == 0)
        serve_look(req);
    else if (g_strcmp0(path, "/greeter/ipc") == 0)
        serve_ipc(req);
    else if (g_strcmp0(path, "/greeter/power") == 0)
        serve_power(req);
    else if (g_str_has_prefix(path, "/greeter/avatar/"))
        serve_avatar(req, path + strlen("/greeter/avatar/"));
    else
        return FALSE;
    return TRUE;
}
