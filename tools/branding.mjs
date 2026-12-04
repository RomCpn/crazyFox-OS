// Identité visuelle : régénère l’écran de démarrage et les fonds d'écran par défaut depuis _DEV/interface.
//   _DEV/interface/default-light.jpg, -dark.jpg → shell/assets/fox/wallpaper-{light,dark}.webp
//   _DEV/interface/default-dark.jpg             → image/config/plymouth/crazyfox/wallpaper.png
//   _DEV/interface/logo.png (+ @2x), logo seul   → shell/assets/fox/logo.png (écran de connexion à plusieurs comptes)
//   _DEV/interface/logo-dark@2x.png (logo et nom, fond sombre) → image/iso/config/includes.binary : menu de démarrage
//   (logo-nom.png : logo et nom pour fond clair, installation et chargement ; logo.png : logo seul, site et écran de connexion)
//   _DEV/interface/avatars/avatar-*@2x.png       → shell/assets/fox/avatars/*.png (photos de profil proposées)
// L'écran de démarrage affiche le fond sombre (thème par défaut) : passage sans saut vers le bureau.
// Lancé par packaging/build-debs.sh et image/iso/build.sh ; sans _DEV/interface, ne fait rien.
// Code de sortie 3 : au moins un fichier a changé (les paquets sont à reconstruire).
// Images sous la licence de la mascotte (shell/assets/fox/LICENSE).
import { readFile, writeFile, access, readdir, mkdir } from 'node:fs/promises';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import sharp from 'sharp';

const REPO = join(dirname(fileURLToPath(import.meta.url)), '..');
const SRC = join(REPO, '_DEV/interface');
const PLY = join(REPO, 'image/config/plymouth/crazyfox');
const FOX = join(REPO, 'shell/assets/fox');

try { await access(SRC); } catch { process.exit(0); }

// Logo animé de l'écran de démarrage : _DEV/animation-400x352/NN.png (même toile, rond au même endroit ; la
// première image est le rond vide, la dernière le logo du fond sombre) → logo-NN.png. L'outil cherche la taille
// et la place de la dernière image dans le fond, puis livre les images au double de cette taille (@2x) :
// l'animation se termine sur le fond, qui garde le logo pour le bureau. Le fond de Plymouth est livré sans ce
// logo, et la position trouvée est écrite dans crazyfox.script.
const ANIM = join(REPO, '_DEV/animation-400x352');
const OUT_FRAMES = 17; // rond vide puis sortie du rond (les suivantes : clignement et langue)

// fit : écart moyen entre l'image (largeur w, à l'échelle 1280×800) et le fond, à la meilleure place autour du centre.
async function fit(src, ratio, bg, info, w) {
  const h = Math.round(w * ratio);
  const last = await sharp(src).resize(w, h).raw().toBuffer();
  let best = { err: Infinity, w, h, x: 0, y: 0 };
  const cx = Math.round(info.width / 2 - w / 2), cy = Math.round(info.height / 2 - h / 2);
  for (let y = cy - 80; y <= cy + 40; y++) {
    for (let x = cx - 40; x <= cx + 40; x++) {
      let err = 0, n = 0;
      for (let j = 0; j < h; j += 2) {
        for (let i = 0; i < w; i += 2) {
          const a = (j * w + i) * 4, b = ((y + j) * info.width + x + i) * info.channels;
          if (last[a + 3] < 250) continue; // pixels opaques seulement : le bord transparent ne compte pas
          err += (last[a] - bg[b]) ** 2 + (last[a + 1] - bg[b + 1]) ** 2 + (last[a + 2] - bg[b + 2]) ** 2;
          n++;
        }
      }
      if (err / n < best.err) best = { err: err / n, w, h, x, y };
    }
  }
  return best;
}

async function plymouthWallpaper() {
  const wall = sharp(join(SRC, 'default-dark.jpg'));
  const names = (await readdir(ANIM).catch(() => [])).filter((n) => /^\d+\.png$/.test(n)).sort();
  if (!names.length) return wall.png({ compressionLevel: 9, palette: true }).toBuffer();

  // Taille du logo dans le fond : de 8 en 8 pixels de large, puis au pixel près autour du meilleur.
  const { data: bg, info } = await wall.clone().raw().toBuffer({ resolveWithObject: true });
  const last = join(ANIM, names.at(-1));
  const { width, height } = await sharp(last).metadata();
  let best = { err: Infinity };
  for (let w = 64; w <= 256; w += 8) {
    const f = await fit(last, height / width, bg, info, w);
    if (f.err < best.err) best = f;
  }
  for (let w = best.w - 4; w <= best.w + 4; w++) {
    const f = await fit(last, height / width, bg, info, w);
    if (f.err < best.err) best = f;
  }

  for (const [i, n] of names.entries()) {
    await put(join(PLY, `logo-${String(i).padStart(2, '0')}.png`), await sharp(join(ANIM, n))
      .resize(best.w * 2, best.h * 2).png({ compressionLevel: 9, palette: true, effort: 10 }).toBuffer());
  }
  const script = join(PLY, 'crazyfox.script');
  const s = await readFile(script, 'utf8');
  await put(script, s
    .replace(/^anim\.frames = \d+;.*$/m, `anim.frames = ${names.length}; anim.x = ${best.x}; anim.y = ${best.y}; anim.w = ${best.w}; anim.h = ${best.h};`)
    .replace(/^anim\.out = \d+;/m, `anim.out = ${OUT_FRAMES};`));

  // Fond sans le logo : son rectangle repeint de la couleur du fond, avec une marge pour le lissage du logo
  // d'origine (pas vers le bas : le nom est juste dessous).
  const m = 4;
  const patch = await sharp({ create: { width: best.w + 2 * m, height: best.h + m, channels: 3, background: { r: bg[0], g: bg[1], b: bg[2] } } }).png().toBuffer();
  return wall.composite([{ input: patch, left: best.x - m, top: best.y - m }]).png({ compressionLevel: 9, palette: true }).toBuffer();
}

let changed = 0;
async function put(path, data) {
  const old = await readFile(path).catch(() => null);
  if (old && Buffer.compare(old, Buffer.from(data)) === 0) return;
  await writeFile(path, data);
  changed++;
  console.log(`branding : ${path.slice(REPO.length + 1)}`);
}

await put(join(PLY, 'wallpaper.png'), await plymouthWallpaper());
for (const tone of ['light', 'dark']) {
  await put(join(FOX, `wallpaper-${tone}.webp`),
    await sharp(join(SRC, `default-${tone}.jpg`)).webp({ quality: 92, effort: 6 }).toBuffer());
}

// Couleur autour du fond (écrans d'un autre format) : celle du coin du fond sombre.
const { data } = await sharp(join(SRC, 'default-dark.jpg')).extract({ left: 0, top: 0, width: 1, height: 1 }).raw().toBuffer({ resolveWithObject: true });
const [r, g, b] = [...data].map((v) => (v / 255).toFixed(3));
const script = join(PLY, 'crazyfox.script');
const s = await readFile(script, 'utf8');
await put(script, s
  .replace(/Window\.SetBackgroundTopColor\([^)]*\);/, `Window.SetBackgroundTopColor(${r}, ${g}, ${b});`)
  .replace(/Window\.SetBackgroundBottomColor\([^)]*\);/, `Window.SetBackgroundBottomColor(${r}, ${g}, ${b});`));

// Logo seul (sans le nom), pour l'écran de connexion.
for (const f of ['logo.png', 'logo@2x.png']) {
  try { await put(join(FOX, f), await readFile(join(SRC, f))); } catch { /* absent */ }
}

// Photos de profil proposées : la version @2x, réduite à 256 px (taille des photos des comptes).
const avatars = await readdir(join(SRC, 'avatars')).catch(() => []);
if (avatars.length) await mkdir(join(FOX, 'avatars'), { recursive: true });
for (const f of avatars.filter((n) => /^avatar-[a-z]+@2x\.png$/.test(n))) {
  const name = f.replace(/^avatar-/, '').replace('@2x.png', '.png');
  await put(join(FOX, 'avatars', name), await sharp(join(SRC, 'avatars', f))
    .resize(256, 256, { fit: 'contain', background: { r: 0, g: 0, b: 0, alpha: 0 } }).png({ compressionLevel: 9 }).toBuffer());
}

// Menu de démarrage de la clé (isolinux et grub, 640 × 480) : logo et nom pour fond sombre (logo-dark) en haut,
// le menu s'affiche dessous.
try {
  const logoImg = await sharp(join(SRC, 'logo-dark@2x.png')).resize({ height: 180 }).toBuffer();
  const { width } = await sharp(logoImg).metadata();
  const splash = await sharp({ create: { width: 640, height: 480, channels: 3, background: { r: data[0], g: data[1], b: data[2] } } })
    .composite([{ input: logoImg, top: 16, left: Math.round((640 - width) / 2) }]).png({ compressionLevel: 9 }).toBuffer();
  await put(join(REPO, 'image/iso/config/includes.binary/isolinux/splash.png'), splash);
  await put(join(REPO, 'image/iso/config/includes.binary/boot/grub/splash.png'), splash);
} catch { /* pas de logo-dark */ }

process.exit(changed ? 3 : 0);
