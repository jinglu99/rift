(function () {
  function draw(el) {
    var n = 25, seed = 0, s = el.getAttribute('data-seed') || 'rift';
    for (var i = 0; i < s.length; i++) seed = (seed * 31 + s.charCodeAt(i)) >>> 0;
    function rnd() { seed = (seed * 1103515245 + 12345) >>> 0; return (seed >>> 16) & 1; }
    function finder(x, y) { return x < 7 && y < 7 || x >= n - 7 && y < 7 || x < 7 && y >= n - 7; }
    function fv(x, y) { var a = x >= n - 7 ? x - (n - 7) : x, b = y >= n - 7 ? y - (n - 7) : y; var d = Math.max(Math.abs(a - 3), Math.abs(b - 3)); return d !== 2 && d !== 4; }
    var r = '';
    for (var y = 0; y < n; y++) for (var x = 0; x < n; x++) {
      var on = finder(x, y) ? fv(x, y) : (x === 7 || y === 7 || x === n - 8 && y < 8 || y === n - 8 && x < 8) ? false : rnd();
      if (on) r += '<rect x="' + x + '" y="' + y + '" width="1" height="1"/>';
    }
    el.innerHTML = '<svg viewBox="0 0 ' + n + ' ' + n + '" fill="#0F0F0F" shape-rendering="crispEdges">' + r + '</svg>';
  }
  document.querySelectorAll('.qr').forEach(draw);
  var a = (window.ryugiProps || {}).appearance;
  if (a) document.documentElement.setAttribute('data-appearance', a);
})();
