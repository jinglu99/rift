// What of a window closing it needs.
type Closing = {
  on(event: 'close', fn: (e: { preventDefault(): void }) => void): unknown;
  once(event: 'leave-full-screen', fn: () => void): unknown;
  isFullScreen(): boolean;
  setFullScreen(on: boolean): void;
  hide(): void;
};

// hideOnClose has the user put the window away with its close button: its page goes on counting and reminding
// (decision 0245). Once leaving says that the app quits it closes like any other.
export function hideOnClose(win: Closing, leaving: () => boolean) {
  win.on('close', (e) => {
    if (leaving()) return;
    e.preventDefault();
    if (!win.isFullScreen()) return win.hide();
    // Hidden right away it would leave its empty space behind.
    win.once('leave-full-screen', () => win.hide());
    win.setFullScreen(false);
  });
}
