// A bare Electron window standing in for a browser: no preload and no Node, only the page at RIFT_WEB_URL.
const { app, BrowserWindow } = require('electron');

app.whenReady().then(() => {
  void new BrowserWindow({ width: 1280, height: 800 }).loadURL(
    process.env.RIFT_WEB_URL,
  );
});
app.on('window-all-closed', () => app.quit());
