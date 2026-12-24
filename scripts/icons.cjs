// Generates every app icon from the SVG design below; run with `make icons` (renders through Electron, then iconutil).
const fs = require('node:fs');
const path = require('node:path');
const { app, BrowserWindow } = require('electron');

const root = path.resolve(__dirname, '..');
const T = '#19d2c1', V = '#8b5cf6', TL = '#9ff7ef', VL = '#c9b6ff', W = '#ffffff';

const bolt =
  '66,3 60,13 61,16 54,26 52,31 53,34 46,42 41,50 54,47 50,58 51,61 45,72 43,77 44,80 38,90 35,97 45,82 50,72 49,69 56,58 58,55 66,43 57,42 60,33 59,30 64,20 63,17';
const boltCore = 'M65 5 L61 15 L56 26 L53 33 L46 46 L56 48 L52 60 L47 72 L44 80 L37 95';
const crystals = [[62, 12, 3.4], [58, 22, 4.6], [54, 32, 5], [48, 42, 5.4], [55, 50, 5.2], [51, 61, 5], [47, 71, 4.6], [43, 82, 4], [39, 91, 3]];
const crystalColors = [[TL, T], [T, TL], [TL, T], [T, VL], [VL, T], [V, VL], [VL, V], [V, VL], [VL, '#5b3bd1']];
const facets = [
  ['0,0 61,4 45.5,38 0,28', '#2e323a', '#111317', 0, 0, 1, 1, VL],
  ['0,28 45.5,38 55.5,46 0,70', '#15171b', '#24282f', 0, 0, 1, 0, VL],
  ['0,70 55.5,46 40,96 0,100', '#1b1e23', '#07080a', 0, 0, 0, 1, VL],
  ['61,4 100,0 100,42 50.5,38', '#3a3f48', '#16181c', 1, 0, 0, 1, TL],
  ['50.5,38 100,42 100,68 60.5,46', '#0e1013', '#22262c', 1, 0, 0, 0, TL],
  ['60.5,46 100,68 100,100 40,96', '#23272d', '#0a0b0d', 1, 0, 0, 1, TL],
];

const lg = (id, stops, [x1, y1, x2, y2] = [0, 0, 0, 1]) =>
  `<linearGradient id="${id}" x1="${x1}" y1="${y1}" x2="${x2}" y2="${y2}">${stops
    .map(([o, c, a = 1]) => `<stop offset="${o}" stop-color="${c}" stop-opacity="${a}"/>`)
    .join('')}</linearGradient>`;
const rg = (id, cx, cy, r, c, a) =>
  `<radialGradient id="${id}" cx="${cx}" cy="${cy}" r="${r}"><stop offset="0" stop-color="${c}" stop-opacity="${a}"/><stop offset="1" stop-color="${c}" stop-opacity="0"/></radialGradient>`;
const blur = (id, sd) =>
  `<filter id="${id}" x="-50%" y="-50%" width="200%" height="200%"><feGaussianBlur stdDeviation="${sd}"/></filter>`;

const dust = (() => {
  let s = 11;
  const r = () => (s = (s * 9301 + 49297) % 233280) / 233280;
  return Array.from({ length: 14 }, () => {
    const t = r();
    const cx = 61 - t * 21 + (r() - 0.5) * 34;
    const c = t < 0.5 ? (r() < 0.7 ? TL : W) : r() < 0.7 ? VL : W;
    return `<circle cx="${cx.toFixed(1)}" cy="${(8 + t * 84).toFixed(1)}" r="${(0.35 + r() * 0.9).toFixed(2)}" fill="${c}" opacity="${(0.35 + r() * 0.6).toFixed(2)}"/>`;
  }).join('');
})();

const defs = `<defs>
  ${blur('b1', 1)}${blur('b4', 4)}
  ${lg('gloss', [[0, W, 0.22], [0.45, W, 0]])}
  ${lg('light', [[0, T], [1, V]])}
  ${lg('cave', [[0, '#14837b'], [0.5, '#3a4fae'], [1, '#4a2a9c']])}
  ${rg('spillT', 0.68, 0.18, 0.55, T, 0.38)}
  ${rg('spillV', 0.3, 0.85, 0.55, V, 0.42)}
  ${facets.map(([, a, b, x1, y1, x2, y2], i) => lg(`f${i}`, [[0, a], [1, b]], [x1, y1, x2, y2])).join('')}
  ${crystalColors.map(([a, b], i) => lg(`c${i}`, [[0, a], [1, b]], [0, 0, 1, 1])).join('')}
  <clipPath id="open"><polygon points="${bolt}"/></clipPath>
</defs>`;

const stone = `<rect width="100" height="100" fill="#07080b"/>
  ${facets.map(([pts, , , , , , , edge], i) => `<polygon points="${pts}" fill="url(#f${i})" stroke="${edge}" stroke-opacity="0.16" stroke-width="0.5"/>`).join('')}
  <rect width="100" height="100" fill="url(#spillT)"/><rect width="100" height="100" fill="url(#spillV)"/>`;

const crystalShapes = crystals
  .map(([x, y, s], i) => {
    const d = i % 2 ? 1 : -1;
    const pts = `${x + d * s * 0.3},${y - s * 1.6} ${x + s},${y} ${x - d * s * 0.2},${y + s * 1.3} ${x - s},${y - s * 0.1}`;
    return `<polygon points="${pts}" fill="url(#c${i})" stroke="${W}" stroke-opacity="0.6" stroke-width="0.4"/>
      <polygon points="${pts}" fill="${W}" opacity="0.16" transform="translate(-0.7 -0.7)"/>`;
  })
  .join('');

const lightning = `<polygon points="${bolt}" fill="url(#light)" filter="url(#b4)" opacity="0.9"/>
  <polygon points="${bolt}" fill="url(#cave)"/>
  <g clip-path="url(#open)">${crystalShapes}
    <path d="${boltCore}" fill="none" stroke="${W}" stroke-width="1.6" opacity="0.55" filter="url(#b1)" stroke-linejoin="round"/>
  </g>
  <polygon points="${bolt}" fill="none" stroke="url(#light)" stroke-width="0.9" stroke-linejoin="round"/>
  ${dust}`;

const svg = (size, body) =>
  `<svg xmlns="http://www.w3.org/2000/svg" width="${size}" height="${size}" viewBox="0 0 100 100">${defs}${body}</svg>\n`;
const TILE = 'M23 0H77A23 23 0 0 1 100 23V77A23 23 0 0 1 77 100H23A23 23 0 0 1 0 77V23A23 23 0 0 1 23 0Z';
const rounded = `<clipPath id="tile"><path d="${TILE}"/></clipPath>
  <g clip-path="url(#tile)">${stone}${lightning}<rect width="100" height="100" fill="url(#gloss)"/></g>
  <path d="${TILE}" fill="none" stroke="${W}" stroke-opacity="0.18" stroke-width="0.8"/>`;
// Android masks adaptive icons to the centre 66 of 108; scaling the bolt to 0.6 keeps it inside that circle.
const inSafeZone = (body) => `<g transform="translate(50 50) scale(0.6) translate(-50 -50)">${body}</g>`;

const designs = {
  // iOS and Android legacy icons are full-bleed: the system rounds the corners.
  full: svg(1024, `${stone}${lightning}<rect width="100" height="100" fill="url(#gloss)"/>`),
  rounded: svg(1024, rounded),
  // macOS does not mask icons: the tile sits on Apple's 824/1024 grid with a drop shadow.
  macos: svg(
    1024,
    `${blur('shadow', 2)}<rect x="10.5" y="12" width="79" height="79" rx="18" fill="#000" opacity="0.35" filter="url(#shadow)"/>
     <g transform="translate(9.8 9.8) scale(0.805)">${rounded}</g>`,
  ),
  // The test edition sits beside the release one in the Dock (decision 0156); the band still reads at 16 px.
  'macos-test': svg(
    1024,
    `${blur('shadow', 2)}<rect x="10.5" y="12" width="79" height="79" rx="18" fill="#000" opacity="0.35" filter="url(#shadow)"/>
     <g transform="translate(9.8 9.8) scale(0.805)">${rounded}
       <g clip-path="url(#tile)"><rect y="66" width="100" height="34" fill="#f59e0b"/>
         <text x="50" y="91" font-family="PingFang SC, sans-serif" font-weight="600" font-size="24" letter-spacing="3" text-anchor="middle" fill="#1b1204">测试</text></g></g>`,
  ),
  'android-background': svg(1024, stone),
  'android-foreground': svg(1024, inSafeZone(lightning)),
  'android-monochrome': svg(1024, inSafeZone(`<polygon points="${bolt}" fill="#ffffff"/>`)),
};

const outputs = [
  ['full', 'mobile/assets/images/icon.png', 1024],
  ['android-background', 'mobile/assets/images/android-icon-background.png', 512],
  ['android-foreground', 'mobile/assets/images/android-icon-foreground.png', 512],
  ['android-monochrome', 'mobile/assets/images/android-icon-monochrome.png', 432],
  ['rounded', 'mobile/assets/images/splash-icon.png', 512],
  ['rounded', 'mobile/assets/images/favicon.png', 48],
  ['macos', 'desktop/assets/icon.png', 1024],
  ['macos-test', 'desktop/assets/icon-test.png', 1024],
  ...[
    ['macos', 'icon'],
    ['macos-test', 'icon-test'],
  ].flatMap(([design, set]) =>
    [16, 32, 128, 256, 512].flatMap((s) => [
      [design, `desktop/assets/${set}.iconset/icon_${s}x${s}.png`, s],
      [design, `desktop/assets/${set}.iconset/icon_${s}x${s}@2x.png`, s * 2],
    ]),
  ),
];
const icoSizes = [16, 24, 32, 48, 64, 128, 256];

// ICO with PNG entries, which Windows Vista and later read directly.
const ico = (pngs) => {
  const header = Buffer.alloc(6 + 16 * pngs.length);
  header.writeUInt16LE(1, 2);
  header.writeUInt16LE(pngs.length, 4);
  let offset = header.length;
  pngs.forEach(([size, data], i) => {
    const e = 6 + 16 * i;
    header.writeUInt8(size % 256, e);
    header.writeUInt8(size % 256, e + 1);
    header.writeUInt16LE(1, e + 4);
    header.writeUInt16LE(32, e + 6);
    header.writeUInt32LE(data.length, e + 8);
    header.writeUInt32LE(offset, e + 12);
    offset += data.length;
  });
  return Buffer.concat([header, ...pngs.map(([, d]) => d)]);
};

// Draws the SVG onto a canvas in the page, which keeps transparency and renders each size directly.
const rasterize = (win, design, sizes) =>
  win.webContents.executeJavaScript(`(async () => {
    const img = new Image();
    img.src = 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(${JSON.stringify(designs[design])});
    await img.decode();
    return ${JSON.stringify(sizes)}.map((size) => {
      const canvas = document.createElement('canvas');
      canvas.width = canvas.height = size;
      const ctx = canvas.getContext('2d');
      ctx.imageSmoothingQuality = 'high';
      ctx.drawImage(img, 0, 0, size, size);
      return canvas.toDataURL('image/png').split(',')[1];
    });
  })()`);

app.disableHardwareAcceleration();
app.whenReady().then(async () => {
  try {
    const win = new BrowserWindow({ show: false });
    await win.loadURL('about:blank');
    fs.mkdirSync(path.join(root, 'assets/icon'), { recursive: true });
    for (const set of ['icon', 'icon-test']) fs.mkdirSync(path.join(root, `desktop/assets/${set}.iconset`), { recursive: true });
    for (const [name, body] of Object.entries(designs)) fs.writeFileSync(path.join(root, `assets/icon/${name}.svg`), body);
    for (const [design, file, size] of outputs) {
      const [data] = await rasterize(win, design, [size]);
      fs.writeFileSync(path.join(root, file), Buffer.from(data, 'base64'));
    }
    const pngs = await rasterize(win, 'rounded', icoSizes);
    fs.writeFileSync(path.join(root, 'desktop/assets/icon.ico'), ico(icoSizes.map((s, i) => [s, Buffer.from(pngs[i], 'base64')])));
    app.quit();
  } catch (err) {
    console.error(err);
    app.exit(1);
  }
});
