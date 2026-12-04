# Clavier du système (/etc/default/keyboard) pour labwc : XKBLAYOUT et XKBVARIANT peuvent être des listes
# (« fr,us » et « ,intl ») ; une variante absente de xkb-data (« latin9 » de l'installeur Debian) est retirée,
# sinon libxkbcommon refuserait tout le clavier. Fichier sourcé par crazyfox-session et crazyfox-greeter.
. /etc/default/keyboard 2>/dev/null
XKBLAYOUT="${XKBLAYOUT:-fr}"
_xkb_variants="" _xkb_sep="" _xkb_i=1
for _xkb_l in $(echo "$XKBLAYOUT" | tr ',' ' '); do
  _xkb_v=$(echo "${XKBVARIANT:-}" | cut -d, -f"$_xkb_i")
  [ -n "$_xkb_v" ] && ! grep -qs "xkb_symbols \"$_xkb_v\"" "/usr/share/X11/xkb/symbols/$_xkb_l" && _xkb_v=""
  _xkb_variants="$_xkb_variants$_xkb_sep$_xkb_v"
  _xkb_sep="," _xkb_i=$((_xkb_i + 1))
done
case "$_xkb_variants" in *[!,]*) XKBVARIANT="$_xkb_variants" ;; *) XKBVARIANT="" ;; esac
XKBOPTIONS="${XKBOPTIONS:-}"
unset _xkb_variants _xkb_sep _xkb_i _xkb_l _xkb_v
