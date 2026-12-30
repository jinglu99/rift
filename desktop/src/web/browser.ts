import type { Notifier } from '../notifier';

export type NotificationCtor = {
  permission: string;
  requestPermission(): Promise<string>;
  new (
    title: string,
    o: { body: string; tag: string },
  ): { onclick: (() => void) | null; close(): void };
};

// browserNotifier shows notifications once the user allows them, asking at most once per page.
export function browserNotifier(
  N: NotificationCtor | undefined,
  focus: () => void,
): Notifier {
  let asked = false;
  return (note, onClick) => {
    if (!N) return;
    const show = () => {
      const n = new N(note.title, {
        body: note.body,
        tag: note.tag ?? note.key,
      });
      n.onclick = () => {
        focus();
        n.close();
        onClick();
      };
    };
    if (N.permission === 'granted') show();
    else if (N.permission === 'default' && !asked) {
      asked = true;
      void N.requestPermission().then((p) => {
        if (p === 'granted') show();
      });
    }
  };
}

// pickFiles opens the browser's file chooser; null when the user closes it without choosing.
export function pickFiles(doc: Document): Promise<File[] | null> {
  return new Promise((resolve) => {
    const input = doc.createElement('input');
    input.type = 'file';
    input.multiple = true;
    input.addEventListener('change', () =>
      resolve(input.files ? Array.from(input.files) : null),
    );
    input.addEventListener('cancel', () => resolve(null));
    input.click();
  });
}
