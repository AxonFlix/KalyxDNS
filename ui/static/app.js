'use strict';

/* KalyxDNS control panel — dependency-free vanilla JavaScript. */
(function () {
  const TOKEN_META = document.querySelector('meta[name="kalyx-token"]');
  const TOKEN = TOKEN_META ? TOKEN_META.content : '';
  const MAX_LOGS = 1000;
  const I18N = window.KalyxI18n;
  const t = I18N.t;

  const TAB_META = {
    status: { titleKey: 'tab.status.title', subtitleKey: 'tab.status.subtitle' },
    servers: { titleKey: 'tab.servers.title', subtitleKey: 'tab.servers.subtitle' },
    rules: { titleKey: 'tab.rules.title', subtitleKey: 'tab.rules.subtitle' },
    logs: { titleKey: 'tab.logs.title', subtitleKey: 'tab.logs.subtitle' },
    settings: { titleKey: 'tab.settings.title', subtitleKey: 'tab.settings.subtitle' }
  };

  const ROLE_META = {
    active: { labelKey: 'role.active', cls: 'good' },
    standby: { labelKey: 'role.standby', cls: 'info' },
    offline: { labelKey: 'role.offline', cls: 'bad' },
    disabled: { labelKey: 'role.disabled', cls: '' }
  };

  const OUTCOME_CLASS = {
    HIT: 'hit',
    MISS: 'miss',
    STALE: 'stale',
    BLOCK: 'block',
    FILTER: 'filter',
    ERROR: 'error'
  };

  const PROTOCOL_META = {
    doh: { label: 'DoH', cls: 'doh' },
    dot: { label: 'DoT', cls: 'dot' },
    udp: { label: 'UDP', cls: 'udp' }
  };

  const PROTOCOL_HINTS = {
    doh: {
      placeholder: 'https://dns.example.com/dns-query',
      hintKey: 'server.hint.doh'
    },
    dot: {
      placeholder: 'dns.example.com:853',
      hintKey: 'server.hint.dot'
    },
    udp: {
      placeholder: '1.1.1.1:53',
      hintKey: 'server.hint.udp'
    }
  };

  const ui = {
    data: null,
    activeTab: 'status',
    stateBusy: false,
    stateSeq: 0,
    stateAppliedSeq: 0,
    connectionLost: false,
    connectionMessage: '',
    logs: [],
    lastSeq: 0,
    logsBusy: false,
    logsGeneration: 0,
    logFilter: '',
    logOutcome: 'all',
    settingsDirty: false,
    settingsLoaded: false,
    settingsBusy: false,
    autoBusy: false,
    startupBusy: false,
    installBusy: false,
    elevateBusy: false,
    languageBusy: false,
    restarting: false,
    reloadScheduled: false,
    checkBusy: false,
    flushBusy: false,
    restoreBusy: false,
    clearLogsBusy: false,
    ruleMoveBusy: false,
    modal: {
      open: false,
      submitting: false,
      previousFocus: null,
      onClose: null
    }
  };

  let nf0;
  let nf1;
  let nf2;
  let clockFmt;

  function setupFormatters() {
    const locale = I18N.getLang() === 'tr' ? 'tr-TR' : 'en-US';
    nf0 = new Intl.NumberFormat(locale, { maximumFractionDigits: 0 });
    nf1 = new Intl.NumberFormat(locale, { minimumFractionDigits: 1, maximumFractionDigits: 1 });
    nf2 = new Intl.NumberFormat(locale, { minimumFractionDigits: 2, maximumFractionDigits: 2 });
    clockFmt = new Intl.DateTimeFormat(locale, {
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
      hour12: false
    });
  }
  setupFormatters();

  function $(id) {
    return document.getElementById(id);
  }

  function esc(value) {
    return String(value == null ? '' : value).replace(/[&<>"']/g, function (ch) {
      return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[ch];
    });
  }

  function truncate(value, max) {
    const text = String(value == null ? '' : value);
    if (text.length <= max) return text;
    return text.slice(0, Math.max(0, max - 1)) + '…';
  }

  function baseName(value) {
    const text = String(value || '');
    if (!text) return '—';
    const parts = text.split(/[\\/]/);
    return parts[parts.length - 1] || '—';
  }

  function setText(id, value) {
    const el = $(id);
    if (el && el.textContent !== String(value)) el.textContent = String(value);
  }

  function setValue(id, value) {
    const el = $(id);
    if (!el) return;
    const next = String(value == null ? '' : value);
    if (el.value !== next) el.value = next;
  }

  function setChecked(id, value) {
    const el = $(id);
    if (el) el.checked = Boolean(value);
  }

  function setTitle(id, title) {
    const el = $(id);
    if (el) el.title = title || '';
  }

  function formatNumber(value) {
    return nf0.format(Number(value) || 0);
  }

  function formatRTT(value) {
    if (value == null || !Number.isFinite(Number(value))) return '—';
    const number = Number(value);
    return (number < 10 ? nf2.format(number) : nf1.format(number)) + ' ms';
  }

  function formatDuration(value) {
    if (value == null || !Number.isFinite(Number(value))) return '—';
    const number = Number(value);
    return (number < 10 ? nf2.format(number) : nf1.format(number)) + ' ms';
  }

  function formatPercent(fraction) {
    if (fraction == null || !Number.isFinite(Number(fraction))) return '—';
    return nf1.format(Number(fraction) * 100) + '%';
  }

  function formatLogTime(iso) {
    const date = new Date(iso);
    if (Number.isNaN(date.getTime())) return '—';
    return clockFmt.format(date) + '.' + String(date.getMilliseconds()).padStart(3, '0');
  }

  function shortTime(iso) {
    const date = new Date(iso);
    if (!iso || Number.isNaN(date.getTime())) return '';
    return clockFmt.format(date);
  }

  function protocolMeta(protocol) {
    const key = String(protocol || '').toLowerCase();
    return PROTOCOL_META[key] || { label: key ? key.toUpperCase() : '—', cls: 'udp' };
  }

  function roleMeta(role) {
    const meta = ROLE_META[role];
    if (!meta) return { label: '—', cls: '' };
    return { label: t(meta.labelKey), cls: meta.cls };
  }

  function outcomeClass(outcome) {
    return OUTCOME_CLASS[String(outcome || 'MISS').toUpperCase()] || 'miss';
  }

  function rcodeClass(rcode) {
    switch (String(rcode || '').toUpperCase()) {
      case 'NOERROR':
        return 'good';
      case 'NXDOMAIN':
        return 'warn';
      case 'SERVFAIL':
      case 'REFUSED':
      case 'FORMERR':
      case 'NOTIMP':
        return 'bad';
      default:
        return '';
    }
  }

  function patternKind(pattern) {
    const value = String(pattern || '');
    if (value === '*') return t('rules.pattern.all');
    if (value.indexOf('*.') === 0) return t('rules.pattern.subdomains');
    if (value.indexOf('*') >= 0) return t('rules.pattern.wildcard');
    return t('rules.pattern.exact');
  }

  function listenerLabel(runtime) {
    const address = runtime.effective_dns_addr || '—';
    return address + (runtime.fallback_used ? t('listener.fallbackSuffix') : '') + (runtime.ipv6_bound ? ' · IPv6' : '');
  }

  function installDescription(runtime) {
    if (runtime.running_installed) return t('install.runningInstalled');
    if (runtime.installed) return t('install.installedSource');
    return t('install.notInstalled');
  }

  function startupHint(startup, auto) {
    if (startup.error) return startup.error;
    if (!startup.can_manage) {
      return startup.configured
        ? t('startup.hint.noManageConfigured')
        : t('startup.hint.noManageOff');
    }
    if (!startup.configured) return t('startup.hint.off');
    let hint = t('startup.hint.configured');
    if (auto && (auto.desired || auto.active)) hint += t('startup.hint.auto');
    return hint;
  }

  function autoDNSHint(auto) {
    if (auto.error) return auto.error;
    if (!auto.compatible) return auto.reason || t('dns.adminRequired');
    if (auto.active) {
      const adapters = Array.isArray(auto.adapter_names) && auto.adapter_names.length
        ? t('dns.adaptersSuffix', { adapters: auto.adapter_names.join(', ') })
        : '';
      return t('dns.redirected') + adapters;
    }
    if (auto.desired) return t('dns.pending');
    return t('dns.off');
  }

  function updateLanguageSwitch() {
    document.querySelectorAll('[data-language]').forEach(function (button) {
      const active = button.dataset.language === I18N.getLang();
      button.classList.toggle('active', active);
      button.setAttribute('aria-pressed', active ? 'true' : 'false');
    });
  }

  function applyLanguage(language, rerender) {
    const target = I18N.normalize(language);
    if (!target) return false;
    const changed = target !== I18N.getLang();
    I18N.setLang(target);
    setupFormatters();
    updateLanguageSwitch();
    const meta = TAB_META[ui.activeTab];
    if (meta) {
      setText('page-title', t(meta.titleKey));
      setText('page-subtitle', t(meta.subtitleKey));
    }
    if (rerender && changed) {
      if (ui.data) {
        renderState();
        renderLogs();
      } else {
        renderBanners();
      }
      updateLanguageSwitch();
    }
    return changed;
  }

  function syncLanguageFromState(data) {
    if (ui.languageBusy || !data || !data.runtime) return false;
    const target = I18N.normalize(data.runtime.language);
    if (!target) return false;
    if (target === I18N.getLang()) return false;
    applyLanguage(target, false);
    I18N.savePreference(target);
    return true;
  }

  async function handleLanguageSelection(language) {
    if (ui.languageBusy) return;
    const target = I18N.normalize(language);
    if (!target || target === I18N.getLang()) return;
    const previous = I18N.getLang();
    ui.languageBusy = true;
    applyLanguage(target, true);
    try {
      await api('/api/system/language', { method: 'POST', body: { language: target } });
      I18N.savePreference(target);
      if (ui.data && ui.data.runtime) ui.data.runtime.language = target;
      if (ui.stateBusy) ui.stateAppliedSeq = ui.stateSeq + 1;
    } catch (error) {
      applyLanguage(previous, true);
      if (error.network || error.status === 401) noteConnectionError(error);
      toast(t('settings.languageFailed'), 'error');
    } finally {
      ui.languageBusy = false;
      await refreshState();
    }
  }

  async function api(path, options) {
    const opts = options || {};
    const fetchOpts = {
      method: opts.method || 'GET',
      headers: {
        Accept: 'application/json',
        'X-Kalyx-Token': TOKEN
      },
      cache: 'no-store'
    };
    if (opts.body !== undefined) {
      fetchOpts.headers['Content-Type'] = 'application/json';
      fetchOpts.body = JSON.stringify(opts.body);
    }
    let response;
    try {
      response = await fetch(path, fetchOpts);
    } catch (error) {
      const err = new Error(t('api.networkError'));
      err.network = true;
      throw err;
    }
    let payload = null;
    const text = await response.text();
    if (text) {
      try {
        payload = JSON.parse(text);
      } catch (parseError) {
        payload = null;
      }
    }
    if (!response.ok) {
      let message = payload && (payload.error || payload.message)
        ? (payload.error || payload.message)
        : t('api.requestFailed', { status: response.status });
      if (response.status === 401) message = t('api.sessionRenewed');
      const err = new Error(message);
      err.status = response.status;
      throw err;
    }
    return payload;
  }

  /* Toasts ----------------------------------------------------------------- */
  function dismissToast(el) {
    if (!el || !el.isConnected) return;
    el.classList.add('leaving');
    window.setTimeout(function () {
      if (el.isConnected) el.remove();
    }, 160);
  }

  function toast(message, type) {
    const root = $('toasts');
    if (!root) return;
    const kind = type === 'success' || type === 'error' ? type : 'info';
    const el = document.createElement('div');
    el.className = 'toast ' + kind;
    el.setAttribute('role', kind === 'error' ? 'alert' : 'status');
    const text = document.createElement('span');
    text.className = 'toast-text';
    text.textContent = message;
    const close = document.createElement('button');
    close.type = 'button';
    close.className = 'text-btn';
    close.textContent = t('common.close');
    close.setAttribute('aria-label', t('toast.closeAria'));
    close.addEventListener('click', function () {
      dismissToast(el);
    });
    el.appendChild(text);
    el.appendChild(close);
    root.appendChild(el);
    while (root.children.length > 4) root.removeChild(root.firstChild);
    window.setTimeout(function () {
      dismissToast(el);
    }, kind === 'error' ? 7000 : 4000);
  }

  /* Modal infrastructure --------------------------------------------------- */
  function focusableIn(container) {
    if (!container) return [];
    return Array.prototype.slice.call(
      container.querySelectorAll('button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), a[href]')
    ).filter(function (el) {
      return !el.closest('[hidden]');
    });
  }

  function openModal(options) {
    if (ui.modal.open) closeModal(true);
    const root = $('modal-root');
    const content = $('modal-content');
    if (!root || !content) return;
    ui.modal.previousFocus = document.activeElement;
    ui.modal.onClose = typeof options.onClose === 'function' ? options.onClose : null;
    ui.modal.submitting = false;
    $('modal-title').textContent = options.title || '';
    content.innerHTML = options.html || '';
    const error = $('modal-error');
    if (error) {
      error.hidden = true;
      error.textContent = '';
    }
    root.hidden = false;
    ui.modal.open = true;
    document.body.classList.add('modal-open');
    if (typeof options.onMount === 'function') options.onMount(content);
    window.setTimeout(function () {
      if (!ui.modal.open) return;
      const items = focusableIn(content);
      if (items.length) items[0].focus();
    }, 0);
  }

  function closeModal(force) {
    if (!ui.modal.open) return;
    if (ui.modal.submitting && !force) return;
    const root = $('modal-root');
    const content = $('modal-content');
    if (root) root.hidden = true;
    if (content) content.innerHTML = '';
    document.body.classList.remove('modal-open');
    const callback = ui.modal.onClose;
    const previous = ui.modal.previousFocus;
    ui.modal.open = false;
    ui.modal.onClose = null;
    ui.modal.submitting = false;
    ui.modal.previousFocus = null;
    if (previous && previous.isConnected && typeof previous.focus === 'function') previous.focus();
    if (callback) callback();
  }

  function setModalError(message) {
    const error = $('modal-error');
    if (!error) return;
    error.textContent = message || '';
    error.hidden = !message;
  }

  function beginModalSubmit(form) {
    ui.modal.submitting = true;
    const submit = form.querySelector('button[type="submit"]');
    if (submit) {
      submit.disabled = true;
      submit.dataset.label = submit.textContent;
      submit.textContent = t('common.saving');
    }
  }

  function endModalSubmit(form) {
    ui.modal.submitting = false;
    const submit = form.querySelector('button[type="submit"]');
    if (submit) {
      submit.disabled = false;
      if (submit.dataset.label) submit.textContent = submit.dataset.label;
    }
  }

  function confirmDialog(options) {
    return new Promise(function (resolve) {
      let settled = false;
      function finish(value) {
        if (settled) return;
        settled = true;
        resolve(value);
      }
      const html = '<p class="modal-body-text">' + esc(options.message || '') + '</p>' +
        '<div class="modal-actions">' +
        '<button class="btn" type="button" data-confirm="cancel">' + esc(t('common.cancel')) + '</button>' +
        '<button class="btn primary" type="button" data-confirm="ok">' + esc(options.confirmLabel || t('common.confirm')) + '</button>' +
        '</div>';
      openModal({
        title: options.title || t('common.confirmTitle'),
        html: html,
        onClose: function () { finish(false); },
        onMount: function (content) {
          const cancel = content.querySelector('[data-confirm="cancel"]');
          const ok = content.querySelector('[data-confirm="ok"]');
          if (cancel) cancel.addEventListener('click', function () {
            finish(false);
            closeModal(true);
          });
          if (ok) ok.addEventListener('click', function () {
            finish(true);
            closeModal(true);
          });
        }
      });
    });
  }

  /* Tabs ------------------------------------------------------------------- */
  function validTab(name) {
    return Object.prototype.hasOwnProperty.call(TAB_META, name);
  }

  function activateTab(name, focus) {
    const tab = validTab(name) ? name : 'status';
    ui.activeTab = tab;
    const meta = TAB_META[tab];
    setText('page-title', t(meta.titleKey));
    setText('page-subtitle', t(meta.subtitleKey));
    document.querySelectorAll('.nav-item').forEach(function (button) {
      const active = button.dataset.tab === tab;
      button.classList.toggle('active', active);
      button.setAttribute('aria-selected', active ? 'true' : 'false');
      button.tabIndex = active ? 0 : -1;
    });
    document.querySelectorAll('.tab-panel').forEach(function (panel) {
      panel.hidden = panel.id !== 'tab-' + tab;
    });
    const hash = '#' + tab;
    if (window.location.hash !== hash) {
      try {
        window.history.replaceState(null, '', hash);
      } catch (error) {
        window.location.hash = hash;
      }
    }
    if (focus) {
      const button = $('nav-' + tab);
      if (button) button.focus();
    }
    if (tab === 'logs') refreshLogs(true);
  }

  function onNavKeydown(event) {
    const keys = ['ArrowUp', 'ArrowLeft', 'ArrowDown', 'ArrowRight', 'Home', 'End'];
    if (keys.indexOf(event.key) === -1) return;
    const names = Object.keys(TAB_META);
    let current = names.indexOf(ui.activeTab);
    if (current < 0) current = 0;
    switch (event.key) {
      case 'ArrowUp':
      case 'ArrowLeft':
        current = (current - 1 + names.length) % names.length;
        break;
      case 'ArrowDown':
      case 'ArrowRight':
        current = (current + 1) % names.length;
        break;
      case 'Home':
        current = 0;
        break;
      case 'End':
        current = names.length - 1;
        break;
    }
    event.preventDefault();
    activateTab(names[current], true);
  }

  /* Connection and polling -------------------------------------------------- */
  function scheduleReload() {
    if (ui.reloadScheduled) return;
    ui.reloadScheduled = true;
    window.setTimeout(function () {
      window.location.reload();
    }, 1100);
  }

  function noteConnectionError(error) {
    if (!error) return;
    if (error.status === 401) {
      setConnectionLost(true, t('api.sessionRenewed'));
      if (ui.restarting) scheduleReload();
      return;
    }
    if (error.network) {
      setConnectionLost(true, t('connection.restarting'));
      return;
    }
    setConnectionLost(true, error.message || t('api.networkError'));
  }

  function failAction(error) {
    if (!error) return;
    if (error.network || error.status === 401) noteConnectionError(error);
    toast(error.message || t('error.actionFailed'), 'error');
  }

  function setConnectionLost(lost, message) {
    const nextLost = Boolean(lost);
    const nextMessage = message || '';
    if (ui.connectionLost === nextLost && ui.connectionMessage === nextMessage) return;
    ui.connectionLost = nextLost;
    ui.connectionMessage = nextMessage;
    renderBanners();
  }

  async function refreshState() {
    if (ui.stateBusy) return;
    ui.stateBusy = true;
    const seq = ++ui.stateSeq;
    try {
      const data = await api('/api/state');
      if (seq < ui.stateAppliedSeq) return;
      ui.stateAppliedSeq = seq;
      ui.data = data;
      const languageChanged = syncLanguageFromState(data);
      ui.connectionLost = false;
      ui.connectionMessage = '';
      renderState();
      if (languageChanged) renderLogs();
    } catch (error) {
      noteConnectionError(error);
    } finally {
      ui.stateBusy = false;
    }
  }

  async function refreshLogs(forceRender) {
    if (ui.logsBusy) return;
    ui.logsBusy = true;
    const generation = ui.logsGeneration;
    try {
      const data = await api('/api/logs?after=' + encodeURIComponent(String(ui.lastSeq)));
      if (generation !== ui.logsGeneration) return;
      const entries = data && Array.isArray(data.logs) ? data.logs : [];
      const fresh = entries.filter(function (entry) {
        return entry && Number.isFinite(Number(entry.seq)) && Number(entry.seq) > ui.lastSeq;
      });
      if (fresh.length) {
        ui.logs = ui.logs.concat(fresh);
        if (ui.logs.length > MAX_LOGS) {
          ui.logs.splice(0, ui.logs.length - MAX_LOGS);
        }
      }
      const last = Number(data && data.last_seq);
      if (Number.isFinite(last) && last > ui.lastSeq) ui.lastSeq = last;
      fresh.forEach(function (entry) {
        const seq = Number(entry.seq);
        if (Number.isFinite(seq) && seq > ui.lastSeq) ui.lastSeq = seq;
      });
      if (fresh.length || forceRender) renderLogs();
    } catch (error) {
      noteConnectionError(error);
    } finally {
      ui.logsBusy = false;
    }
  }

  async function stateLoop() {
    await refreshState();
    window.setTimeout(stateLoop, document.hidden ? 5000 : 1500);
  }

  async function logsLoop() {
    await refreshLogs(false);
    window.setTimeout(logsLoop, document.hidden ? 5000 : 650);
  }

  /* Banners ---------------------------------------------------------------- */
  function renderBanners() {
    const root = $('banners');
    if (!root) return;
    let html = '';

    function add(kind, title, message, actionHtml) {
      html += '<div class="banner ' + kind + '">' +
        '<div class="banner-body"><strong>' + esc(title) + '</strong> ' + esc(message) + '</div>' +
        (actionHtml || '') +
        '</div>';
    }

    if (ui.restarting) {
      add('info', t('banner.restarting.title'), t('banner.restarting.message'));
      root.innerHTML = html;
      return;
    }

    if (ui.connectionLost) {
      add('error', t('banner.connection.title'), ui.connectionMessage || t('api.networkError'),
        '<button class="btn sm" type="button" data-action="reload-page">' + esc(t('banner.reload')) + '</button>');
      root.innerHTML = html;
      return;
    }

    const data = ui.data;
    if (!data) {
      root.innerHTML = '';
      return;
    }
    const runtime = data.runtime || {};
    const auto = data.auto_dns || {};
    const startup = data.startup || {};
    const servers = Array.isArray(data.servers) ? data.servers : [];

    if (runtime.data_dir_fallback) {
      let message = t('banner.dataDir.primaryUnavailable', { dir: runtime.data_dir_primary || '—' }) + ' ';
      message += runtime.data_dir_temporary
        ? t('banner.dataDir.usingTemporary', { dir: runtime.data_dir || '—' })
        : t('banner.dataDir.usingAlternative', { dir: runtime.data_dir || '—' });
      message += ' ';
      if (runtime.data_dir_temporary) message += t('banner.dataDir.notPersistent') + ' ';
      message += t('banner.dataDir.disabled');
      add('warning', t('banner.dataDir.title'), message,
        '<button class="btn sm" type="button" data-tab-link="settings">' + esc(t('banner.dataDir.openDiagnostics')) + '</button>');
    }

    if (runtime.fallback_used) {
      const parts = [];
      if (runtime.fallback_reason && I18N.getLang() === 'tr') {
        const reason = String(runtime.fallback_reason).trim();
        parts.push(/[.!?]$/.test(reason) ? reason : reason + '.');
      } else {
        parts.push(t('banner.fallback.primaryUnavailable'));
      }
      if (runtime.fallback_owner) parts.push(t('banner.fallback.owner', { owner: runtime.fallback_owner }));
      parts.push(t('banner.fallback.message', { addr: runtime.effective_dns_addr || '—' }));
      add('warning', t('banner.fallback.title'), parts.join(' '));
    }

    if (!runtime.is_admin) {
      add('warning', t('banner.admin.title'), t('banner.admin.message'),
        '<button class="btn sm" type="button" data-action="elevate"' + (ui.elevateBusy ? ' disabled' : '') + '>' +
        esc(ui.elevateBusy ? t('banner.admin.elevating') : t('banner.admin.elevate')) + '</button>');
    }

    if (auto.error) {
      add('error', t('banner.autoError.title'), auto.error,
        '<button class="btn sm" type="button" data-action="restore-dns"' + (ui.restoreBusy ? ' disabled' : '') + '>' + esc(t('dns.restore')) + '</button>');
    }

    if (startup.error) {
      add('warning', t('banner.startup.title'), startup.error);
    }

    if (data.initialized && !servers.some(function (server) { return server.enabled; })) {
      const noServers = servers.length === 0;
      add('warning', noServers ? t('banner.noServers.title') : t('banner.noEnabledServers.title'),
        noServers ? t('banner.noServers.message') : t('banner.noEnabledServers.message'),
        '<button class="btn sm" type="button" data-tab-link="servers">' + esc(t('banner.openServers')) + '</button>');
    }

    root.innerHTML = html;
  }

  /* Rendering -------------------------------------------------------------- */
  function renderState() {
    if (!ui.data) return;
    renderCounts();
    renderStatus();
    renderServers();
    renderRules();
    renderSettings();
    renderBanners();
  }

  function renderCounts() {
    const data = ui.data || {};
    const servers = Array.isArray(data.servers) ? data.servers : [];
    const rules = Array.isArray(data.rules) ? data.rules : [];
    const enabledServers = servers.filter(function (server) { return server.enabled; }).length;
    const enabledRules = rules.filter(function (rule) { return rule.enabled; }).length;
    setText('nav-servers-count', enabledServers + '/' + servers.length);
    setText('nav-rules-count', enabledRules + '/' + rules.length);
    const version = data.runtime && data.runtime.version ? data.runtime.version : '1.1.0';
    setText('side-version', 'v' + version);
  }

  function updateInstallButtons(runtime) {
    const installed = Boolean(runtime.installed);
    const running = Boolean(runtime.running_installed);
    const admin = Boolean(runtime.is_admin);
    document.querySelectorAll('[data-action="install"]').forEach(function (button) {
      if (running) {
        button.hidden = true;
        return;
      }
      button.hidden = false;
      button.disabled = ui.installBusy || !admin;
      button.textContent = ui.installBusy
        ? t('settings.installButtonInstalling')
        : (installed ? t('settings.installButtonUpdate') : t('status.installButton'));
      if (!admin) {
        button.title = t('settings.adminRequired');
      } else {
        button.removeAttribute('title');
      }
    });
  }

  function updateRestoreButtons() {
    document.querySelectorAll('[data-action="restore-dns"]').forEach(function (button) {
      button.disabled = ui.restoreBusy;
    });
  }

  function renderStatus() {
    const data = ui.data;
    const runtime = data.runtime || {};
    const auto = data.auto_dns || {};
    const best = data.best || {};
    const startup = data.startup || {};
    const metrics = data.metrics || {};
    const cache = data.cache || {};
    const serverList = Array.isArray(data.servers) ? data.servers : [];

    setText('status-listener', listenerLabel(runtime));
    setText('status-admin', runtime.is_admin ? t('common.admin') : t('common.standardUser'));

    setText('status-dns', auto.active ? t('dns.redirected') : (auto.desired ? t('dns.pending') : t('dns.off')));
    let dnsDetail = '';
    if (auto.active && Array.isArray(auto.adapter_names) && auto.adapter_names.length) {
      dnsDetail = auto.adapter_names.join(', ');
    } else if (auto.error) {
      dnsDetail = auto.error;
    } else if (!auto.compatible) {
      dnsDetail = auto.reason || t('dns.adminRequired');
    } else if (auto.desired) {
      dnsDetail = t('dns.pendingDetail');
    }
    setText('status-dns-detail', dnsDetail);
    setTitle('status-dns-detail', dnsDetail);

    if (best.available) {
      setText('status-best', best.name || '—');
      setText('status-best-rtt', best.has_rtt ? formatRTT(best.rtt_ms) : t('metric.measuring'));
    } else {
      setText('status-best', serverList.length ? t('metric.noHealthy') : t('metric.noServer'));
      setText('status-best-rtt', '');
    }

    setText('status-adapters', Array.isArray(auto.adapter_names) && auto.adapter_names.length
      ? auto.adapter_names.join(', ')
      : '—');

    setText('status-install', installDescription(runtime));
    setTitle('status-install', runtime.installed_exe || runtime.install_dir || '');
    setText('status-exe', baseName(runtime.exe_path));
    setTitle('status-exe', runtime.exe_path || '');
    setText('status-startup', startup.configured ? t('startup.summary') : t('startup.hint.off'));
    if (startup.error) setTitle('status-startup', startup.error);
    else setTitle('status-startup', startupHint(startup));
    setText('status-startup-target', startup.configured && startup.target ? baseName(startup.target) : '—');
    setTitle('status-startup-target', startup.configured ? (startup.target || '') : '');
    setText('status-data-dir', runtime.data_dir || '—');
    setTitle('status-data-dir', runtime.data_dir || '');

    const queries = Number(metrics.queries) || 0;
    const hits = Number(metrics.cache_hits) || 0;
    const staleHits = Number(metrics.stale_hits) || 0;
    const misses = Number(metrics.cache_misses) || 0;
    const lookups = hits + staleHits + misses;
    const cacheEntries = Number(cache.entries) || 0;
    const cacheMax = Number(cache.max_entries) || 0;
    setText('metric-queries', formatNumber(queries));
    setText('metric-cache-hit', lookups > 0 ? formatPercent((hits + staleHits) / lookups) : '—');
    let cacheNote = t('metric.cacheNote', { used: formatNumber(cacheEntries), max: formatNumber(cacheMax) });
    if (staleHits > 0) cacheNote += ' · ' + t('metric.staleNote', { count: formatNumber(staleHits) });
    setText('metric-cache-note', cacheNote);
    setText('metric-errors', formatNumber(metrics.errors));
    setText('metric-errors-note', queries > 0 ? t('metric.responded', { count: formatNumber(metrics.completed) }) : '');
    setText('metric-blocked', formatNumber(metrics.blocked));

    updateInstallButtons(runtime);
    updateRestoreButtons();
  }

  function renderServers() {
    const servers = Array.isArray(ui.data.servers) ? ui.data.servers : [];
    const tbody = $('server-tbody');
    const table = $('server-table');
    const empty = $('server-empty');
    if (!tbody || !table || !empty) return;
    if (!servers.length) {
      tbody.innerHTML = '';
      table.hidden = true;
      empty.hidden = false;
      return;
    }
    table.hidden = false;
    empty.hidden = true;
    tbody.innerHTML = servers.map(function (server) {
      const proto = protocolMeta(server.protocol);
      const role = roleMeta(server.role);
      const enabled = Boolean(server.enabled);
      const hasRTT = Boolean(server.has_rtt);
      const attempts = (Number(server.successes) || 0) + (Number(server.failures) || 0);
      const bootstrap = Array.isArray(server.bootstrap) && server.bootstrap.length
        ? t('servers.bootstrap', { list: server.bootstrap.join(', ') })
        : '';
      const checked = server.last_checked_at ? t('servers.lastTest', { time: shortTime(server.last_checked_at) }) : '';
      const meta = [bootstrap, checked].filter(Boolean).join(' · ');
      let roleDetail = '';
      if (!enabled) roleDetail = t('servers.disabledByUser');
      else if (server.role === 'offline') roleDetail = server.last_error ? truncate(server.last_error, 96) : t('servers.consecutiveFailures');
      else if (Number(server.consecutive_failures) > 0) {
        roleDetail = t('servers.consecutiveCount', { count: Number(server.consecutive_failures) });
      } else if (server.role === 'active') roleDetail = t('status.best');
      else roleDetail = t('servers.ready');

      const successText = attempts > 0
        ? '<span class="mono">' + esc(formatPercent(Number(server.success_rate) || 0)) + '</span>' +
          '<span class="cell-sub">' + esc(formatNumber(server.successes)) + '/' + esc(formatNumber(attempts)) + '</span>'
        : '<span class="muted">—</span><span class="cell-sub">' + esc(t('servers.noTests')) + '</span>';
      const rttText = hasRTT
        ? '<span class="mono">' + esc(formatRTT(server.rtt_ms)) + '</span><span class="cell-sub">EWMA</span>'
        : '<span class="muted">—</span><span class="cell-sub">' + esc(t('servers.noMeasurement')) + '</span>';

      return '<tr>' +
        '<td><div class="server-cell">' +
          '<span class="proto ' + esc(proto.cls) + '">' + esc(proto.label) + '</span>' +
          '<div>' +
            '<div class="entity-title">' + esc(server.name || '—') + '</div>' +
            '<span class="cell-sub mono">' + esc(server.address || '—') + '</span>' +
            (meta ? '<span class="cell-sub">' + esc(meta) + '</span>' : '') +
          '</div>' +
        '</div></td>' +
        '<td class="num">' + rttText + '</td>' +
        '<td class="num">' + successText + '</td>' +
        '<td><span class="badge ' + esc(role.cls) + '">' + esc(role.label) + '</span>' +
          '<span class="cell-sub' + (enabled && server.role === 'offline' ? ' error' : '') + '" title="' + esc(server.last_error || roleDetail) + '">' + esc(truncate(roleDetail, 100)) + '</span></td>' +
        '<td class="actions-col"><div class="row-actions">' +
          '<label class="switch small" title="' + esc(enabled ? t('servers.disable') : t('servers.enable')) + '">' +
            '<input type="checkbox" data-action="toggle-server" data-id="' + esc(server.id) + '" aria-label="' + esc(t('servers.toggleAria', { name: server.name || t('common.server') })) + '"' + (enabled ? ' checked' : '') + '>' +
            '<span class="switch-track" aria-hidden="true"></span>' +
          '</label>' +
          '<button class="text-btn" type="button" data-action="edit-server" data-id="' + esc(server.id) + '">' + esc(t('common.edit')) + '</button>' +
          '<button class="text-btn danger" type="button" data-action="delete-server" data-id="' + esc(server.id) + '">' + esc(t('common.delete')) + '</button>' +
        '</div></td>' +
      '</tr>';
    }).join('');
  }

  function renderRules() {
    const rules = Array.isArray(ui.data.rules) ? ui.data.rules : [];
    const servers = Array.isArray(ui.data.servers) ? ui.data.servers : [];
    const tbody = $('rule-tbody');
    const table = $('rule-table');
    const empty = $('rule-empty');
    if (!tbody || !table || !empty) return;
    if (!rules.length) {
      tbody.innerHTML = '';
      table.hidden = true;
      empty.hidden = false;
      return;
    }
    table.hidden = false;
    empty.hidden = true;

    const serverById = {};
    servers.forEach(function (server) {
      serverById[server.id] = server;
    });

    tbody.innerHTML = rules.map(function (rule, index) {
      const action = rule.action || 'auto';
      let targetHtml = '';
      if (action === 'server') {
        const target = serverById[rule.server_id];
        targetHtml = '<span class="badge info">' + esc(t('rules.target.server')) + '</span>' +
          '<span class="cell-sub target-name">' + esc(target ? target.name : t('rules.target.unknownServer')) + '</span>' +
          (target ? '<span class="cell-sub mono">' + esc(target.address) + '</span>' : '');
      } else if (action === 'block') {
        targetHtml = '<span class="badge bad">' + esc(t('rules.action.block')) + '</span>' +
          '<span class="cell-sub target-name">' + esc(rule.block_mode === 'empty' ? t('rules.block.empty') : t('rules.block.nxdomain')) + '</span>';
      } else {
        targetHtml = '<span class="badge accent">' + esc(t('status.best')) + '</span><span class="cell-sub target-name">' + esc(t('rules.target.pool')) + '</span>';
      }
      const enabled = Boolean(rule.enabled);
      return '<tr>' +
        '<td><div class="priority-cell"><span class="priority-num">#' + (index + 1) + '</span>' +
          '<div class="priority-actions">' +
            '<button class="mini-btn" type="button" data-action="move-rule" data-id="' + esc(rule.id) + '" data-direction="up" title="' + esc(t('rules.moveUp')) + '" aria-label="' + esc(t('rules.moveUpAria')) + '"' + (index === 0 ? ' disabled' : '') + '>↑</button>' +
            '<button class="mini-btn" type="button" data-action="move-rule" data-id="' + esc(rule.id) + '" data-direction="down" title="' + esc(t('rules.moveDown')) + '" aria-label="' + esc(t('rules.moveDownAria')) + '"' + (index === rules.length - 1 ? ' disabled' : '') + '>↓</button>' +
          '</div>' +
        '</div></td>' +
        '<td><div class="mono cell-main">' + esc(rule.pattern || '—') + '</div><span class="cell-sub">' + esc(patternKind(rule.pattern)) + '</span></td>' +
        '<td>' + targetHtml + '</td>' +
        '<td><div class="target-line"><span class="badge ' + (enabled ? 'good' : '') + '">' + esc(enabled ? t('common.enabled') : t('common.disabled')) + '</span>' +
          '<label class="switch small" title="' + esc(enabled ? t('servers.disable') : t('servers.enable')) + '">' +
            '<input type="checkbox" data-action="toggle-rule" data-id="' + esc(rule.id) + '" aria-label="' + esc(t('rules.toggleAria', { pattern: rule.pattern || t('rules.col.rule') })) + '"' + (enabled ? ' checked' : '') + '>' +
            '<span class="switch-track" aria-hidden="true"></span>' +
          '</label></div></td>' +
        '<td class="actions-col"><div class="row-actions">' +
          '<button class="text-btn" type="button" data-action="edit-rule" data-id="' + esc(rule.id) + '">' + esc(t('common.edit')) + '</button>' +
          '<button class="text-btn danger" type="button" data-action="delete-rule" data-id="' + esc(rule.id) + '">' + esc(t('common.delete')) + '</button>' +
        '</div></td>' +
      '</tr>';
    }).join('');
  }

  function renderLogs() {
    const tbody = $('log-tbody');
    const table = $('log-table');
    const empty = $('log-empty');
    const count = $('log-count');
    if (!tbody || !table || !empty) return;
    const query = ui.logFilter;
    const outcomeFilter = ui.logOutcome;
    const filtered = ui.logs.filter(function (entry) {
      const outcome = String(entry.cache || '').toUpperCase();
      if (outcomeFilter !== 'all' && outcome !== outcomeFilter) return false;
      if (!query) return true;
      const haystack = [entry.domain, entry.qtype, entry.server, entry.cache, entry.rcode, entry.rule, entry.detail]
        .join(' ')
        .toLowerCase();
      return haystack.indexOf(query) !== -1;
    });
    if (count) {
      count.textContent = filtered.length === ui.logs.length
        ? t('logs.count', { count: formatNumber(filtered.length) })
        : t('logs.filteredCount', { shown: formatNumber(filtered.length), total: formatNumber(ui.logs.length) });
    }
    if (!filtered.length) {
      tbody.innerHTML = '';
      table.hidden = true;
      empty.hidden = false;
      setText('log-empty-text', (query || outcomeFilter !== 'all')
        ? t('logs.emptyFiltered')
        : t('logs.empty'));
      return;
    }
    table.hidden = false;
    empty.hidden = true;
    let rows = '';
    for (let index = filtered.length - 1; index >= 0; index--) {
      const entry = filtered[index];
      const outcome = String(entry.cache || 'MISS').toUpperCase();
      const rcode = entry.rcode || '—';
      const server = entry.server || '—';
      let details = '';
      if (entry.rule) details += '<span class="cell-sub">' + esc(t('logs.rulePrefix', { rule: entry.rule })) + '</span>';
      if (entry.detail && outcome === 'ERROR') {
        details += '<span class="cell-sub error" title="' + esc(entry.detail) + '">' + esc(truncate(entry.detail, 90)) + '</span>';
      }
      rows += '<tr>' +
        '<td class="log-time">' + esc(formatLogTime(entry.time)) + '</td>' +
        '<td><span class="log-domain">' + esc(entry.domain || '—') + '</span></td>' +
        '<td><span class="qtype">' + esc(entry.qtype || '—') + '</span></td>' +
        '<td><span class="cell-main">' + esc(server) + '</span>' + details + '</td>' +
        '<td class="num mono">' + esc(formatDuration(entry.duration_ms)) + '</td>' +
        '<td><span class="badge ' + outcomeClass(outcome) + '">' + esc(outcome) + '</span></td>' +
        '<td><span class="badge ' + rcodeClass(rcode) + '">' + esc(rcode) + '</span></td>' +
        '</tr>';
    }
    tbody.innerHTML = rows;
  }

  function renderSettings() {
    const data = ui.data;
    if (!data) return;
    const runtime = data.runtime || {};
    const settings = data.settings || {};
    const network = data.network || {};
    const auto = data.auto_dns || {};
    const startup = data.startup || {};

    const autoSwitch = $('auto-dns-switch');
    if (autoSwitch) {
      if (!ui.autoBusy) autoSwitch.checked = Boolean(auto.desired);
      autoSwitch.disabled = ui.autoBusy || !auto.compatible;
    }
    setText('auto-dns-hint', ui.autoBusy ? t('settings.apply') : autoDNSHint(auto));

    const startupSwitch = $('startup-switch');
    if (startupSwitch) {
      if (!ui.startupBusy) startupSwitch.checked = Boolean(startup.configured);
      startupSwitch.disabled = ui.startupBusy || !startup.can_manage;
    }
    setText('startup-hint', ui.startupBusy ? t('settings.apply') : startupHint(startup, auto));

    setText('settings-install-state', installDescription(runtime));
    setTitle('settings-install-state', runtime.installed_exe || runtime.install_dir || '');
    updateInstallButtons(runtime);

    if (!ui.settingsLoaded || (!ui.settingsDirty && !ui.settingsBusy)) {
      setChecked('set-filter-aaaa', settings.filter_aaaa);
      setChecked('set-serve-stale', settings.serve_stale);
      setValue('set-min-ttl', settings.min_ttl_sec);
      setValue('set-max-ttl', settings.max_ttl_sec);
      setValue('set-stale-ttl', settings.stale_ttl_sec);
      setValue('set-cache-size', settings.cache_size);
      setValue('set-rtt-interval', settings.rtt_interval_sec);
      setValue('set-hedge-ms', settings.hedge_ms);
      setValue('set-query-timeout', settings.query_timeout_ms);
      setValue('set-listen-addr', network.listen_addr);
      setValue('set-fallback-addr', network.fallback_addr);
      setValue('set-api-port', network.api_port);
      setChecked('set-listen-ipv6', network.listen_ipv6);
      ui.settingsLoaded = true;
    }

    const pendingNote = $('network-pending-note');
    if (pendingNote) pendingNote.hidden = !runtime.network_pending;

    setText('diag-admin', runtime.is_admin ? t('common.admin') : t('common.standardUser'));
    setText('diag-listener', listenerLabel(runtime));
    if (runtime.fallback_used) {
      let portInfo = t('settings.portFallback', { addr: runtime.effective_dns_addr || '—' });
      if (runtime.fallback_reason && I18N.getLang() === 'tr') portInfo += t('settings.portReason', { reason: runtime.fallback_reason });
      if (runtime.fallback_owner) portInfo += t('settings.portOwner', { owner: runtime.fallback_owner });
      setText('diag-port', portInfo);
    } else {
      setText('diag-port', t('settings.portPrimary', { addr: runtime.effective_dns_addr || '—' }));
    }
    let dnsInfo = auto.active ? t('dns.redirected') : (auto.desired ? t('dns.pending') : t('dns.off'));
    if (auto.error) dnsInfo += t('settings.dnsErrorSuffix', { error: auto.error });
    setText('diag-system-dns', dnsInfo);
    setText('diag-statefile', runtime.state_path || '—');
    renderDataDirDiagnostics(runtime);

    const version = runtime.version || '1.1.0';
    setText('info-version', version);
    setText('info-ui-url', runtime.ui_url || '—');
    setText('info-data-dir', runtime.data_dir || '—');
    setText('info-log-path', runtime.log_path || '—');
    setText('info-exe', runtime.exe_path || '—');
    setText('info-installed-exe', runtime.installed ? (runtime.installed_exe || '—') : t('install.notInstalledLower'));

    updateRestoreButtons();
    updateSaveState();
  }

  function updateSaveState() {
    const el = $('settings-save-state');
    if (!el) return;
    el.classList.toggle('is-dirty', ui.settingsDirty && !ui.settingsBusy);
    if (ui.settingsBusy) el.textContent = t('settings.saving');
    else if (ui.settingsDirty) el.textContent = t('settings.unsaved');
    else el.textContent = t('settings.savedAll');
  }

  function renderDataDirDiagnostics(runtime) {
    const block = $('data-dir-fallback-details');
    if (!block) return;
    const active = Boolean(runtime && runtime.data_dir_fallback);
    block.hidden = !active;
    if (!active) {
      setText('data-dir-reason', '');
      const stale = $('data-dir-attempts');
      if (stale) {
        stale.innerHTML = '';
        stale.hidden = true;
      }
      return;
    }
    setText('data-dir-reason', I18N.getLang() === 'tr' ? (runtime.data_dir_reason || '') : '');
    const list = $('data-dir-attempts');
    if (!list) return;
    const attempts = Array.isArray(runtime.data_dir_attempts) ? runtime.data_dir_attempts : [];
    list.innerHTML = attempts.map(function (attempt) {
      const item = attempt || {};
      const label = item.label ? String(item.label) : '—';
      let status = t('settings.attempt.unreachable');
      if (item.selected) status = item.temporary ? t('settings.attempt.usingTemporary') : t('settings.attempt.using');
      else if (item.error && I18N.getLang() === 'tr') status = String(item.error);
      return '<li><span class="attempt-label mono">' + esc(label) + '</span>' +
        '<span class="attempt-status">' + esc(status) + '</span></li>';
    }).join('');
    list.hidden = attempts.length === 0;
  }

  /* Settings form ---------------------------------------------------------- */
  function markSettingsDirty() {
    if (!ui.settingsDirty) {
      ui.settingsDirty = true;
      setSettingsError('');
    }
    updateSaveState();
  }

  function setSettingsError(message) {
    const error = $('settings-error');
    if (!error) return;
    error.textContent = message || '';
    error.hidden = !message;
  }

  function onSettingsFormEdited(event) {
    const target = event.target;
    if (!target || !target.matches) return;
    if (!target.matches('input, select, textarea')) return;
    if (target.id === 'auto-dns-switch' || target.id === 'startup-switch') return;
    markSettingsDirty();
  }

  function readInt(id, min, max, label) {
    const el = $(id);
    const raw = el ? String(el.value).trim() : '';
    if (!raw) throw new Error(t('settings.validation.empty', { label: label }));
    const value = Number(raw);
    if (!Number.isFinite(value) || !Number.isInteger(value) || value < min || value > max) {
      throw new Error(t('settings.validation.integer', { label: label, min: min, max: max }));
    }
    return value;
  }

  function collectSettingsPayload() {
    const listenAddr = $('set-listen-addr').value.trim();
    const fallbackAddr = $('set-fallback-addr').value.trim();
    if (!listenAddr) throw new Error(t('settings.error.listenEmpty'));
    if (!fallbackAddr) throw new Error(t('settings.error.fallbackEmpty'));
    return {
      filter_aaaa: $('set-filter-aaaa').checked,
      rtt_interval_sec: readInt('set-rtt-interval', 3, 3600, t('settings.rttInterval')),
      cache_size: readInt('set-cache-size', 100, 200000, t('settings.cacheSize')),
      min_ttl_sec: readInt('set-min-ttl', 0, 86400, t('settings.minTtl')),
      max_ttl_sec: readInt('set-max-ttl', 1, 604800, t('settings.maxTtl')),
      serve_stale: $('set-serve-stale').checked,
      stale_ttl_sec: readInt('set-stale-ttl', 60, 604800, t('settings.staleTtl')),
      hedge_ms: readInt('set-hedge-ms', 50, 5000, t('settings.hedge')),
      query_timeout_ms: readInt('set-query-timeout', 500, 15000, t('settings.queryTimeout')),
      network: {
        listen_addr: listenAddr,
        fallback_addr: fallbackAddr,
        listen_ipv6: $('set-listen-ipv6').checked,
        api_port: readInt('set-api-port', 1024, 65535, t('settings.apiPort'))
      }
    };
  }

  async function saveSettings(event) {
    event.preventDefault();
    if (ui.settingsBusy) return;
    const form = $('settings-form');
    if (form && typeof form.reportValidity === 'function' && !form.reportValidity()) return;
    let payload;
    try {
      payload = collectSettingsPayload();
    } catch (error) {
      setSettingsError(error.message);
      return;
    }
    ui.settingsBusy = true;
    setSettingsError('');
    updateSaveState();
    const save = $('btn-settings-save');
    const reset = $('btn-settings-reset');
    if (save) {
      save.disabled = true;
      save.textContent = t('common.saving');
    }
    if (reset) reset.disabled = true;
    try {
      await api('/api/settings', { method: 'PUT', body: payload });
      ui.settingsDirty = false;
      toast(t('settings.saved'), 'success');
    } catch (error) {
      if (error.network || error.status === 401) noteConnectionError(error);
      setSettingsError(error.message || t('settings.saveFailed'));
      if (error.network || error.status === 401) toast(error.message || t('api.networkError'), 'error');
    } finally {
      ui.settingsBusy = false;
      if (save) {
        save.disabled = false;
        save.textContent = t('common.save');
      }
      if (reset) reset.disabled = false;
      updateSaveState();
      await refreshState();
    }
  }

  function resetSettings() {
    if (ui.settingsBusy) return;
    ui.settingsDirty = false;
    ui.settingsLoaded = false;
    setSettingsError('');
    renderSettings();
    updateSaveState();
  }

  /* Navigation actions ----------------------------------------------------- */
  function findServer(id) {
    if (!ui.data || !Array.isArray(ui.data.servers)) return null;
    return ui.data.servers.find(function (server) { return server.id === id; }) || null;
  }

  function findRule(id) {
    if (!ui.data || !Array.isArray(ui.data.rules)) return null;
    return ui.data.rules.find(function (rule) { return rule.id === id; }) || null;
  }

  function serverPayload(server, enabled) {
    return {
      name: server.name,
      protocol: server.protocol,
      address: server.address,
      bootstrap: server.bootstrap || [],
      enabled: enabled === undefined ? server.enabled : Boolean(enabled)
    };
  }

  function rulePayload(rule, enabled) {
    const action = rule.action || 'auto';
    return {
      pattern: rule.pattern,
      action: action,
      server_id: action === 'server' ? (rule.server_id || '') : '',
      block_mode: action === 'block' ? (rule.block_mode || 'nxdomain') : '',
      enabled: enabled === undefined ? Boolean(rule.enabled) : Boolean(enabled)
    };
  }

  async function handleToggleServer(input) {
    const server = findServer(input.dataset.id);
    if (!server) return;
    const enabled = Boolean(input.checked);
    input.disabled = true;
    try {
      await api('/api/servers/' + encodeURIComponent(server.id), {
        method: 'PUT',
        body: serverPayload(server, enabled)
      });
      toast(t(enabled ? 'server.toast.enabled' : 'server.toast.disabled', { name: server.name }), 'success');
    } catch (error) {
      input.checked = !enabled;
      input.disabled = false;
      failAction(error);
    } finally {
      await refreshState();
    }
  }

  async function handleToggleRule(input) {
    const rule = findRule(input.dataset.id);
    if (!rule) return;
    const enabled = Boolean(input.checked);
    input.disabled = true;
    try {
      await api('/api/rules/' + encodeURIComponent(rule.id), {
        method: 'PUT',
        body: rulePayload(rule, enabled)
      });
      toast(t(enabled ? 'rules.toast.enabled' : 'rules.toast.disabled'), 'success');
    } catch (error) {
      failAction(error);
      input.checked = !enabled;
      input.disabled = false;
    } finally {
      await refreshState();
    }
  }

  async function handleMoveRule(id, direction) {
    if (ui.ruleMoveBusy) return;
    ui.ruleMoveBusy = true;
    try {
      await api('/api/rules/' + encodeURIComponent(id) + '/move', {
        method: 'POST',
        body: { direction: direction === 'up' ? 'up' : 'down' }
      });
      await refreshState();
    } catch (error) {
      failAction(error);
    } finally {
      ui.ruleMoveBusy = false;
    }
  }

  async function handleAutoDNSToggle(input) {
    if (ui.autoBusy || !ui.data) {
      input.checked = Boolean(ui.data && ui.data.auto_dns && ui.data.auto_dns.desired);
      return;
    }
    const desired = Boolean(input.checked);
    ui.autoBusy = true;
    input.disabled = true;
    setText('auto-dns-hint', t('settings.apply'));
    try {
      await api('/api/system/auto-dns', { method: 'POST', body: { enabled: desired } });
      toast(desired ? t('settings.autoDnsEnabled') : t('settings.autoDnsDisabled'), 'success');
    } catch (error) {
      input.checked = Boolean(ui.data && ui.data.auto_dns && ui.data.auto_dns.desired);
      failAction(error);
    } finally {
      ui.autoBusy = false;
      await refreshState();
    }
  }

  async function handleStartupToggle(input) {
    if (ui.startupBusy || !ui.data) {
      input.checked = Boolean(ui.data && ui.data.startup && ui.data.startup.configured);
      return;
    }
    const enabled = Boolean(input.checked);
    ui.startupBusy = true;
    input.disabled = true;
    setText('startup-hint', t('settings.apply'));
    try {
      await api('/api/system/startup', { method: 'POST', body: { enabled: enabled } });
      toast(enabled ? t('settings.startupEnabled') : t('settings.startupDisabled'), 'success');
    } catch (error) {
      input.checked = Boolean(ui.data && ui.data.startup && ui.data.startup.configured);
      failAction(error);
    } finally {
      ui.startupBusy = false;
      await refreshState();
    }
  }

  async function handleInstall() {
    if (ui.installBusy || !ui.data) return;
    const runtime = ui.data.runtime || {};
    if (!runtime.is_admin) {
      toast(t('settings.installAdminError'), 'error');
      return;
    }
    ui.installBusy = true;
    updateInstallButtons(runtime);
    try {
      await api('/api/system/install', { method: 'POST' });
      toast(t('settings.installSuccess'), 'success');
    } catch (error) {
      failAction(error);
    } finally {
      ui.installBusy = false;
      await refreshState();
    }
  }

  async function handleElevate() {
    if (ui.elevateBusy || ui.restarting) return;
    ui.elevateBusy = true;
    renderBanners();
    try {
      await api('/api/system/elevate', { method: 'POST' });
      ui.restarting = true;
      renderBanners();
      toast(t('banner.restarting.message'), 'info');
    } catch (error) {
      ui.elevateBusy = false;
      renderBanners();
      failAction(error);
    }
  }

  async function handleRestoreDNS() {
    if (ui.restoreBusy) return;
    ui.restoreBusy = true;
    updateRestoreButtons();
    try {
      await api('/api/system/restore-dns', { method: 'POST' });
      toast(t('settings.restoreSuccess'), 'success');
    } catch (error) {
      failAction(error);
    } finally {
      ui.restoreBusy = false;
      updateRestoreButtons();
      await refreshState();
    }
  }

  async function handleFlushCache() {
    if (ui.flushBusy) return;
    ui.flushBusy = true;
    const button = $('btn-flush-cache');
    if (button) button.disabled = true;
    try {
      await api('/api/cache/flush', { method: 'POST' });
      toast(t('settings.cacheFlushed'), 'success');
    } catch (error) {
      failAction(error);
    } finally {
      ui.flushBusy = false;
      if (button) button.disabled = false;
      await refreshState();
    }
  }

  async function handleCheckAll() {
    if (ui.checkBusy) return;
    ui.checkBusy = true;
    const button = $('btn-check-all');
    if (button) {
      button.disabled = true;
      button.textContent = t('servers.testing');
    }
    try {
      await api('/api/servers/check', { method: 'POST' });
      toast(t('servers.testsComplete'), 'success');
    } catch (error) {
      failAction(error);
    } finally {
      ui.checkBusy = false;
      if (button) {
        button.disabled = false;
        button.textContent = t('servers.testNow');
      }
      await refreshState();
    }
  }

  async function handleClearLogs() {
    if (ui.clearLogsBusy) return;
    ui.clearLogsBusy = true;
    const button = $('btn-clear-logs');
    if (button) button.disabled = true;
    try {
      const result = await api('/api/logs', { method: 'DELETE' });
      ui.logsGeneration++;
      ui.logs = [];
      ui.lastSeq = Number(result && result.last_seq) || 0;
      renderLogs();
      toast(t('logs.cleared'), 'success');
    } catch (error) {
      failAction(error);
    } finally {
      ui.clearLogsBusy = false;
      if (button) button.disabled = false;
    }
  }

  function handleRefresh() {
    refreshState();
    refreshLogs(true);
  }

  /* Modal actions ---------------------------------------------------------- */
  function openServerModal(server) {
    const editing = Boolean(server);
    const protocol = editing ? server.protocol : 'doh';
    const protoOptions = Object.keys(PROTOCOL_META).map(function (value) {
      return '<option value="' + esc(value) + '"' + (protocol === value ? ' selected' : '') + '>' + esc(PROTOCOL_META[value].label) + '</option>';
    }).join('');
    const values = {
      name: editing ? server.name : '',
      address: editing ? server.address : '',
      bootstrap: editing && Array.isArray(server.bootstrap) ? server.bootstrap.join(', ') : '',
      enabled: editing ? Boolean(server.enabled) : true
    };
    const hint = PROTOCOL_HINTS[protocol] || PROTOCOL_HINTS.doh;
    const html =
      '<form id="modal-form">' +
        '<div class="form-grid">' +
          '<label class="field" for="srv-name"><span class="field-label">' + esc(t('serverModal.name')) + '</span>' +
            '<input id="srv-name" type="text" maxlength="80" required value="' + esc(values.name) + '" autocomplete="off"></label>' +
          '<label class="field" for="srv-protocol"><span class="field-label">' + esc(t('serverModal.protocol')) + '</span>' +
            '<select id="srv-protocol">' + protoOptions + '</select></label>' +
          '<label class="field field-wide" for="srv-address"><span class="field-label">' + esc(t('serverModal.address')) + '</span>' +
            '<input id="srv-address" type="text" required value="' + esc(values.address) + '" autocomplete="off" placeholder="' + esc(hint.placeholder) + '">' +
            '<span class="field-hint" id="srv-address-hint">' + esc(t(hint.hintKey)) + '</span></label>' +
          '<label class="field field-wide" for="srv-bootstrap"><span class="field-label">' + esc(t('serverModal.bootstrapLabel')) + '</span>' +
            '<input id="srv-bootstrap" type="text" value="' + esc(values.bootstrap) + '" autocomplete="off" placeholder="1.1.1.1, 1.0.0.1">' +
            '<span class="field-hint">' + esc(t('serverModal.bootstrapHint')) + '</span></label>' +
        '</div>' +
        '<label class="checkbox-row"><input id="srv-enabled" type="checkbox"' + (values.enabled ? ' checked' : '') + '> ' + esc(t('common.enabled')) + '</label>' +
        '<div id="modal-error" class="form-error" hidden></div>' +
        '<div class="modal-actions">' +
          '<button class="btn" type="button" data-modal-close>' + esc(t('common.cancel')) + '</button>' +
          '<button class="btn primary" type="submit">' + esc(t('common.save')) + '</button>' +
        '</div>' +
      '</form>';
    openModal({
      title: editing ? t('serverModal.editTitle') : t('serverModal.addTitle'),
      html: html,
      onMount: function (content) {
        const form = content.querySelector('#modal-form');
        const protocolSelect = content.querySelector('#srv-protocol');
        const addressInput = content.querySelector('#srv-address');
        const addressHint = content.querySelector('#srv-address-hint');
        function applyProtocolHint() {
          const selectedHint = PROTOCOL_HINTS[protocolSelect.value] || PROTOCOL_HINTS.udp;
          addressInput.placeholder = selectedHint.placeholder;
          addressHint.textContent = t(selectedHint.hintKey);
        }
        protocolSelect.addEventListener('change', applyProtocolHint);
        form.addEventListener('submit', async function (event) {
          event.preventDefault();
          if (ui.modal.submitting) return;
          setModalError('');
          const name = content.querySelector('#srv-name').value.trim();
          const address = addressInput.value.trim();
          const bootstrap = content.querySelector('#srv-bootstrap').value.split(/[\s,;]+/).map(function (item) {
            return item.trim();
          }).filter(Boolean);
          if (!name) {
            setModalError(t('server.error.nameRequired'));
            return;
          }
          if (!address) {
            setModalError(t('server.error.addressRequired'));
            return;
          }
          const payload = {
            name: name,
            protocol: protocolSelect.value,
            address: address,
            bootstrap: bootstrap,
            enabled: content.querySelector('#srv-enabled').checked
          };
          beginModalSubmit(form);
          try {
            if (editing) {
              await api('/api/servers/' + encodeURIComponent(server.id), { method: 'PUT', body: payload });
            } else {
              await api('/api/servers', { method: 'POST', body: payload });
            }
            ui.modal.submitting = false;
            closeModal(true);
            toast(t(editing ? 'server.saved.updated' : 'server.saved.added'), 'success');
            await refreshState();
          } catch (error) {
            if (error.network || error.status === 401) noteConnectionError(error);
            setModalError(error.message || t('server.error.saveFailed'));
            endModalSubmit(form);
          }
        });
      }
    });
  }

  function openRuleModal(rule) {
    const editing = Boolean(rule);
    const action = editing ? (rule.action || 'auto') : 'auto';
    const servers = ui.data && Array.isArray(ui.data.servers) ? ui.data.servers : [];
    const serverOptions = servers.length
      ? servers.map(function (server) {
        const selected = editing && rule.server_id === server.id;
        return '<option value="' + esc(server.id) + '"' + (selected ? ' selected' : '') + '>' +
          esc(server.name) + (server.enabled ? '' : esc(t('ruleModal.passiveSuffix'))) + '</option>';
      }).join('')
      : '<option value="">' + esc(t('ruleModal.noServers')) + '</option>';
    const blockMode = editing ? (rule.block_mode || 'nxdomain') : 'nxdomain';
    const values = {
      pattern: editing ? rule.pattern : '',
      enabled: editing ? Boolean(rule.enabled) : true
    };
    const actionOptions = [
      ['auto', t('rules.action.auto')],
      ['server', t('rules.action.server')],
      ['block', t('rules.action.block')]
    ].map(function (item) {
      return '<option value="' + item[0] + '"' + (action === item[0] ? ' selected' : '') + '>' + esc(item[1]) + '</option>';
    }).join('');
    const blockOptions = [
      ['nxdomain', t('rules.block.nxdomain')],
      ['empty', t('rules.block.empty')]
    ].map(function (item) {
      return '<option value="' + item[0] + '"' + (blockMode === item[0] ? ' selected' : '') + '>' + esc(item[1]) + '</option>';
    }).join('');
    const html =
      '<form id="modal-form">' +
        '<div class="form-grid">' +
          '<label class="field field-wide" for="rule-pattern"><span class="field-label">' + esc(t('ruleModal.pattern')) + '</span>' +
            '<input id="rule-pattern" type="text" required value="' + esc(values.pattern) + '" autocomplete="off" placeholder="' + esc(t('ruleModal.patternPlaceholder')) + '">' +
            '<span class="field-hint">' + esc(t('ruleModal.patternHint')) + '</span></label>' +
          '<label class="field" for="rule-action"><span class="field-label">' + esc(t('ruleModal.target')) + '</span>' +
            '<select id="rule-action">' + actionOptions + '</select></label>' +
          '<div class="field" id="rule-server-field" hidden><label class="field-label" for="rule-server">' + esc(t('ruleModal.server')) + '</label>' +
            '<select id="rule-server">' + serverOptions + '</select></div>' +
          '<div class="field" id="rule-block-field" hidden><label class="field-label" for="rule-block-mode">' + esc(t('ruleModal.blockMode')) + '</label>' +
            '<select id="rule-block-mode">' + blockOptions + '</select></div>' +
        '</div>' +
        '<label class="checkbox-row"><input id="rule-enabled" type="checkbox"' + (values.enabled ? ' checked' : '') + '> ' + esc(t('common.enabled')) + '</label>' +
        '<div id="modal-error" class="form-error" hidden></div>' +
        '<div class="modal-actions">' +
          '<button class="btn" type="button" data-modal-close>' + esc(t('common.cancel')) + '</button>' +
          '<button class="btn primary" type="submit">' + esc(t('common.save')) + '</button>' +
        '</div>' +
      '</form>';
    openModal({
      title: editing ? t('ruleModal.editTitle') : t('ruleModal.addTitle'),
      html: html,
      onMount: function (content) {
        const form = content.querySelector('#modal-form');
        const actionSelect = content.querySelector('#rule-action');
        const serverField = content.querySelector('#rule-server-field');
        const blockField = content.querySelector('#rule-block-field');
        const serverSelect = content.querySelector('#rule-server');
        const blockSelect = content.querySelector('#rule-block-mode');
        function syncTargetFields() {
          serverField.hidden = actionSelect.value !== 'server';
          blockField.hidden = actionSelect.value !== 'block';
        }
        actionSelect.addEventListener('change', syncTargetFields);
        syncTargetFields();
        form.addEventListener('submit', async function (event) {
          event.preventDefault();
          if (ui.modal.submitting) return;
          setModalError('');
          const pattern = content.querySelector('#rule-pattern').value.trim();
          const selectedAction = actionSelect.value;
          if (!pattern) {
            setModalError(t('rule.error.patternRequired'));
            return;
          }
          if (selectedAction === 'server' && !serverSelect.value) {
            setModalError(t('rule.error.serverRequired'));
            return;
          }
          const payload = {
            pattern: pattern,
            action: selectedAction,
            server_id: selectedAction === 'server' ? serverSelect.value : '',
            block_mode: selectedAction === 'block' ? blockSelect.value : '',
            enabled: content.querySelector('#rule-enabled').checked
          };
          beginModalSubmit(form);
          try {
            if (editing) {
              await api('/api/rules/' + encodeURIComponent(rule.id), { method: 'PUT', body: payload });
            } else {
              await api('/api/rules', { method: 'POST', body: payload });
            }
            ui.modal.submitting = false;
            closeModal(true);
            toast(t(editing ? 'rule.saved.updated' : 'rule.saved.added'), 'success');
            await refreshState();
          } catch (error) {
            if (error.network || error.status === 401) noteConnectionError(error);
            setModalError(error.message || t('rule.error.saveFailed'));
            endModalSubmit(form);
          }
        });
      }
    });
  }

  async function confirmDeleteServer(id) {
    const server = findServer(id);
    if (!server) return;
    const ok = await confirmDialog({
      title: t('server.delete.title'),
      message: t('server.delete.message', { name: server.name }),
      confirmLabel: t('common.delete')
    });
    if (!ok) return;
    try {
      await api('/api/servers/' + encodeURIComponent(id), { method: 'DELETE' });
      toast(t('server.deleted'), 'success');
    } catch (error) {
      failAction(error);
    }
    await refreshState();
  }

  async function confirmDeleteRule(id) {
    const rule = findRule(id);
    if (!rule) return;
    const ok = await confirmDialog({
      title: t('rule.delete.title'),
      message: t('rule.delete.message', { pattern: rule.pattern }),
      confirmLabel: t('common.delete')
    });
    if (!ok) return;
    try {
      await api('/api/rules/' + encodeURIComponent(id), { method: 'DELETE' });
      toast(t('rule.deleted'), 'success');
    } catch (error) {
      failAction(error);
    }
    await refreshState();
  }

  /* Event handling --------------------------------------------------------- */
  function handleAction(action, element) {
    const id = element.dataset.id || '';
    switch (action) {
      case 'add-server':
        openServerModal(null);
        break;
      case 'edit-server': {
        const server = findServer(id);
        if (server) openServerModal(server);
        break;
      }
      case 'delete-server':
        confirmDeleteServer(id);
        break;
      case 'add-rule':
        openRuleModal(null);
        break;
      case 'edit-rule': {
        const rule = findRule(id);
        if (rule) openRuleModal(rule);
        break;
      }
      case 'delete-rule':
        confirmDeleteRule(id);
        break;
      case 'move-rule':
        handleMoveRule(id, element.dataset.direction || '');
        break;
      case 'check-all':
        handleCheckAll();
        break;
      case 'clear-logs':
        handleClearLogs();
        break;
      case 'restore-dns':
        handleRestoreDNS();
        break;
      case 'install':
        handleInstall();
        break;
      case 'elevate':
        handleElevate();
        break;
      case 'reload-page':
        window.location.reload();
        break;
      default:
        break;
    }
  }

  function onDocumentClick(event) {
    const target = event.target;
    if (!target || typeof target.closest !== 'function') return;
    const closeButton = target.closest('[data-modal-close]');
    if (closeButton) {
      event.preventDefault();
      closeModal(false);
      return;
    }
    const tabLink = target.closest('[data-tab-link]');
    if (tabLink) {
      event.preventDefault();
      activateTab(tabLink.dataset.tabLink || 'status', true);
      return;
    }
    const actionEl = target.closest('[data-action]');
    if (!actionEl) return;
    const action = actionEl.dataset.action;
    if (action === 'toggle-server' || action === 'toggle-rule') return;
    if (actionEl.tagName === 'BUTTON') event.preventDefault();
    handleAction(action, actionEl);
  }

  function onDocumentChange(event) {
    const target = event.target;
    if (!target) return;
    if (target.id === 'auto-dns-switch') {
      handleAutoDNSToggle(target);
      return;
    }
    if (target.id === 'startup-switch') {
      handleStartupToggle(target);
      return;
    }
    const action = target.dataset && target.dataset.action;
    if (action === 'toggle-server') handleToggleServer(target);
    else if (action === 'toggle-rule') handleToggleRule(target);
  }

  function onDocumentKeydown(event) {
    if (!ui.modal.open) return;
    if (event.key === 'Escape') {
      event.preventDefault();
      closeModal(false);
      return;
    }
    if (event.key !== 'Tab') return;
    const root = $('modal-root');
    const items = focusableIn(root);
    if (!items.length) return;
    const first = items[0];
    const last = items[items.length - 1];
    if (event.shiftKey && document.activeElement === first) {
      event.preventDefault();
      last.focus();
    } else if (!event.shiftKey && document.activeElement === last) {
      event.preventDefault();
      first.focus();
    } else if (!root.contains(document.activeElement)) {
      event.preventDefault();
      first.focus();
    }
  }

  function bindEvents() {
    const nav = document.querySelector('.nav');
    if (nav) {
      nav.addEventListener('click', function (event) {
        const target = event.target && event.target.closest ? event.target.closest('.nav-item') : null;
        if (!target) return;
        activateTab(target.dataset.tab || 'status', false);
      });
      nav.addEventListener('keydown', onNavKeydown);
    }
    document.addEventListener('click', onDocumentClick);
    document.addEventListener('change', onDocumentChange);
    document.addEventListener('keydown', onDocumentKeydown);
    document.querySelectorAll('[data-language]').forEach(function (button) {
      button.addEventListener('click', function () {
        handleLanguageSelection(button.dataset.language);
      });
    });
    window.addEventListener('hashchange', function () {
      const requested = window.location.hash.replace(/^#/, '');
      if (validTab(requested) && requested !== ui.activeTab) activateTab(requested, false);
    });
    document.addEventListener('visibilitychange', function () {
      if (!document.hidden) {
        refreshState();
        refreshLogs(false);
      }
    });

    const refresh = $('btn-refresh');
    if (refresh) refresh.addEventListener('click', handleRefresh);
    const flush = $('btn-flush-cache');
    if (flush) flush.addEventListener('click', handleFlushCache);
    const form = $('settings-form');
    if (form) {
      form.addEventListener('input', onSettingsFormEdited);
      form.addEventListener('change', onSettingsFormEdited);
      form.addEventListener('submit', saveSettings);
    }
    const reset = $('btn-settings-reset');
    if (reset) reset.addEventListener('click', resetSettings);
    const logSearch = $('log-search');
    if (logSearch) logSearch.addEventListener('input', function () {
      ui.logFilter = logSearch.value.trim().toLowerCase();
      renderLogs();
    });
    const logOutcome = $('log-outcome');
    if (logOutcome) logOutcome.addEventListener('change', function () {
      ui.logOutcome = logOutcome.value;
      renderLogs();
    });
  }

  function boot() {
    applyLanguage(I18N.getLang(), false);
    bindEvents();
    const requested = window.location.hash.replace(/^#/, '');
    activateTab(validTab(requested) ? requested : 'status', false);
    renderBanners();
    stateLoop();
    logsLoop();
  }

  boot();
})();
