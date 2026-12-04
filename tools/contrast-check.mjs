// Vérifie les contrastes RGAA (AA) des thèmes du shell. Usage : node tools/contrast-check.mjs
import { readFileSync } from 'node:fs';
const lum = h => { const c=[1,3,5].map(i=>parseInt(h.slice(i,i+2),16)/255).map(v=>v<=.03928?v/12.92:((v+.055)/1.055)**2.4); return .2126*c[0]+.7152*c[1]+.0722*c[2]; };
let failed = 0;
const cr = (a,b) => { const [x,y]=[lum(a),lum(b)].sort((p,q)=>q-p); return (x+.05)/(y+.05); };
for (const t of ['light','dark','contrast']) {
  const css = readFileSync(new URL(`../shell/styles/themes/${t}.css`, import.meta.url),'utf8');
  const v = n => (css.match(new RegExp(`--${n}: (#[0-9a-f]{6})`))||[])[1];
  const base = { bg:v('bg'), surface:v('surface'), s2:v('surface-2') };
  const checks = [['text','bg',4.5],['text','surface',4.5],['text-muted','bg',4.5],['text-muted','surface',4.5],['text-muted','surface-2',4.5],['border-strong','surface',3],['danger','surface',4.5],['success','surface',4.5],['warning','surface',4.5],['warning','surface-2',4.5]];
  for (const [a,b,min] of checks) { const r=cr(v(a),v(b)); if (r<min) failed++, console.log(`✗ ${t} ${a}/${b} ${r.toFixed(2)}`); }
  for (const m of css.matchAll(/accent="(\w+)"\]\s*\{([^}]*)\}/g)) {
    const g = n => m[2].match(new RegExp(`--${n}: (#[0-9a-f]{6})`))[1];
    const r1=cr(g('accent-strong'),base.surface), r1b=cr(g('accent-strong'),base.bg), r2=cr(g('on-accent'),g('accent')), r3=cr(g('accent'),base.surface);
    if (r1<4.5||r1b<4.5||r2<4.5||r3<3) failed++, console.log('✗');
    console.log(`${t.padEnd(8)} ${m[1].padEnd(7)} strong/surface ${r1.toFixed(2)} strong/bg ${r1b.toFixed(2)} on-accent ${r2.toFixed(2)} accent/surface ${r3.toFixed(2)}`);
  }
  if (t==='contrast') console.log(`contrast accent: strong ${cr(v('accent-strong'),v('bg')).toFixed(2)} on ${cr(v('on-accent'),v('accent')).toFixed(2)}`);
}
if (failed) { console.error(`${failed} contraste(s) insuffisant(s)`); process.exit(1); }
console.log('Contrastes OK');
