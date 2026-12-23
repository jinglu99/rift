// Writes assets/terminal/page.json: the page the terminal is drawn on, with xterm.js inside it, so that it loads nothing.
// Run it again after changing the version of xterm.js; terminal-page.test.js fails until then.
const fs = require('fs');
const path = require('path');

const root = path.join(__dirname, '..');
const read = (p) =>
  fs.readFileSync(path.join(root, 'node_modules/@xterm', p), 'utf8');
// Nothing in a script may look like its end.
const inline = (js) =>
  js
    .replace(/\/\/# sourceMappingURL=.*$/gm, '')
    .replace(/<\/script/gi, '<\\/script');

// lastLink is the last address on the screen. One that is too long for a line goes on in the next, which the terminal knows
// of only when it broke the line itself: programs that lay out their own text break it there as well.
// Kept as text, which jest does not rewrite.
const lastLink = `function lastLink(rows, cols) {
  var all = '';
  rows.forEach(function (r, i) {
    var on =
      r.wrapped ||
      (i > 0 && rows[i - 1].text.length >= cols && /^\\S/.test(r.text));
    all += (on ? '' : '\\n') + r.text;
  });
  var found = all.match(/https?:\\/\\/[^\\s"'<>│]+/g);
  return found ? found[found.length - 1] : '';
}`;

const page = () => `<!doctype html>
<html>
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, maximum-scale=1, user-scalable=no">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'">
<!-- xterm.js, MIT licence
${read('xterm/LICENSE').trim()}
-->
<style>${read('xterm/css/xterm.css')}
html, body { margin: 0; height: 100%; overflow: hidden; }
#box { position: absolute; inset: 0 0 0 8px; }
</style>
</head>
<body>
<div id="box"></div>
<script>${inline(read('xterm/lib/xterm.js'))}</script>
<script>${inline(read('addon-fit/lib/addon-fit.js'))}</script>
<script>
(function () {
  var tell = function (m) { window.ReactNativeWebView.postMessage(JSON.stringify(m)); };
  var term, fit;
  var bytes = function (b64) {
    var s = atob(b64), out = new Uint8Array(s.length);
    for (var i = 0; i < s.length; i++) out[i] = s.charCodeAt(i);
    return out;
  };
  ${lastLink}
  // What the app asks of the page.
  window.rift = {
    open: function (o) {
      if (term) return;
      document.body.style.background = o.theme.background;
      term = new Terminal({ fontFamily: 'monospace', fontSize: o.fontSize, cursorBlink: true, scrollback: 5000, theme: o.theme });
      fit = new FitAddon.FitAddon();
      term.loadAddon(fit);
      term.open(document.getElementById('box'));
      fit.fit();
      term.onData(function (d) { tell({ type: 'input', data: d }); });
      term.onResize(function (s) { tell({ type: 'size', cols: s.cols, rows: s.rows }); });
      var pending;
      new ResizeObserver(function () {
        clearTimeout(pending);
        pending = setTimeout(function () { fit.fit(); term.scrollToBottom(); }, 80);
      }).observe(document.getElementById('box'));
      tell({ type: 'ready', cols: term.cols, rows: term.rows });
    },
    write: function (b64) { if (term) term.write(bytes(b64)); },
    reset: function () { if (term) term.reset(); },
    style: function (o) {
      if (!term) return;
      document.body.style.background = o.theme.background;
      term.options.theme = o.theme;
    },
    focus: function () { if (term) term.focus(); },
    blur: function () { if (term) term.blur(); },
    link: function () {
      if (!term) return;
      var b = term.buffer.active, rows = [];
      for (var i = 0; i < b.length; i++) {
        var l = b.getLine(i);
        rows.push({ text: l.translateToString(true), wrapped: l.isWrapped });
      }
      tell({ type: 'link', url: lastLink(rows, term.cols) });
    },
    copy: function () {
      if (!term) return;
      var b = term.buffer.active, lines = [];
      for (var i = 0; i < b.length; i++) lines.push(b.getLine(i).translateToString(true));
      tell({ type: 'text', selected: term.getSelection(), all: lines.join('\\n').replace(/\\n+$/, '') });
    }
  };
  tell({ type: 'loaded' });
})();
</script>
</body>
</html>
`;

module.exports = page;
module.exports.lastLink = new Function(`return ${lastLink}`)();
if (require.main === module)
  fs.writeFileSync(
    path.join(root, 'assets/terminal/page.json'),
    JSON.stringify({ html: page() }) + '\n',
  );
