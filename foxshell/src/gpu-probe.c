/*
 * crazyfox-gpu-probe — le rendu graphique est-il accéléré ?
 *
 * Ouvre un contexte OpenGL ES sans écran (EGL « surfaceless ») et lit le nom du moteur
 * de rendu. Affiche « gpu » si un vrai GPU est disponible, sinon « soft » (pas de pilote,
 * ou rendu logiciel : llvmpipe, softpipe…). Lancé avant labwc par crazyfox-session.
 *
 *   crazyfox-gpu-probe        → gpu | soft
 *   crazyfox-gpu-probe -v     → affiche aussi le moteur détecté
 *
 * Licence : GPL-3.0-or-later
 */

#include <EGL/egl.h>
#include <EGL/eglext.h>
#include <GLES2/gl2.h>
#include <stdio.h>
#include <string.h>
#include <stdlib.h>
#include <strings.h>

static const char *SOFTWARE[] = { "llvmpipe", "softpipe", "swrast", "lavapipe", "software" };

static const char *probe(char *renderer, size_t size)
{
    PFNEGLGETPLATFORMDISPLAYEXTPROC get_display =
        (PFNEGLGETPLATFORMDISPLAYEXTPROC)eglGetProcAddress("eglGetPlatformDisplayEXT");
    if (!get_display)
        return "soft";
    EGLDisplay dpy = get_display(EGL_PLATFORM_SURFACELESS_MESA, EGL_DEFAULT_DISPLAY, NULL);
    if (dpy == EGL_NO_DISPLAY || !eglInitialize(dpy, NULL, NULL))
        return "soft";

    const char *result = "soft";
    const EGLint attrs[] = { EGL_CONTEXT_CLIENT_VERSION, 2, EGL_NONE };
    if (eglBindAPI(EGL_OPENGL_ES_API)) {
        EGLContext ctx = eglCreateContext(dpy, EGL_NO_CONFIG_KHR, EGL_NO_CONTEXT, attrs);
        if (ctx != EGL_NO_CONTEXT && eglMakeCurrent(dpy, EGL_NO_SURFACE, EGL_NO_SURFACE, ctx)) {
            const char *r = (const char *)glGetString(GL_RENDERER);
            snprintf(renderer, size, "%s", r ? r : "?");
            result = "gpu";
            for (size_t i = 0; i < sizeof SOFTWARE / sizeof *SOFTWARE; i++)
                if (r && strcasestr(r, SOFTWARE[i]))
                    result = "soft";
            eglMakeCurrent(dpy, EGL_NO_SURFACE, EGL_NO_SURFACE, EGL_NO_CONTEXT);
            eglDestroyContext(dpy, ctx);
        }
    }
    eglTerminate(dpy);
    return result;
}

int main(int argc, char **argv)
{
    setenv("EGL_LOG_LEVEL", "fatal", 0); /* pas d'avertissements Mesa : seule la réponse compte */
    char renderer[256] = "aucun";
    const char *mode = probe(renderer, sizeof renderer);
    if (argc > 1 && strcmp(argv[1], "-v") == 0)
        printf("%s (%s)\n", mode, renderer);
    else
        puts(mode);
    return 0;
}
