// How much of what came before stays in sight above a block the reader is led to.
const ABOVE = 80;

// blockEl is a block of a conversation on the page, by its key; not every kind can be led to.
export const blockEl = (feed: HTMLElement | null, key: string) =>
  feed?.querySelector<HTMLElement>(`[data-key="${CSS.escape(key)}"]`) ?? null;

// topOf is where feed is scrolled to for el to start near its top.
export const topOf = (feed: HTMLElement, el: HTMLElement) =>
  feed.scrollTop +
  el.getBoundingClientRect().top -
  feed.getBoundingClientRect().top -
  ABOVE;

// showBlock puts el in the middle and has it stand out for a moment.
export function showBlock(el: HTMLElement) {
  el.scrollIntoView({ block: 'center' });
  el.classList.add('msg-flash');
  setTimeout(() => el.classList.remove('msg-flash'), 1600);
}
