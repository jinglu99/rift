// copyText puts text on the clipboard. Browsers keep the usual way from pages that did not come over https, such as a
// rift-server in the same network; there the text is selected and copied as the user would.
export async function copyText(
  text: string,
  clipboard: Pick<Clipboard, 'writeText'> | undefined = navigator.clipboard,
): Promise<void> {
  if (clipboard) return clipboard.writeText(text);
  const had = document.activeElement as HTMLElement | null;
  const box = document.createElement('textarea');
  box.value = text;
  box.style.cssText = 'position:fixed;top:0;opacity:0';
  document.body.append(box);
  box.select();
  const ok = document.execCommand('copy');
  box.remove();
  had?.focus();
  if (!ok) throw new Error('the browser did not copy it');
}
