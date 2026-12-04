/*
 * Module gtklock de CrazyFox : boutons « Changer d'utilisateur » et « Afficher le mot de passe » de l'écran
 * de verrouillage.
 *
 * Le bouton (« switch-button ») et le texte de confirmation (« switch-confirm », caché) sont dans la
 * disposition de CrazyFox (crazyfox.ui), traduits avec gtklock. Premier clic : demande de confirmation ;
 * second clic dans les 6 s : fermeture de la session (les applications ouvertes sont fermées), retour à
 * l'écran de connexion pour ouvrir un autre compte.
 *
 * Compte sans mot de passe (disposition crazyfox-nopass.ui, champ masqué) : le focus va à « Déverrouiller »,
 * pour qu'Entrée suffise ; gtklock le donne sinon au champ masqué, et Entrée ne faisait rien.
 *
 * « Afficher le mot de passe » (« reveal-button », caché dans la disposition) : bouton à bascule entre le
 * champ et « Déverrouiller », atteint au clavier et lu par Orca comme enfoncé ou non, à la place de l'icône
 * du champ de gtklock (souris seulement). Montré seulement si le champ est affiché ; le mot de passe est
 * masqué de nouveau à chaque essai, comme dans le shell (core/reveal.js).
 *
 * Date : première lettre en majuscule (« Samedi 18 octobre »), comme sur le bureau ; strftime donne le
 * jour en minuscules en français, et le CSS de GTK ne sait pas la changer.
 *
 * Seuls les deux premiers champs de la fenêtre de gtklock 4 sont lus (écran, fenêtre GTK).
 *
 * Licence : GPL-3.0-or-later
 */

#include <gtk/gtk.h>

struct Window {
    GdkMonitor *monitor;
    GtkWidget *window;
};

const gchar module_name[] = "crazyfox-switch";
const guint module_major_version = 4;
const guint module_minor_version = 0;

typedef struct {
    GtkWidget *button;
    char *label;   /* texte normal */
    char *confirm; /* texte de confirmation */
    guint timer;
} Switch;

static GtkWidget *find_named(GtkWidget *w, const char *name)
{
    if (g_strcmp0(gtk_widget_get_name(w), name) == 0)
        return w;
    if (GTK_IS_BIN(w)) {
        GtkWidget *child = gtk_bin_get_child(GTK_BIN(w));
        return child ? find_named(child, name) : NULL;
    }
    if (!GTK_IS_CONTAINER(w))
        return NULL;
    GList *children = gtk_container_get_children(GTK_CONTAINER(w));
    GtkWidget *found = NULL;
    for (GList *l = children; l && !found; l = l->next)
        found = find_named(l->data, name);
    g_list_free(children);
    return found;
}

static gboolean reset(gpointer data)
{
    Switch *sw = data;
    sw->timer = 0;
    gtk_button_set_label(GTK_BUTTON(sw->button), sw->label);
    return G_SOURCE_REMOVE;
}

static void on_clicked(GtkButton *button, Switch *sw)
{
    if (!sw->timer) {
        gtk_button_set_label(button, sw->confirm);
        sw->timer = g_timeout_add_seconds(6, reset, sw);
        return;
    }
    /* gtklock est lancé par swayidle (service de foxd), hors de la session : on vise la session graphique
     * du compte, donnée par logind. Si rien ne se passe, le libellé revient au bout de 6 s. */
    char *argv[] = { "sh", "-c", "loginctl terminate-session \"$(loginctl show-user \"$(id -un)\" -p Display --value)\"", NULL };
    g_spawn_async(NULL, argv, NULL, G_SPAWN_SEARCH_PATH, NULL, NULL, NULL, NULL);
}

static void free_switch(gpointer data, GClosure *closure)
{
    Switch *sw = data;
    if (sw->timer)
        g_source_remove(sw->timer);
    g_free(sw->label);
    g_free(sw->confirm);
    g_free(sw);
}

void on_activation(gpointer gtklock, int id) {}

static void on_reveal(GtkToggleButton *button, GtkEntry *field)
{
    gboolean shown = gtk_toggle_button_get_active(button);
    gtk_entry_set_visibility(field, shown);
    GtkWidget *icon = gtk_bin_get_child(GTK_BIN(button));
    if (GTK_IS_IMAGE(icon))
        gtk_image_set_from_icon_name(GTK_IMAGE(icon), shown ? "view-conceal-symbolic" : "view-reveal-symbolic",
                                     GTK_ICON_SIZE_BUTTON);
}

/* Essai de déverrouillage (Entrée ou bouton) : mot de passe de nouveau masqué. */
static void hide_again(GtkWidget *w, gpointer reveal)
{
    gtk_toggle_button_set_active(GTK_TOGGLE_BUTTON(reveal), FALSE);
}

/* Après l'affichage (gtklock pose son focus en dernier) : « Déverrouiller » si le champ est masqué,
 * sinon le bouton « Afficher le mot de passe » à côté du champ. */
static gboolean focus_unlock(gpointer data)
{
    GtkWidget *window = data;
    GtkWidget *field = find_named(window, "input-field");
    GtkWidget *unlock = find_named(window, "unlock-button");
    GtkWidget *reveal = find_named(window, "reveal-button");
    if (field && unlock && !gtk_widget_get_visible(field))
        gtk_widget_grab_focus(unlock);
    else if (field && reveal && GTK_IS_ENTRY(field) && !gtk_widget_get_visible(reveal)) {
        g_signal_connect(reveal, "toggled", G_CALLBACK(on_reveal), field);
        g_signal_connect(field, "activate", G_CALLBACK(hide_again), reveal);
        if (unlock)
            g_signal_connect(unlock, "clicked", G_CALLBACK(hide_again), reveal);
        gtk_widget_show(reveal);
    }
    g_object_unref(window);
    return G_SOURCE_REMOVE;
}

/* Première lettre en majuscule ; gtklock réécrit la date chaque minute, d'où le signal. */
static void capitalize(GtkLabel *label)
{
    const char *text = gtk_label_get_text(label);
    if (!text || !*text || !g_utf8_validate(text, -1, NULL))
        return;
    gunichar first = g_utf8_get_char(text);
    gunichar upper = g_unichar_totitle(first);
    if (upper == first)
        return; /* déjà en majuscule : rien (le signal ne boucle pas) */
    char buf[8] = { 0 };
    g_unichar_to_utf8(upper, buf);
    char *out = g_strconcat(buf, g_utf8_next_char(text), NULL);
    gtk_label_set_text(label, out);
    g_free(out);
}

static void on_date_changed(GObject *label, GParamSpec *pspec, gpointer data)
{
    capitalize(GTK_LABEL(label));
}

void on_window_create(gpointer gtklock, struct Window *ctx)
{
    GtkWidget *date = find_named(ctx->window, "date-label");
    if (date) {
        g_signal_connect(date, "notify::label", G_CALLBACK(on_date_changed), NULL);
        capitalize(GTK_LABEL(date));
    }
    g_timeout_add(200, focus_unlock, g_object_ref(ctx->window));
    GtkWidget *button = find_named(ctx->window, "switch-button");
    GtkWidget *confirm = find_named(ctx->window, "switch-confirm");
    if (!button)
        return;
    Switch *sw = g_new0(Switch, 1);
    sw->button = button;
    sw->label = g_strdup(gtk_button_get_label(GTK_BUTTON(button)));
    sw->confirm = g_strdup(confirm ? gtk_label_get_text(GTK_LABEL(confirm)) : sw->label);
    g_signal_connect_data(button, "clicked", G_CALLBACK(on_clicked), sw, free_switch, 0);
    gtk_widget_show(button);
}
