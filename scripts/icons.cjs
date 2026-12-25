// Generates every app icon from the SVG design below; run with `make icons` (renders through Electron, then iconutil).
const fs = require('node:fs');
const path = require('node:path');
const { app, BrowserWindow } = require('electron');

const root = path.resolve(__dirname, '..');
const INK = '#0f0f0f', PAPER = ['#ffffff', '#ecece6'], TEAL = ['#2fdccb', '#0eae9f'];
const AMBER = ['#fbb740', '#f08c00'], CREAM = ['#ffffff', '#fff3dc'];

const lg = (id, [from, to]) =>
  `<linearGradient id="${id}" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="${from}"/><stop offset="1" stop-color="${to}"/></linearGradient>`;

const ground = (colors) => `<defs>${lg('ground', colors)}</defs><rect width="100" height="100" fill="url(#ground)"/>`;
// One screen split by a slanted rift: the halves slip 8 units apart but keep the same outline.
const mark = (left, right) => `<defs>${Array.isArray(right) ? lg('right', right) : ''}
    <clipPath id="left-half"><path d="M-9 -9H58L36 109H-9Z"/></clipPath><clipPath id="right-half"><path d="M64 -9H109V109H42Z"/></clipPath></defs>
  <g clip-path="url(#left-half)"><rect x="17" y="27" width="66" height="54" rx="11" fill="${left}"/></g>
  <g clip-path="url(#right-half)"><rect x="17" y="19" width="66" height="54" rx="11" fill="${Array.isArray(right) ? 'url(#right)' : right}"/></g>`;

const svg = (size, body) =>
  `<svg xmlns="http://www.w3.org/2000/svg" width="${size}" height="${size}" viewBox="0 0 100 100">${body}</svg>\n`;
const TILE = 'M23 0H77A23 23 0 0 1 100 23V77A23 23 0 0 1 77 100H23A23 23 0 0 1 0 77V23A23 23 0 0 1 23 0Z';
// The hairline keeps the light tile visible on the app's own paper-coloured pages.
const tile = (body) => `<clipPath id="tile"><path d="${TILE}"/></clipPath><g clip-path="url(#tile)">${body}
  <path d="${TILE}" fill="none" stroke="${INK}" stroke-opacity="0.14" stroke-width="1.6"/></g>`;
// macOS does not mask icons: the tile sits on Apple's 824/1024 grid with a drop shadow.
const macos = (body) => `<filter id="shadow" x="-50%" y="-50%" width="200%" height="200%"><feGaussianBlur stdDeviation="2"/></filter>
  <rect x="10.5" y="12" width="79" height="79" rx="18" fill="#000" opacity="0.3" filter="url(#shadow)"/>
  <g transform="translate(9.8 9.8) scale(0.805)">${tile(body)}</g>`;
// Android masks adaptive icons to the centre 66 of 108; scaling the mark to 0.6 keeps it inside that circle.
const inSafeZone = (body) => `<g transform="translate(50 50) scale(0.6) translate(-50 -50)">${body}</g>`;

const release = ground(PAPER) + mark(INK, TEAL);

const designs = {
  // iOS and Android legacy icons are full-bleed: the system rounds the corners.
  full: svg(1024, release),
  rounded: svg(1024, tile(release)),
  macos: svg(1024, macos(release)),
  // The test edition sits beside the release one in the Dock (decision 0156); a whole amber tile still reads at 16 px.
  'macos-test': svg(1024, macos(ground(AMBER) + mark(INK, CREAM))),
  'android-background': svg(1024, ground(PAPER)),
  'android-foreground': svg(1024, inSafeZone(mark(INK, TEAL))),
  'android-monochrome': svg(1024, inSafeZone(mark('#ffffff', '#ffffff'))),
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
