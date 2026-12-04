#!/usr/bin/env node
// Génère l'image fixe du renard (shell/assets/fox/fox.webp) à partir de son dessin source : la mascotte
// n'est plus animée (une animation permanente faisait travailler le processeur et la carte graphique).
// Usage : node tools/fox-image.mjs [image_source] [dossier_sortie]
import { mkdir } from 'node:fs/promises';
import { join, resolve, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import sharp from 'sharp';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const SRC = resolve(process.argv[2] ?? join(root, '_DEV/fox/fox_idle2/fox_idle - open mouth_01.png'));
const OUT = resolve(process.argv[3] ?? join(root, 'shell/assets/fox'));
const HEIGHT = 512; // affiché vers 160 px : net aussi sur un écran à forte densité

// Pixels visibles (alpha > 8) : l'image est recadrée au plus près du renard.
const { data, info } = await sharp(SRC).ensureAlpha().raw().toBuffer({ resolveWithObject: true });
let x0 = info.width, y0 = info.height, x1 = -1, y1 = -1;
for (let y = 0; y < info.height; y++) {
  for (let x = 0; x < info.width; x++) {
    if (data[(y * info.width + x) * 4 + 3] > 8) {
      if (x < x0) x0 = x; if (x > x1) x1 = x;
      if (y < y0) y0 = y; if (y > y1) y1 = y;
    }
  }
}
await mkdir(OUT, { recursive: true });
const out = await sharp(SRC).extract({ left: x0, top: y0, width: x1 - x0 + 1, height: y1 - y0 + 1 })
  .resize({ height: HEIGHT }).webp({ quality: 82, alphaQuality: 90, effort: 6 }).toFile(join(OUT, 'fox.webp'));
console.log(`fox.webp : ${out.width}×${out.height} px, ${(out.size / 1024).toFixed(1)} ko`);
