// The main process's side of panel windows: at most one per task, told what to open by the main window.
export type PanelWindow = {
  // Brings it to the front.
  show(): void;
  close(): void;
  send(cmd: unknown): void;
  onClosed(f: () => void): void;
};

type Entry = { win: PanelWindow; ready: boolean; waiting: unknown[] };

export class PanelWindows {
  private open = new Map<string, Entry>();

  constructor(
    private make: (key: string) => PanelWindow,
    // Called with the tasks that have one, whenever that changes.
    private changed: (keys: string[]) => void,
  ) {}

  keys(): string[] {
    return [...this.open.keys()];
  }

  // show opens the task's window, or brings it to the front, and has it carry out cmd.
  show(key: string, cmd: unknown) {
    let e = this.open.get(key);
    if (!e) {
      const made: Entry = { win: this.make(key), ready: false, waiting: [] };
      e = made;
      this.open.set(key, made);
      made.win.onClosed(() => {
        if (this.open.get(key) !== made) return;
        this.open.delete(key);
        this.changed(this.keys());
      });
      this.changed(this.keys());
    } else e.win.show();
    if (cmd === null || cmd === undefined) return;
    if (e.ready) e.win.send(cmd);
    else e.waiting.push(cmd);
  }

  // ready is called once the window can carry out commands; it gives those that came before.
  ready(key: string): unknown[] {
    const e = this.open.get(key);
    if (!e) return [];
    e.ready = true;
    return e.waiting.splice(0);
  }

  close(key: string) {
    this.open.get(key)?.win.close();
  }

  closeAll() {
    this.open.forEach((e) => e.win.close());
  }
}
