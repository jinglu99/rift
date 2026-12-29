import { EventEmitter } from 'node:events';
import { describe, expect, it } from 'vitest';
import { hideOnClose } from './closing';

class Win extends EventEmitter {
  did: string[] = [];
  constructor(public full = false) {
    super();
  }
  isFullScreen() {
    return this.full;
  }
  setFullScreen(on: boolean) {
    this.did.push(`full ${on}`);
  }
  hide() {
    this.did.push('hide');
  }
  // press is the user's click on the close button; true means that the window goes.
  press() {
    let goes = true;
    this.emit('close', { preventDefault: () => (goes = false) });
    return goes;
  }
}

describe('hideOnClose', () => {
  it('hides the window each time it is closed, and keeps it', () => {
    const w = new Win();
    hideOnClose(w, () => false);
    expect([w.press(), w.press()]).toEqual([false, false]);
    expect(w.did).toEqual(['hide', 'hide']);
  });

  it('lets it go once the app quits', () => {
    const w = new Win();
    let leaving = false;
    hideOnClose(w, () => leaving);
    expect(w.press()).toBe(false);
    leaving = true;
    expect(w.press()).toBe(true);
    expect(w.did).toEqual(['hide']);
  });

  it('leaves full screen before it hides', () => {
    const w = new Win(true);
    hideOnClose(w, () => false);
    expect(w.press()).toBe(false);
    expect(w.did).toEqual(['full false']);
    w.emit('leave-full-screen');
    expect(w.did).toEqual(['full false', 'hide']);
    // The next time it leaves it is to stay.
    w.emit('leave-full-screen');
    expect(w.did).toHaveLength(2);
  });
});
