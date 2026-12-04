// Audit structurel : titre et langue de chaque page, plan des titres, zones (landmarks), éléments focalisables
// sans indicateur de focus visible, cibles de moins de 24 px, défilement horizontal (texte à 200 % : argument 2).
//   make dev   (autre terminal), puis : cd tools && node a11y/structure-audit.mjs [1|2]
import { chromium } from 'playwright';
const BASE = 'http://127.0.0.1:7777';
const SECTIONS = ['appearance','wifi','vpn','bluetooth','sound','display','power','keyboard','printers','language','users','accessibility','defaults','storage','updates','about'];
const pages = [['desktop','/?surface=desktop'],['dock','/?surface=dock'],['launcher','/?surface=launcher'],['control-center','/?surface=control-center'],
 ['store','/?surface=store'],['library','/?surface=library'],['assistant','/?surface=assistant'],['copy-torrents','/?surface=copy-torrents'],['tasks','/?surface=tasks'],['welcome','/?surface=welcome'],['power','/?surface=power'],['greeter','/?surface=greeter'],
 ...SECTIONS.map((s) => [`settings#${s}`, `/?surface=settings#${s}`])];
const scale = Number(process.argv[2] ?? 1);
await fetch(BASE + '/api/settings', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ theme: 'light', text_scale: scale }) });
const b = await chromium.launch();
for (const [name, url] of pages) {
  const p = await b.newPage({ viewport: { width: name.startsWith('settings') || ['store','library','assistant','copy-torrents','tasks'].includes(name) ? 1000 : 1280, height: 720 } });
  await p.goto(BASE + url); await p.waitForTimeout(1500);
  const info = await p.evaluate(() => {
    const vis = (el) => { const r = el.getBoundingClientRect(); const s = getComputedStyle(el); return r.width > 0 && r.height > 0 && s.visibility !== 'hidden' && s.display !== 'none'; };
    const headings = [...document.querySelectorAll('h1,h2,h3,h4')].filter(vis).map((h) => `${h.tagName}:${h.textContent.trim().slice(0,30)}`);
    const sel = 'a[href],button:not([disabled]),input:not([disabled]):not([type=hidden]),select,textarea,[tabindex]:not([tabindex="-1"])';
    const focusables = [...document.querySelectorAll(sel)].filter(vis);
    const noFocus = [], small = [];
    for (const el of focusables) {
      const before = getComputedStyle(el); const o1 = before.outlineStyle + before.outlineWidth + before.boxShadow;
      el.focus({ focusVisible: true });
      const after = getComputedStyle(el); const o2 = after.outlineStyle + after.outlineWidth + after.boxShadow;
      if (o1 === o2 && after.outlineStyle === 'none') noFocus.push(el.outerHTML.slice(0, 90));
      const r = el.getBoundingClientRect();
      if ((r.width < 24 || r.height < 24) && el.tagName !== 'A') small.push(`${Math.round(r.width)}x${Math.round(r.height)} ${el.outerHTML.slice(0, 80)}`);
    }
    document.activeElement?.blur();
    return { title: document.title, lang: document.documentElement.lang, headings, landmarks: [...document.querySelectorAll('main,nav,header,footer,aside,[role=main],[role=navigation],[role=dialog],dialog')].filter(vis).map((e) => e.tagName.toLowerCase() + (e.getAttribute('aria-label') ? `[${e.getAttribute('aria-label')}]` : '')),
      noFocus: noFocus.slice(0, 5), noFocusCount: noFocus.length, small: small.slice(0, 5), smallCount: small.length, focusables: focusables.length,
      hscroll: document.documentElement.scrollWidth > innerWidth + 1 };
  });
  console.log(`== ${name} | title="${info.title}" lang=${info.lang} focusables=${info.focusables} hscroll=${info.hscroll}`);
  console.log(`   titres: ${info.headings.join(' / ')}`);
  console.log(`   zones: ${info.landmarks.join(', ')}`);
  if (info.noFocusCount) console.log(`   SANS FOCUS VISIBLE (${info.noFocusCount}): ${info.noFocus.join(' || ')}`);
  if (info.smallCount) console.log(`   CIBLES < 24px (${info.smallCount}): ${info.small.join(' || ')}`);
  await p.close();
}
await b.close();
await fetch(BASE + '/api/settings', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ text_scale: 1 }) });
