// Audit automatique d'accessibilité : axe-core (règles WCAG 2.0 à 2.2 A/AA et bonnes pratiques) sur chaque
// surface du shell et chaque section des Réglages, dans les thèmes demandés. Rapport : dev/audit-rgaa.md.
//   make dev   (autre terminal), puis : cd tools && node a11y/axe-audit.mjs light,dark,contrast
// Résultat détaillé : build/a11y/axe-<thèmes>.json ; résumé par règle sur la sortie standard.
import { chromium } from 'playwright';
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { createRequire } from 'node:module';
const AXE = readFileSync(createRequire(import.meta.url).resolve('axe-core/axe.min.js'), 'utf8');
const BASE = 'http://127.0.0.1:7777';
const SECTIONS = ['appearance','wifi','vpn','bluetooth','sound','display','power','keyboard','printers','language','users','accessibility','defaults','storage','updates','about'];
const pages = [
  ['desktop', '/?surface=desktop'], ['dock', '/?surface=dock'], ['launcher', '/?surface=launcher'],
  ['control-center', '/?surface=control-center'], ['notifications', '/?surface=notifications'],
  ['notification-center', '/?surface=notification-center'],
  ['store', '/?surface=store'], ['library', '/?surface=library'], ['assistant', '/?surface=assistant'], ['copy-torrents', '/?surface=copy-torrents'], ['tasks', '/?surface=tasks'],
  ['welcome', '/?surface=welcome'], ['power', '/?surface=power'], ['auth', '/?surface=auth'], ['greeter', '/?surface=greeter'],
  ...SECTIONS.map((s) => [`settings#${s}`, `/?surface=settings#${s}`]),
];
const themes = (process.argv[2] ?? 'light,dark,contrast').split(',');
const b = await chromium.launch();
const out = {};
for (const theme of themes) {
  await fetch(BASE + '/api/settings', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ theme }) });
  for (const [name, url] of pages) {
    const p = await b.newPage({ viewport: { width: 1280, height: 800 } });
    await p.goto(BASE + url); await p.waitForTimeout(1500);
    await p.addScriptTag({ content: AXE });
    const r = await p.evaluate(async () => {
      const res = await axe.run(document, { runOnly: { type: 'tag', values: ['wcag2a','wcag2aa','wcag21a','wcag21aa','wcag22aa','best-practice'] } });
      return res.violations.map((v) => ({ id: v.id, impact: v.impact, help: v.help, nodes: v.nodes.slice(0, 6).map((n) => ({ target: n.target.join(' '), summary: n.failureSummary?.split('\n').slice(0,3).join(' | ') })) , count: v.nodes.length }));
    });
    out[`${theme} ${name}`] = r;
    await p.close();
  }
}
await b.close();
mkdirSync('../build/a11y', { recursive: true });
writeFileSync(`../build/a11y/axe-${themes.join('-')}.json`, JSON.stringify(out, null, 1));
const agg = {};
for (const [k, vs] of Object.entries(out)) for (const v of vs) { (agg[v.id] ??= { impact: v.impact, help: v.help, pages: [] }).pages.push(`${k}(${v.count})`); }
for (const [id, a] of Object.entries(agg)) console.log(`${a.impact} ${id} - ${a.help}\n   ${a.pages.join(', ')}`);
