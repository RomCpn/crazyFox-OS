// <fx-fox anim="idle"> : le renard animé de l'installeur (planches WebP + CSS steps()) : il court pendant
// la copie, saute à la fin, tombe en cas d'échec. Ailleurs, le renard est une image fixe (assets/fox/fox.webp) :
// une animation permanente faisait travailler le processeur au quotidien.
// <fx-fox anim="idle" frame="1"> : une image fixe de la planche (sans animation).
// Décorative : toujours aria-hidden, le message est porté par le texte autour.
import meta from '../assets/fox/fox-meta.js';

// Planches déjà décodées. Une planche pas encore chargée laisse l'image en cours affichée jusqu'à son
// chargement : sous forte charge (copie de l'installeur, premier démarrage), le renard disparaissait sinon.
const ready = new Set();
const sheet = (name) => `assets/fox/fox-${name}.webp`;
const load = (url) => {
  const img = new Image();
  img.src = url;
  return img.decode().catch(() => {}).then(() => ready.add(url));
};

/** Charge à l'avance les planches d'animations à venir (ex. installeur : run, jump, hurt). */
export const preloadFox = (names) => Promise.all(names.map((n) => load(sheet(n))));

class FxFox extends HTMLElement {
  static observedAttributes = ['anim'];

  connectedCallback() {
    this.setAttribute('aria-hidden', 'true');
    this.style.aspectRatio = `${meta.frameWidth} / ${meta.frameHeight}`;
    // Attributs facultatifs : loop (force la boucle), once (une seule fois).
    if (this.hasAttribute('frame')) {
      this.still(this.getAttribute('anim') ?? 'idle', Number(this.getAttribute('frame')));
      return;
    }
    const loop = this.hasAttribute('loop') ? true : this.hasAttribute('once') ? false : undefined;
    this.play(this.getAttribute('anim') ?? 'idle', { loop });
  }

  attributeChangedCallback(name, old, value) {
    if (this.isConnected && old !== null && old !== value && !this.hasAttribute('frame')) this.play(value);
  }

  /** Enchaîne des animations (une fois chacune), puis revient sur la première image de « idle ». */
  sequence(names) {
    const [first, ...rest] = names;
    if (!first) return this.still('idle', 0);
    this.play(first, { loop: false });
    this.onanimationend = () => this.sequence(rest);
  }

  /** Affiche une seule image d'une planche (n commence à 0). */
  still(name, n) {
    const anim = meta.animations[name];
    if (!anim) return;
    this.classList.remove('is-playing');
    this.onanimationend = null;
    this.style.removeProperty('--fox-iterations');
    this.wanted = name;
    this.style.backgroundImage = `url("${sheet(name)}")`;
    this.style.setProperty('--fox-frames', anim.frames);
    const i = Math.min(Math.max(0, n || 0), anim.frames - 1);
    this.style.backgroundPositionX = anim.frames > 1 ? `${(i / (anim.frames - 1)) * 100}%` : '0%';
  }

  /**
   * Joue une animation. Options : loop (par défaut celle de l'animation),
   * then (animation à enchaîner à la fin, ex. retour à 'idle').
   */
  play(name, { loop, then } = {}) {
    const anim = meta.animations[name];
    if (!anim) return;
    const url = sheet(name);
    this.wanted = name;
    if (!ready.has(url) && this.style.backgroundImage) {
      load(url).then(() => { if (this.wanted === name) this.play(name, { loop, then }); });
      return;
    }
    ready.add(url);
    const repeat = loop ?? anim.loop;
    this.style.backgroundImage = `url("${url}")`;
    this.style.setProperty('--fox-frames', anim.frames);
    this.style.setProperty('--fox-duration', `${anim.frames / anim.fps}s`);
    this.style.setProperty('--fox-iterations', repeat ? 'infinite' : '1');
    // Relance l'animation même si c'est la même que la précédente.
    this.classList.remove('is-playing');
    void this.offsetWidth;
    this.classList.add('is-playing');
    this.onanimationend = then ? () => this.play(then, { loop: false }) : null;
  }
}

customElements.define('fx-fox', FxFox);
