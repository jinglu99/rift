(() => {
  // Runs before the page's own scripts, in the sandbox rift-server confines it to (decision 0168).
  const base = '__BASE__';
  const id = base.slice(base.lastIndexOf('/') + 1);
  const param = '__rift';
  const port = '__PORT__';
  const here = (u) =>
    u.host === location.host && /^(https?|wss?):$/.test(u.protocol);
  // Pages often have their own address written in them, as it is on the device.
  const own = (u) =>
    /^(localhost|127(\.\d+){3}|0\.0\.0\.0|\[::1\])$/.test(u.hostname) &&
    (u.port || '80') === port &&
    /^(http|ws):$/.test(u.protocol);
  const home = (u) => {
    const secure = location.protocol === 'https:' ? 's' : '';
    u.protocol = (/^ws/.test(u.protocol) ? 'ws' : 'http') + secure;
    u.hostname = location.hostname;
    u.port = location.port;
  };
  // into points an address of the page's own server into the preview; others stay as they are.
  const into = (to) => {
    try {
      const u = new URL(to, document.baseURI);
      if (own(u)) home(u);
      if (!here(u) || u.pathname.startsWith(base + '/')) return to;
      u.searchParams.delete(param);
      u.pathname = base + u.pathname;
      return u.href;
    } catch {
      return to;
    }
  };

  // The page's own path goes into the address bar, for routers to find; the id stays behind as a parameter.
  const plain = (to) => {
    const u = new URL(to ?? location.href, location.href);
    if (own(u)) home(u);
    if (!here(u)) return to;
    if (u.pathname === base) u.pathname = '/';
    else if (u.pathname.startsWith(base + '/'))
      u.pathname = u.pathname.slice(base.length);
    if (u.searchParams.get(param) !== id)
      u.search += (u.search ? '&' : '?') + param + '=' + id;
    return u.href;
  };
  let bare = true;
  const { pushState, replaceState } = history;
  try {
    replaceState.call(history, history.state, '', plain());
  } catch {
    // Safari keeps a sandboxed page's path as it is.
    bare = false;
  }
  // at is where the page is by its own account: read off the address bar, or kept here where that does not follow.
  let kept = null;
  const at = () => {
    const u = new URL(kept ?? plain());
    u.searchParams.delete(param);
    if (kept) u.hash = location.hash;
    return u;
  };
  const move = (real) => (state, title, to) => {
    if (bare) return real.call(history, state, title, plain(to));
    if (to == null) return real.call(history, state, title);
    const u = new URL(to, at());
    if (!here(u) && !own(u)) return real.call(history, state, title, to);
    kept = plain(u.href);
    // With the entry, so that going back and reloading find it.
    return real.call(history, { ...state, __riftAt: kept }, title);
  };
  if (!bare) {
    kept = history.state?.__riftAt ?? plain();
    const first = kept;
    addEventListener('popstate', (e) => {
      kept = e.state?.__riftAt ?? first;
    });
  }
  history.pushState = move(pushState);
  history.replaceState = move(replaceState);

  // A sandboxed page has no storage of its own, and most pages stop at the first look at it. This lasts until a reload.
  const storage = () => {
    const kept = new Map();
    const own = {
      getItem: (k) => kept.get(String(k)) ?? null,
      setItem: (k, v) => void kept.set(String(k), String(v)),
      removeItem: (k) => void kept.delete(String(k)),
      clear: () => kept.clear(),
      key: (i) => [...kept.keys()][i] ?? null,
    };
    return new Proxy(own, {
      get: (t, k) => (k === 'length' ? kept.size : (t[k] ?? kept.get(k))),
      set: (_t, k, v) => (own.setItem(k, v), true),
      has: (t, k) => k in t || kept.has(k),
      deleteProperty: (_t, k) => (kept.delete(k), true),
      ownKeys: () => [...kept.keys()],
      getOwnPropertyDescriptor: (_t, k) =>
        kept.has(k)
          ? { value: kept.get(k), enumerable: true, configurable: true }
          : undefined,
    });
  };
  for (const name of ['localStorage', 'sessionStorage'])
    Object.defineProperty(window, name, { value: storage() });
  const jar = new Map();
  Object.defineProperty(document, 'cookie', {
    get: () => [...jar].map(([k, v]) => `${k}=${v}`).join('; '),
    set: (line) => {
      const [pair, ...rest] = String(line).split(';');
      const at = pair.indexOf('=');
      const name = pair.slice(0, at).trim();
      const gone = rest.some((r) => {
        const [k, v = ''] = r.trim().split(/=(.*)/);
        return /^max-age$/i.test(k)
          ? Number(v) <= 0
          : /^expires$/i.test(k) && Date.parse(v) <= Date.now();
      });
      if (gone) jar.delete(name);
      else jar.set(name, pair.slice(at + 1).trim());
    },
  });

  const { fetch, open } = window;
  window.fetch = (what, init) =>
    what instanceof Request
      ? fetch(
          into(what.url) === what.url
            ? what
            : new Request(into(what.url), what),
          init,
        )
      : fetch(into(String(what)), init);
  const xhrOpen = XMLHttpRequest.prototype.open;
  XMLHttpRequest.prototype.open = function (method, to, ...rest) {
    return xhrOpen.call(this, method, into(String(to)), ...rest);
  };
  for (const name of ['WebSocket', 'EventSource']) {
    const Real = window[name];
    window[name] = new Proxy(Real, {
      construct: (_t, [to, ...rest], as) => {
        const u = new URL(to, document.baseURI);
        // A page on https may only talk back over wss; its server does not know it is on https.
        if (name === 'WebSocket')
          u.protocol =
            location.protocol === 'https:' && here(u)
              ? 'wss:'
              : u.protocol.replace('http', 'ws');
        return Reflect.construct(
          Real,
          [into(u.href), ...rest],
          as === window[name] ? Real : as,
        );
      },
    });
  }
  const { sendBeacon } = navigator;
  navigator.sendBeacon = (to, data) =>
    sendBeacon.call(navigator, into(String(to)), data);
  window.open = (to, ...rest) =>
    open.call(window, to ? into(String(to)) : to, ...rest);

  // Elements a script adds carry no word of where they are from.
  const mend = [
    [HTMLScriptElement, 'src'],
    [HTMLImageElement, 'src'],
    [HTMLLinkElement, 'href'],
    [HTMLMediaElement, 'src'],
    [HTMLSourceElement, 'src'],
    [HTMLIFrameElement, 'src'],
  ];
  for (const [El, attr] of mend) {
    const d = Object.getOwnPropertyDescriptor(El.prototype, attr);
    Object.defineProperty(El.prototype, attr, {
      ...d,
      set(v) {
        d.set.call(this, into(String(v)));
      },
    });
  }
  const { setAttribute } = Element.prototype;
  Element.prototype.setAttribute = function (name, v) {
    const own = mend.some(([El, attr]) => attr === name && this instanceof El);
    return setAttribute.call(this, name, own ? into(String(v)) : v);
  };

  addEventListener('click', (e) => {
    const a = e.composedPath().find((n) => n instanceof HTMLAnchorElement);
    if (!a || !a.href || e.defaultPrevented || e.button !== 0) return;
    const to = into(a.href);
    if (
      to === a.href ||
      (a.hash && a.href.split('#')[0] === location.href.split('#')[0])
    )
      return;
    e.preventDefault();
    if ((a.target && a.target !== '_self') || e.metaKey || e.ctrlKey)
      open.call(window, to, '_blank', 'noopener');
    else location.assign(to);
  });
  addEventListener('submit', (e) => {
    if (e.defaultPrevented) return;
    const by = e.submitter;
    if (by?.hasAttribute('formaction')) by.formAction = into(by.formAction);
    else e.target.action = into(e.target.action);
  });
  // What the window's location is in the page's scripts; rewrite.go puts it there.
  const leave = {
    assign: (to) => location.assign(into(new URL(to, at()).href)),
    replace: (to) => location.replace(into(new URL(to, at()).href)),
    reload: () => location.reload(),
    toString: () => at().href,
  };
  for (const part of ['href', 'pathname', 'search', 'hash'])
    Object.defineProperty(leave, part, {
      enumerable: true,
      get: () => at()[part],
      set: (v) => {
        if (part === 'hash') return void (location.hash = v);
        const u = part === 'href' ? new URL(v, at()) : at();
        if (part !== 'href') u[part] = v;
        location.href = into(u.href);
      },
    });
  for (const part of ['origin', 'protocol', 'host', 'hostname', 'port'])
    Object.defineProperty(leave, part, {
      enumerable: true,
      get: () => location[part],
    });
  window.__riftLocation = document.__riftLocation = leave;

  if (!bare)
    addEventListener('DOMContentLoaded', () => {
      const note = document.createElement('div');
      note.style.cssText =
        'position:fixed;z-index:2147483647;left:8px;right:8px;top:8px;padding:10px 14px;border-radius:10px;font:14px/1.5 system-ui;background:#222;color:#fff';
      note.textContent =
        '这个网页在 Safari 里可能显示不全，可以改用电脑或安卓打开。点这里关闭。';
      note.onclick = () => note.remove();
      document.body.append(note);
    });
})();
