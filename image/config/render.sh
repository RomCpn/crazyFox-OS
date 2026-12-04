# Mode de rendu, lu par crazyfox-session et crazyfox-greeter avant labwc :
#   gpu  : rendu accéléré, surfaces transparentes (dock flottant)
#   soft : mode léger (rendu logiciel simple, surfaces opaques) - vieux GPU, VM, pas de pilote
# RENDER_CHOICE : choix forcé (gpu ou soft, réglage « Mode léger ») ; sinon, sonde du processeur graphique.
# Résultat de la sonde gardé en cache : elle charge les pilotes Mesa (et parfois LLVM, plus de 100 Mo) depuis
# le disque à chaque ouverture de session. Clé : cartes graphiques, pilotes Mesa (date du dossier, changée
# à chaque mise à jour) et noyau ; un changement de l'un d'eux relance la sonde.
render_probe() {
  key="$(cat /sys/class/drm/card*/device/vendor /sys/class/drm/card*/device/device 2>/dev/null | tr '\n' ' ')$(stat -c %Y /usr/lib/x86_64-linux-gnu/dri 2>/dev/null) $(uname -r)"
  cache="${XDG_CACHE_HOME:-$HOME/.cache}/crazyfox/render"
  if [ -r "$cache" ] && [ "$(sed -n 1p "$cache")" = "$key" ]; then
    sed -n 2p "$cache"
    return
  fi
  r=$(crazyfox-gpu-probe 2>/dev/null || echo soft)
  mkdir -p "${cache%/*}" 2>/dev/null && printf '%s\n%s\n' "$key" "$r" > "$cache" 2>/dev/null
  echo "$r"
}
case "${RENDER_CHOICE:-}" in
  soft|gpu) CRAZYFOX_RENDER="$RENDER_CHOICE" ;;
  *)        CRAZYFOX_RENDER=$(render_probe) ;;
esac
export CRAZYFOX_RENDER
# wlroots sans OpenGL : rendu CPU direct, bien plus léger que l'OpenGL logiciel (llvmpipe). De même pour
# GTK (foxshell, applications GTK 4 : rendu cairo) et WebKit (images partagées en mémoire, pas en tampons
# du GPU) : sans OpenGL simulé, l'interface prend environ 50 Mo de moins (mesuré le 17/10 sur le PC de test).
# Pas en mode GPU : avec ce rendu, les surfaces transparentes (barre flottante) ne se dessinaient plus que
# sous la souris ; en mode léger, elles sont opaques.
if [ "$CRAZYFOX_RENDER" = soft ]; then
  export WLR_RENDERER=pixman GSK_RENDERER=cairo WEBKIT_DISABLE_DMABUF_RENDERER=1
fi
