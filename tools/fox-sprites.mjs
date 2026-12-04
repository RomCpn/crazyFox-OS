#!/usr/bin/env node
// Génère les planches de sprites WebP du renard animé de l'installeur à partir des PNG sources
// (le reste de l'interface utilise l'image fixe de tools/fox-image.mjs).
// Usage : node tools/fox-sprites.mjs [dossier_sources] [dossier_sortie]
import { readdir, mkdir, writeFile } from 'node:fs/promises';
import { join, resolve, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import sharp from 'sharp';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const SRC = resolve(process.argv[2] ?? join(root, '_DEV/fox'));
const OUT = resolve(process.argv[3] ?? join(root, 'shell/assets/fox'));
const HEIGHT = 256;   // hauteur d'une image dans la planche
const QUALITY = 82;

// nom → dossier, filtre des fichiers, images par seconde, boucle
const ANIMATIONS = {
  idle:        { dir: 'fox_idle2',       match: /^fox_idle_\d+( - end)?\.png$/, fps: 8,  loop: true },
  // Course : sans fox_run_01 (renard debout, tête haute), qui faisait sauter la boucle à chaque tour.
  run:         { dir: 'fox_run',         match: /^fox_run_(?!01\.)\d+\.png$/, fps: 14, loop: true },
  jump:        { dir: 'fox_jump',        match: /^fox_jump_\d+\.png$/, fps: 6,  loop: false },
  hurt:        { dir: 'fox_hurt',        match: /^fox_hurt_\d+\.png$/, fps: 6,  loop: false },
};

const collator = new Intl.Collator('en', { numeric: true });

async function listFrames(anim) {
  const files = (await readdir(join(SRC, anim.dir))).filter((f) => anim.match.test(f));
  return files.sort(collator.compare).map((f) => join(SRC, anim.dir, f));
}

// Boîte englobante des pixels visibles (alpha > 8)
async function bbox(file) {
  const { data, info } = await sharp(file).ensureAlpha().raw().toBuffer({ resolveWithObject: true });
  let x0 = info.width, y0 = info.height, x1 = -1, y1 = -1;
  for (let y = 0; y < info.height; y++) {
    for (let x = 0; x < info.width; x++) {
      if (data[(y * info.width + x) * 4 + 3] > 8) {
        if (x < x0) x0 = x; if (x > x1) x1 = x;
        if (y < y0) y0 = y; if (y > y1) y1 = y;
      }
    }
  }
  return { x0, y0, x1, y1 };
}

const frames = {};
for (const [name, anim] of Object.entries(ANIMATIONS)) {
  frames[name] = await listFrames(anim);
  if (!frames[name].length) throw new Error(`Aucune image pour « ${name} » dans ${anim.dir}`);
}

// Une seule boîte pour toutes les animations : le renard reste aligné quand on en change.
const box = { x0: Infinity, y0: Infinity, x1: -1, y1: -1 };
for (const file of Object.values(frames).flat()) {
  const b = await bbox(file);
  box.x0 = Math.min(box.x0, b.x0); box.y0 = Math.min(box.y0, b.y0);
  box.x1 = Math.max(box.x1, b.x1); box.y1 = Math.max(box.y1, b.y1);
}
const crop = { left: box.x0, top: box.y0, width: box.x1 - box.x0 + 1, height: box.y1 - box.y0 + 1 };
const frameH = HEIGHT;
const frameW = Math.round((crop.width / crop.height) * HEIGHT);

await mkdir(OUT, { recursive: true });
const meta = { frameWidth: frameW, frameHeight: frameH, animations: {} };

for (const [name, files] of Object.entries(frames)) {
  const tiles = await Promise.all(files.map((f) =>
    sharp(f).extract(crop).resize(frameW, frameH).png().toBuffer()));
  const sheet = sharp({
    create: { width: frameW * tiles.length, height: frameH, channels: 4, background: { r: 0, g: 0, b: 0, alpha: 0 } },
  }).composite(tiles.map((input, i) => ({ input, left: i * frameW, top: 0 })));
  const outFile = join(OUT, `fox-${name}.webp`);
  const info = await sheet.webp({ quality: QUALITY, alphaQuality: 90, effort: 6 }).toFile(outFile);
  meta.animations[name] = { frames: tiles.length, fps: ANIMATIONS[name].fps, loop: ANIMATIONS[name].loop };
  console.log(`${name.padEnd(12)} ${String(tiles.length).padStart(2)} images  ${(info.size / 1024).toFixed(1)} ko`);
}

await writeFile(join(OUT, 'fox-meta.js'),
  `// Généré par tools/fox-sprites.mjs — ne pas modifier à la main.\nexport default ${JSON.stringify(meta, null, 2)};\n`);
console.log(`Image : ${frameW}×${frameH} px → ${OUT}`);
