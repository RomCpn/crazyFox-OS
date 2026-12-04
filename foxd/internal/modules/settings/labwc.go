package settings

import (
	"bytes"
	"text/template"
)

// Input : souris et pavé tactile (appliqués par labwc).
type Input struct {
	Tap           bool    `json:"tap"`            // toucher pour cliquer
	NaturalScroll bool    `json:"natural_scroll"` // défilement naturel (pavé tactile)
	Speed         float64 `json:"speed"`          // -1 (lent) → 1 (rapide)
	LeftHanded    bool    `json:"left_handed"`
}

var speeds = []float64{-1, -0.75, -0.5, -0.25, 0, 0.25, 0.5, 0.75, 1}

// Magnifier : loupe d'écran de labwc (Super+Alt+8, Super+Alt+= et -, Super+molette).
type Magnifier struct {
	Fullscreen bool    `json:"fullscreen"` // tout l'écran, sinon une fenêtre qui suit le pointeur
	Scale      float64 `json:"scale"`      // grossissement à l'activation
}

var magnifierScales = []float64{1.5, 2, 3, 4}

// labwcData : réglages qui entrent dans le rc.xml.
type labwcData struct {
	Input
	Magnifier Magnifier
}

// rc.xml de labwc : raccourcis CrazyFox + réglages de la souris et du pavé tactile.
var labwcRC = template.Must(template.New("rc").Parse(`<?xml version="1.0"?>
<!-- Configuration labwc de CrazyFox - générée par foxd (Réglages > Clavier et souris). -->
<labwc_config>
  <core>
    <decoration>server</decoration>
    <gap>4</gap>
  </core>
  <theme>
    <name>Adwaita</name>
    <cornerRadius>10</cornerRadius>
    <font place="ActiveWindow"><name>Inter</name><size>10</size><weight>Bold</weight></font>
  </theme>
  <keyboard>
    <keybind key="Super_L" onRelease="yes"><action name="Execute" command="foxshell --toggle launcher"/></keybind>
    <keybind key="W-a"><action name="Execute" command="foxshell --toggle control-center"/></keybind>
    <keybind key="W-comma"><action name="Execute" command="foxshell --open settings"/></keybind>
    <keybind key="W-l"><action name="Execute" command="loginctl lock-session"/></keybind>
    <keybind key="W-A-s"><action name="Execute" command="foxshell --key screen-reader"/></keybind>
    <!-- Terminal et fichiers lancés par foxd, dans leur propre groupe systemd (comme depuis le menu) ; foot ou
         thunar directement si foxd ne répond pas. -->
    <keybind key="W-Return"><action name="Execute" command="foxd --launch foot foot"/></keybind>
    <keybind key="W-e"><action name="Execute" command="foxd --launch thunar thunar"/></keybind>
    <keybind key="W-c"><action name="Execute" command="foxshell --open capture#full"/></keybind>
    <keybind key="W-S-c"><action name="Execute" command="foxshell --open capture#zone"/></keybind>
    <keybind key="Print"><action name="Execute" command="/usr/libexec/crazyfox/crazyfox-capture image"/></keybind>
    <keybind key="S-Print"><action name="Execute" command="/usr/libexec/crazyfox/crazyfox-capture image-zone"/></keybind>
    <keybind key="XF86PowerOff"><action name="Execute" command="foxshell --open power"/></keybind>
    <keybind key="A-F4"><action name="Close"/></keybind>
    <!-- Gestionnaire de tâches : Ctrl+Maj+Échap, et Ctrl+Alt+Suppr, que l'on essaie d'instinct quand tout est bloqué. -->
    <keybind key="C-S-Escape"><action name="Execute" command="foxshell --open tasks"/></keybind>
    <keybind key="C-A-Delete"><action name="Execute" command="foxshell --open tasks"/></keybind>
    <keybind key="A-Tab"><action name="NextWindow"/></keybind>
    <keybind key="XF86AudioRaiseVolume"><action name="Execute" command="foxshell --key volume-up"/></keybind>
    <keybind key="XF86AudioLowerVolume"><action name="Execute" command="foxshell --key volume-down"/></keybind>
    <keybind key="XF86AudioMute"><action name="Execute" command="foxshell --key mute"/></keybind>
    <keybind key="XF86MonBrightnessUp"><action name="Execute" command="foxshell --key brightness-up"/></keybind>
    <keybind key="XF86MonBrightnessDown"><action name="Execute" command="foxshell --key brightness-down"/></keybind>
    <keybind key="W-A-8"><action name="ToggleMagnify"/></keybind>
    <keybind key="W-A-KP_8"><action name="ToggleMagnify"/></keybind>
    <keybind key="W-A-underscore"><action name="ToggleMagnify"/></keybind>
    <keybind key="W-A-equal"><action name="ZoomIn"/></keybind>
    <keybind key="W-A-plus"><action name="ZoomIn"/></keybind>
    <keybind key="W-A-KP_Add"><action name="ZoomIn"/></keybind>
    <keybind key="W-A-minus"><action name="ZoomOut"/></keybind>
    <keybind key="W-A-KP_Subtract"><action name="ZoomOut"/></keybind>
  </keyboard>
  <mouse>
    <default/>
    <context name="All">
      <mousebind direction="W-Up" action="Scroll"><action name="ZoomIn"/></mousebind>
      <mousebind direction="W-Down" action="Scroll"><action name="ZoomOut"/></mousebind>
    </context>
  </mouse>
  <magnifier>
    <width>{{if .Magnifier.Fullscreen}}-1{{else}}480{{end}}</width>
    <height>{{if .Magnifier.Fullscreen}}-1{{else}}320{{end}}</height>
    <initScale>{{printf "%.1f" .Magnifier.Scale}}</initScale>
    <increment>0.5</increment>
    <useFilter>true</useFilter>
  </magnifier>
  <libinput>
    <device category="touchpad">
      <tap>{{if .Tap}}yes{{else}}no{{end}}</tap>
      <naturalScroll>{{if .NaturalScroll}}yes{{else}}no{{end}}</naturalScroll>
      <pointerSpeed>{{printf "%.2f" .Speed}}</pointerSpeed>
      <leftHanded>{{if .LeftHanded}}yes{{else}}no{{end}}</leftHanded>
    </device>
    <device category="default">
      <pointerSpeed>{{printf "%.2f" .Speed}}</pointerSpeed>
      <leftHanded>{{if .LeftHanded}}yes{{else}}no{{end}}</leftHanded>
    </device>
  </libinput>
</labwc_config>
`))

// LabwcRC rend le rc.xml pour ces réglages.
func LabwcRC(in Input, mag Magnifier) []byte {
	var b bytes.Buffer
	_ = labwcRC.Execute(&b, labwcData{in, mag})
	return b.Bytes()
}
