/* Mode écran de connexion (relais vers greetd). Licence : GPL-3.0-or-later */
#pragma once
#include <webkit/webkit.h>

/* Traite /greeter/… ; renvoie FALSE si le chemin n'en fait pas partie. */
gboolean greeter_handle(WebKitURISchemeRequest *req, const char *path);
