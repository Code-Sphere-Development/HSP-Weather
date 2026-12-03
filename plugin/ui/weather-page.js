// @ts-nocheck -- plain browser JS served as-is by the core
// weather-page: the places of this plugin (list, remove) and, inside the
// "Gerät hinzufügen" dialog, the search that adds one (weather-add-page). The
// plugin validates everything again. DOM is built with createElement/textContent only.
const PLUGIN_ID = 'weather';
const REFRESH_MS = 30000;

// --- texts ---------------------------------------------------------------------
// Inside the sandbox frame of market plugins the page has an opaque origin: it
// cannot fetch /api and cannot submit forms. Texts therefore come from
// window.smarthome.t (the bridge knows the plugin's translations); only
// outside the sandbox the config-schema endpoint is the fallback.

let texts = {};

async function loadTexts() {
  if (window.origin === 'null') return; // sandboxed: no fetch of /api possible
  try {
    const res = await fetch(`/api/v1/admin/plugins/${PLUGIN_ID}/config-schema`, { credentials: 'same-origin' });
    if (!res.ok) return;
    const tr = (await res.json()).translations || {};
    const lang = (document.documentElement.lang || 'de').slice(0, 2);
    texts = { ...(tr.de || {}), ...(tr[lang] || {}) };
  } catch {
    texts = {};
  }
}

/** The text for key, or undefined if neither the bridge nor the fallback knows it. */
function lookup(key) {
  const t = window.smarthome && window.smarthome.t;
  if (typeof t === 'function') {
    const v = t(key);
    if (typeof v === 'string' && v !== '' && v !== key) return v;
  }
  return texts[key];
}

function tr(key, params) {
  let msg = lookup(key);
  if (msg === undefined) msg = key;
  if (params) msg = msg.replace(/\{(\w+)\}/g, (whole, name) => (name in params ? String(params[name]) : whole));
  return msg;
}

const call = (action, payload) => window.smarthome.pluginAction(PLUGIN_ID, action, payload || {});

/** The plugin's own error code ("plugin_duplicate" -> "duplicate"). */
function errorCode(e) {
  const code = e && e.code ? String(e.code) : '';
  return code.startsWith('plugin_') ? code.slice('plugin_'.length) : code;
}

function errorText(e) {
  const code = errorCode(e);
  const known = code ? lookup(`weather.err.${code}`) : undefined;
  if (known !== undefined) return known;
  return e && e.message ? e.message : String(e);
}

// --- DOM -----------------------------------------------------------------------

function el(tag, props = {}, ...children) {
  const node = document.createElement(tag);
  Object.assign(node, props);
  node.append(...children);
  return node;
}

function button(label, onClick, className = '') {
  const b = el('button', { type: 'button', textContent: label, className });
  b.addEventListener('click', onClick);
  return b;
}

const style = `
  :host { display: block; padding: 1rem; font-family: inherit; }
  h2 { margin: 0 0 .75rem; font-size: 1.25rem; }
  h3 { margin: 1rem 0 .5rem; font-size: 1rem; }

  section { border: 1px solid var(--color-border, #8884); border-radius: .5rem; padding: .75rem; margin-block: .75rem; }
  .row { display: flex; flex-wrap: wrap; gap: .5rem; align-items: center; }
  .meta { color: var(--color-text-muted, #888); font-size: .85rem; }
  .error { color: var(--color-problem, #c00); }
  .ok { color: var(--color-accent, #080); }
  .notice { border: 1px solid var(--color-warn, #b80); border-radius: .5rem; padding: .6rem .75rem; background: color-mix(in srgb, var(--color-warn, #b80) 15%, transparent); }
  .table-wrap { overflow-x: auto; }
  table { border-collapse: collapse; width: 100%; }
  th, td { text-align: left; padding: .35rem .6rem; border-bottom: 1px solid var(--color-border, #8883); white-space: nowrap; }
  td.actions { display: flex; gap: .5rem; align-items: center; }
  details { margin-block: .75rem; }
  summary { cursor: pointer; font-weight: 600; margin-bottom: .5rem; }
  label.field { display: grid; gap: .35rem; margin-block: .6rem; max-width: 28rem; }
  /* Same look as the app's controls: the theme tokens reach into the shadow DOM. */
  input, select {
    font: inherit; padding: var(--space-2, .5rem) var(--space-3, .75rem); min-height: var(--control-height, 2.5rem); box-sizing: border-box;
    border-radius: var(--radius-m, .625rem); border: 1px solid var(--color-border, #8884);
    background: var(--color-surface-raised, #fff); color: var(--color-text, inherit); max-width: 100%;
  }
  input[aria-invalid="true"] { border-color: var(--color-problem, #c00); }
  input:focus-visible, select:focus-visible { outline: 2px solid var(--color-accent, #0c625c); outline-offset: 1px; }
  button {
    font: inherit; font-weight: 600; cursor: pointer; padding: var(--space-1, .25rem) var(--space-3, .75rem); min-height: 2rem;
    border-radius: var(--radius-m, .625rem); border: 1px solid var(--color-border, #8884);
    background: var(--color-surface-raised, #fff); color: var(--color-text, inherit);
  }
  button:hover:not(:disabled) { border-color: color-mix(in srgb, var(--color-text, #000) 30%, var(--color-border, #8884)); }
  button:focus-visible { outline: 2px solid var(--color-accent, #0c625c); outline-offset: 2px; }
  button:disabled { opacity: .55; cursor: default; }
  button.primary, button.danger { min-height: var(--control-height, 2.5rem); padding-inline: var(--space-4, 1rem); border-color: transparent; }
  button.primary { background: var(--color-accent, #0c625c); color: var(--color-accent-text, #fff); }
  button.danger { background: var(--color-problem, #c0392b); color: #fff; }
`;


/** Places sorted by name (case-insensitive, natural numbers), then ID. */
function sortedByName(list) {
  const collator = new Intl.Collator(undefined, { sensitivity: 'base', numeric: true });
  return [...list].sort((a, b) => collator.compare(a.name, b.name) || (a.id < b.id ? -1 : a.id > b.id ? 1 : 0));
}

function messageNodes(message) {
  if (!message) return [];
  return [el('p', { className: message.kind, role: message.kind === 'error' ? 'alert' : 'status', textContent: message.text })];
}

const fmtCoord = (v) => Number(v).toFixed(3);

class WeatherPage extends HTMLElement {
  data = null; // {places, home_available, home_enabled}
  message = null; // {kind: 'error' | 'ok', text}
  confirmId = null; // place waiting for the removal confirmation

  async connectedCallback() {
    this.attachShadow({ mode: 'open' });
    await loadTexts();
    await this.refresh();
    this.timer = setInterval(() => this.refresh(true), REFRESH_MS);
  }

  disconnectedCallback() {
    clearInterval(this.timer);
  }

  async refresh(quiet = false) {
    try {
      this.data = await call('list');
      if (!quiet) this.message = this.message && this.message.kind === 'ok' ? this.message : null;
    } catch (e) {
      if (!quiet) this.message = { kind: 'error', text: `${tr('weather.ui.error')}: ${errorText(e)}` };
    }
    this.render();
  }

  render() {
    const parts = [el('style', { textContent: style }), ...messageNodes(this.message)];
    const d = this.data;
    if (d) {
      if (!d.home_enabled) parts.push(el('p', { className: 'notice', role: 'status', textContent: tr('weather.ui.home_off') }));
      else if (!d.home_available) parts.push(el('p', { className: 'notice', role: 'status', textContent: tr('weather.ui.home_missing') }));
      parts.push(this.table(sortedByName(d.places)));
    }
    parts.push(el('p', {}, button(tr('weather.ui.refresh'), () => this.refresh())));
    parts.push(el('p', { className: 'meta', textContent: tr('weather.ui.attribution') }));
    this.shadowRoot.replaceChildren(...parts);
  }

  table(list) {
    if (list.length === 0) return el('p', { className: 'meta', textContent: tr('weather.ui.empty') });
    const th = (k) => el('th', { textContent: tr(k) });
    const rows = list.map((p) => el('tr', {},
      el('td', { textContent: p.name }),
      el('td', p.home ? { className: 'meta', textContent: tr('weather.ui.home') } : { textContent: p.detail }),
      el('td', { textContent: `${fmtCoord(p.latitude)}, ${fmtCoord(p.longitude)}` }),
      el('td', { className: p.status === 'error' ? 'error' : '', textContent: tr(`weather.ui.status.${p.status}`) }),
      el('td', { className: 'actions' }, ...this.actionsOf(p))));
    return el('div', { className: 'table-wrap' }, el('table', {},
      el('thead', {}, el('tr', {}, th('weather.ui.col.name'), th('weather.ui.col.detail'), th('weather.ui.col.position'),
        th('weather.ui.col.status'), el('th'))),
      el('tbody', {}, ...rows)));
  }

  actionsOf(p) {
    if (p.home) return [el('span', { className: 'meta', textContent: tr('weather.ui.home_fixed') })];
    if (this.confirmId === p.id) {
      return [el('span', { textContent: tr('weather.ui.remove_confirm', { name: p.name }) }),
        button(tr('weather.ui.remove_yes'), () => this.remove(p), 'danger'),
        button(tr('weather.ui.remove_no'), () => { this.confirmId = null; this.render(); })];
    }
    return [button(tr('weather.ui.remove'), () => { this.confirmId = p.id; this.render(); })];
  }

  async remove(p) {
    this.confirmId = null;
    this.message = null;
    try {
      await call('remove', { id: p.id });
      this.message = { kind: 'ok', text: tr('weather.ui.removed', { name: p.name }) };
    } catch (e) {
      this.message = { kind: 'error', text: errorText(e) };
    }
    await this.refresh(true);
  }
}

if (!customElements.get('weather-page')) customElements.define('weather-page', WeatherPage);

/** Error text per field name for the manual coordinates (empty object: valid). */
export function validateManual(v) {
  const errors = {};
  const name = v.name.trim();
  if ([...name].length > 100) errors.name = tr('weather.val.name_long');
  else if (/[\u0000-\u001f\u007f-\u009f]/.test(name)) errors.name = tr('weather.val.name_control');
  const num = (s) => (s.trim() !== '' && /^[-+]?\d+([.,]\d+)?$/.test(s.trim()) ? Number(s.trim().replace(',', '.')) : NaN);
  const lat = num(v.latitude);
  if (!(lat >= -90 && lat <= 90)) errors.latitude = tr('weather.val.latitude');
  const lon = num(v.longitude);
  if (!(lon >= -180 && lon <= 180)) errors.longitude = tr('weather.val.longitude');
  return errors;
}

/**
 * The "Gerät hinzufügen" dialog: search a place by name and pick it from the
 * results; coordinates only as the optional fallback. No <form>: the sandbox
 * frame does not allow submitting, so buttons and Enter call the methods.
 */
class WeatherAddPage extends HTMLElement {
  query = '';
  results = null; // null: not searched yet
  manual = { name: '', latitude: '', longitude: '' };
  shown = {};
  busy = false;
  message = null;
  detailsOpen = false;
  added = new Set(); // "lat,lon" of results added in this dialog

  async connectedCallback() {
    this.attachShadow({ mode: 'open' });
    await loadTexts();
    this.render();
  }

  input(model, name, labelKey, props = {}) {
    const id = `f-${name}`;
    const input = el('input', { id, type: 'text', value: model[name], autocomplete: 'off', spellcheck: false, ...props });
    input.disabled = this.busy;
    const err = this.shown[name];
    if (err) input.setAttribute('aria-invalid', 'true');
    const kids = [el('span', { className: 'meta', textContent: tr(labelKey) }), input];
    if (err) kids.push(el('span', { className: 'error', role: 'alert', textContent: err }));
    input.addEventListener('input', () => { model[name] = input.value; });
    return { node: el('label', { className: 'field', htmlFor: id }, ...kids), input };
  }

  render() {
    const q = this.input(this, 'query', 'weather.add.query', { maxLength: 100, placeholder: tr('weather.add.query_placeholder') });
    q.input.addEventListener('keydown', (ev) => {
      if (ev.key === 'Enter') { ev.preventDefault(); this.search(); }
    });
    const search = button(tr(this.busy ? 'weather.add.searching' : 'weather.add.search'), () => this.search(), 'primary');
    search.disabled = this.busy;

    const mkey = (ev) => { if (ev.key === 'Enter') { ev.preventDefault(); this.addManual(); } };
    const fields = ['name', 'latitude', 'longitude'].map((n) => {
      const f = this.input(this.manual, n, `weather.add.${n}`, n === 'name' ? { maxLength: 200, placeholder: tr('weather.add.name_placeholder') } : { inputMode: 'decimal' });
      f.input.addEventListener('keydown', mkey);
      return f.node;
    });
    const manual = button(tr('weather.add.manual_submit'), () => this.addManual());
    manual.disabled = this.busy;
    const details = el('details', { open: this.detailsOpen },
      el('summary', { textContent: tr('weather.add.more') }),
      el('p', { className: 'meta', textContent: tr('weather.add.manual_hint') }), ...fields, el('div', { className: 'row' }, manual));
    details.addEventListener('toggle', () => { this.detailsOpen = details.open; });

    this.shadowRoot.replaceChildren(el('style', { textContent: style }), ...messageNodes(this.message),
      el('p', { className: 'meta', textContent: tr('weather.add.intro') }),
      q.node, el('div', { className: 'row' }, search), ...this.resultNodes(), details);
  }

  resultNodes() {
    if (this.results === null) return [];
    if (this.results.length === 0) return [el('p', { className: 'meta', textContent: tr('weather.add.none') })];
    const items = this.results.map((r) => {
      const key = `${r.latitude},${r.longitude}`;
      const pick = button(tr('weather.add.pick'), () => this.pick(r), 'primary');
      pick.disabled = this.busy || this.added.has(key);
      return el('li', { className: 'row' }, el('strong', { textContent: r.name }),
        el('span', { className: 'meta', textContent: r.region }), pick);
    });
    return [el('h3', { textContent: tr('weather.add.results') }), el('ul', { style: 'list-style:none;padding:0;display:grid;gap:.5rem' }, ...items)];
  }

  async search() {
    if (this.busy) return;
    this.message = null;
    this.shown = {};
    const q = this.query.trim();
    if ([...q].length < 2) {
      this.message = { kind: 'error', text: tr('weather.val.query') };
      this.render();
      return;
    }
    this.busy = true;
    this.render();
    try {
      const res = await call('search', { query: q });
      this.results = res.results || [];
    } catch (e) {
      this.message = { kind: 'error', text: errorText(e) };
    }
    this.busy = false;
    this.render();
  }

  async pick(r) {
    await this.add({ name: r.name, detail: r.region, latitude: r.latitude, longitude: r.longitude }, `${r.latitude},${r.longitude}`);
  }

  async addManual() {
    if (this.busy) return;
    this.message = null;
    this.shown = validateManual(this.manual);
    if (Object.keys(this.shown).length > 0) {
      this.detailsOpen = true;
      this.message = { kind: 'error', text: tr('weather.add.fix') };
      this.render();
      return;
    }
    const m = this.manual;
    const n = (s) => Number(s.trim().replace(',', '.'));
    await this.add({ name: m.name.trim(), detail: '', latitude: n(m.latitude), longitude: n(m.longitude) }, null);
  }

  async add(payload, key) {
    if (this.busy) return;
    this.message = null;
    this.busy = true;
    this.render();
    try {
      const added = await call('add', payload);
      this.message = { kind: 'ok', text: tr('weather.add.success', { name: added.name }) };
      if (key) this.added.add(key);
      else this.manual = { name: '', latitude: '', longitude: '' };
    } catch (e) {
      this.message = { kind: 'error', text: errorText(e) };
    }
    this.busy = false;
    this.render();
  }
}

if (!customElements.get('weather-add-page')) customElements.define('weather-add-page', WeatherAddPage);
