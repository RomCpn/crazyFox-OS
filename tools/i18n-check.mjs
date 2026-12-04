#!/usr/bin/env node
// Vérifie les traductions : clés manquantes ou en trop par rapport à en.json,
// et clés utilisées dans le code (t('…') littéral) absentes de en.json.
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';

const shell = new URL('../shell/', import.meta.url).pathname;
const dir = join(shell, 'i18n');
const ref = JSON.parse(readFileSync(join(dir, 'en.json'), 'utf8'));
const refKeys = new Set(Object.keys(ref).filter((k) => k !== 'meta'));
let problems = 0;
const report = (msg) => { problems++; console.log(msg); };

for (const file of readdirSync(dir).filter((f) => f.endsWith('.json'))) {
  const data = JSON.parse(readFileSync(join(dir, file), 'utf8'));
  if (!data.meta?.name) report(`${file} : bloc meta.name manquant`);
  const keys = new Set(Object.keys(data).filter((k) => k !== 'meta'));
  for (const k of refKeys) if (!keys.has(k)) report(`${file} : clé manquante « ${k} »`);
  for (const k of keys) if (!refKeys.has(k)) report(`${file} : clé inconnue « ${k} »`);
}

const walk = (d) => readdirSync(d, { withFileTypes: true }).flatMap((e) =>
  e.isDirectory() ? walk(join(d, e.name)) : e.name.endsWith('.js') ? [join(d, e.name)] : []);
for (const file of walk(shell)) {
  for (const [, key] of readFileSync(file, 'utf8').matchAll(/(?<![\w.])t\('([\w.]+)'/g)) {
    if (!refKeys.has(key)) report(`${file.slice(shell.length)} : clé utilisée mais absente « ${key} »`);
  }
}

if (problems) { console.error(`${problems} problème(s) de traduction`); process.exit(1); }
console.log(`Traductions OK (${refKeys.size} clés)`);
