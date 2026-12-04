// Réglages > Wi-Fi : la même page que dans le centre de contrôle.
import { html, render } from '../../../core/dom.js';
import { mountWifi } from '../../control-center/wifi.js';

export default {
  mount(main, scope) {
    // Le titre « Wi-Fi » de la page intégrée nomme la section (pas de second titre masqué).
    render(main, html`<div class="settings__embed"></div>`);
    mountWifi(main.querySelector('.settings__embed'), scope, { titleId: 'section-title' });
  },
};
