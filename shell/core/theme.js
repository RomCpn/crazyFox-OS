// Applique les réglages d'apparence sur <html> : thème, accent, taille du texte, animations, mascotte.

const darkMq = matchMedia('(prefers-color-scheme: dark)');
const motionMq = matchMedia('(prefers-reduced-motion: reduce)');
let current = null;

export function applyTheme(s) {
  current = s;
  const root = document.documentElement;
  // « auto » : foxd calcule le thème selon l'heure (effective_theme) ; à défaut, préférence du système.
  root.dataset.theme = s.theme === 'auto' ? (s.effective_theme ?? (darkMq.matches ? 'dark' : 'light')) : s.theme;
  root.dataset.accent = s.accent;
  root.style.setProperty('--text-scale', s.text_scale);
  root.dataset.density = s.density ?? 'normal';
  root.toggleAttribute('data-reduce-motion', s.reduce_motion || motionMq.matches);
  applyWallpaper(root, s.wallpaper);
}

// Mode léger (sans GPU) : la surface n'affiche pas toujours le dernier rendu après un changement de
// variables CSS (couleur d'accent restée l'ancienne jusqu'au survol). foxshell redemande le dessin.
let wallpaperKey = '';
/** Fond d'écran : dégradé du thème (défaut), couleur unie ou image choisie (copiée par foxd). */
function applyWallpaper(root, w = 'default') {
  if (w === wallpaperKey) return;
  wallpaperKey = w;
  delete root.dataset.wallTone;
  if (w.startsWith('color:')) {
    // En dégradé (une image) : une couleur seule serait écrasée par le background-color du bureau.
    root.style.setProperty('--wallpaper', `linear-gradient(${w.slice(6)}, ${w.slice(6)})`);
    // Texte du bureau lisible sur la couleur choisie, quel que soit le thème.
    const [r, g, b] = [1, 3, 5].map((i) => parseInt(w.slice(6 + i, 8 + i), 16) / 255);
    root.dataset.wallTone = 0.2126 * r + 0.7152 * g + 0.0722 * b < 0.45 ? 'dark' : 'light';
  } else if (w.startsWith('image:')) {
    // La version (image:<horodatage>) évite d'afficher une ancienne image gardée en cache.
    root.style.setProperty('--wallpaper', `center / cover no-repeat url("/api/wallpaper/current?v=${w.slice(6)}")`);
    root.dataset.wallTone = 'image';
  } else {
    root.style.removeProperty('--wallpaper');
  }
}

const refresh = () => current && applyTheme(current);
darkMq.addEventListener('change', refresh);
motionMq.addEventListener('change', refresh);
