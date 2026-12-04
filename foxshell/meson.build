project('foxshell', 'c',
  version: '0.0.1',
  license: 'GPL-3.0-or-later',
  default_options: ['c_std=gnu11', 'warning_level=2', 'buildtype=release', 'b_lto=true'])

add_project_arguments('-Wno-unused-parameter', language: 'c')

# gtk4-layer-shell doit être lié AVANT libwayland-client (il en intercepte des fonctions) :
# il reste donc en tête de liste.
deps = [
  dependency('gtk4-layer-shell-0', version: '>= 1.0'),
  dependency('gtk4', version: '>= 4.12'),
  dependency('gtk4-wayland'),
  dependency('webkitgtk-6.0', version: '>= 2.42'),
  dependency('libsoup-3.0'),
  dependency('gio-unix-2.0'),
  dependency('wayland-client'),
]

# Protocole wlr-foreign-toplevel (fenêtres ouvertes) : XML fourni dans protocols/.
scanner = find_program('wayland-scanner')
ftl_xml = files('protocols/wlr-foreign-toplevel-management-unstable-v1.xml')
ftl_h = custom_target('ftl-header', input: ftl_xml,
  output: 'wlr-foreign-toplevel-management-unstable-v1-client-protocol.h',
  command: [scanner, 'client-header', '@INPUT@', '@OUTPUT@'])
ftl_c = custom_target('ftl-code', input: ftl_xml,
  output: 'wlr-foreign-toplevel-management-unstable-v1-protocol.c',
  command: [scanner, 'private-code', '@INPUT@', '@OUTPUT@'])

executable('foxshell', 'src/foxshell.c', 'src/toplevels.c', 'src/greeter.c', ftl_c, ftl_h,
  dependencies: deps, install: true)

# Sonde du GPU (lancée avant labwc par crazyfox-session) : choisit le mode léger ou accéléré.
executable('crazyfox-gpu-probe', 'src/gpu-probe.c',
  dependencies: [dependency('egl'), dependency('glesv2')], install: true)

# Module gtklock (GTK 3) : bouton « Changer d'utilisateur » de l'écran de verrouillage.
shared_module('crazyfox-switch', 'src/gtklock-switch.c',
  dependencies: [dependency('gtk+-3.0')], name_prefix: '', install: true)
