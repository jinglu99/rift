export {
  checkTitle,
  maxTitleLength,
  type TitleCheck,
} from '../../shared/title';

export type EditKey = 'save' | 'cancel' | null;

// While an input method is composing, Enter picks a candidate and Esc drops it; neither ends the edit.
export function editKey(key: string, composing: boolean): EditKey {
  if (composing) return null;
  if (key === 'Enter') return 'save';
  if (key === 'Escape') return 'cancel';
  return null;
}
