// Données du site de publication : build/site/crazyfox-os/site.json, régénéré à chaque publication (version,
// ISO, nouveautés de debian/changelog, contenu des catalogues signés, langues, accessibilité).
// La page packaging/site/index.html est fixe : elle lit site.json dans le navigateur. Elle et les logos ne
// changent pas d'une version à l'autre ; seuls site.json, apt/, catalog/ et iso/ sont à renvoyer.
//   node tools/site-index.mjs <dossier du site>
// Logo : _DEV/interface/logo.png (+ @2x), copié à côté s'il existe (mascotte : licence propre au projet).
import { readFile, readdir, writeFile, copyFile, stat, access } from 'node:fs/promises';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const REPO = join(dirname(fileURLToPath(import.meta.url)), '..');
const OUT = process.argv[2];
if (!OUT) { console.error('usage : node tools/site-index.mjs <dossier>'); process.exit(1); }

// « — » jamais affiché : tiret simple (y compris dans les textes repris du changelog et des catalogues).
const dash = (s) => String(s ?? '').replaceAll('—', '-');
const json = async (f) => JSON.parse(await readFile(join(REPO, 'catalog', f), 'utf8'));
const exists = (p) => access(p).then(() => true, () => false);

// Changelog Debian : « crazyfox (0.2.9) trixie; … », puis « * entrée » (suite indentée de 4 espaces), avec
// parfois une sous-liste « - point » (suite indentée de 6), puis « -- auteur  date ».
function parseChangelog(text) {
  const out = [];
  let cur = null;
  for (const line of text.split('\n')) {
    let m;
    const item = cur?.items.at(-1);
    const sub = item?.list?.length ? item.list : null;
    if ((m = line.match(/^crazyfox \(([^)]+)\)/))) { cur = { version: m[1], date: '', items: [] }; out.push(cur); }
    else if (cur && (m = line.match(/^ {2}\* (.*)$/))) cur.items.push({ text: dash(m[1]) });
    else if (item && (m = line.match(/^ {4}- (.*)$/))) (item.list ??= []).push(dash(m[1]));
    else if (sub && /^ {6}\S/.test(line)) sub[sub.length - 1] += ` ${dash(line.trim())}`;
    else if (item && !sub && /^ {4}\S/.test(line)) item.text += ` ${dash(line.trim())}`;
    else if (cur && (m = line.match(/^ -- .*?> {2}(.*)$/))) {
      const t = Date.parse(m[1]);
      cur.date = Number.isNaN(t) ? '' : new Date(t).toISOString().slice(0, 10);
    }
  }
  return out;
}

const CATEGORIES = { internet: 'Internet', office: 'Bureautique', media: 'Son et vidéo', graphics: 'Graphisme',
  education: 'Éducation', games: 'Jeux', system: 'Système', utilities: 'Utilitaires', security: 'Sécurité', drivers: 'Pilotes', maps: 'Cartes' };

const NEWS = 6; // versions montrées dans les nouveautés
const changelog = parseChangelog(await readFile(join(REPO, 'debian/changelog'), 'utf8'));
const version = changelog[0]?.version ?? '';
const [apps, sels, models] = await Promise.all([json('apps.json'), json('zim-selections.json'), json('models.json')]);

// ISO publiée (absente si la publication n'en contient pas).
let iso = null;
const sums = await readFile(join(OUT, 'iso/SHA256SUMS'), 'utf8').catch(() => '');
const [sha, file] = sums.trim().split(/\s+/);
if (file) {
  const size = (await stat(join(OUT, 'iso', file))).size;
  iso = { version: file.match(/^crazyfox-(.+)-amd64\.iso$/)?.[1] ?? version, file, url: `iso/${file}`, size,
    sha256: sha, sums: 'iso/SHA256SUMS' };
}

// Page fixe et logo (mêmes fichiers à chaque version : à n'envoyer qu'une fois sur le serveur).
await copyFile(join(REPO, 'packaging/site/index.html'), join(OUT, 'index.html'));
const src = join(REPO, '_DEV/interface');
for (const f of ['logo.png', 'logo@2x.png']) {
  if (await exists(join(src, f))) await copyFile(join(src, f), join(OUT, f));
}

// Langues de l'interface (shell/i18n), nommées en français.
const names = new Intl.DisplayNames(['fr'], { type: 'language' });
const languages = [];
for (const f of (await readdir(join(REPO, 'shell/i18n'))).filter((n) => /^[a-z]{2}\.json$/.test(n)).sort()) {
  const code = f.slice(0, 2);
  const meta = JSON.parse(await readFile(join(REPO, 'shell/i18n', f), 'utf8')).meta ?? {};
  const name = names.of(code);
  languages.push({ code, name: name[0].toUpperCase() + name.slice(1), native: meta.name ?? name });
}
languages.sort((a, b) => (a.code === 'fr' ? -1 : b.code === 'fr' ? 1 : a.name.localeCompare(b.name, 'fr')));

const byCat = {};
for (const a of apps.apps) (byCat[a.category] ??= []).push(dash(a.name.fr));
const site = {
  schema: 1,
  generated: new Date().toISOString(),
  version,
  iso,
  store: {
    catalog_version: apps.version,
    count: apps.apps.length,
    categories: Object.entries(byCat).map(([id, list]) => ({ id, name: CATEGORIES[id] ?? id, apps: list }))
      .sort((a, b) => a.name.localeCompare(b.name, 'fr')),
  },
  library: sels.selections.filter((s) => s.lang === 'fra').map((s) => ({ name: dash(s.name.fr), summary: dash(s.summary.fr) })),
  models: models.models.map((m) => ({ name: dash(m.name.fr), summary: dash(m.summary.fr) })),
  languages,
  accessibility: JSON.parse(await readFile(join(REPO, 'packaging/site/accessibilite.json'), 'utf8')),
  news: changelog.slice(0, NEWS),
};
await writeFile(join(OUT, 'site.json'), `${JSON.stringify(site, null, 1)}\n`);
console.log(`site.json : version ${version}${iso ? `, ${iso.file}` : ', sans ISO'}`);
