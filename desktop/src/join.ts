// joinLink finds "<server URL>#<join code>" in what the user pasted: the bare link, or a whole
// install / riftd command around it.
export function joinLink(text: string): string | null {
  const m = /https?:\/\/[^\s'"#]+#[^\s'"]+/.exec(text);
  return m ? m[0] : null;
}
