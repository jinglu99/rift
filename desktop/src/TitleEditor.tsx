import { useRef, useState } from 'react';
import { editKey, maxTitleLength } from './rename';

// An input in place of a task title: Enter saves, Esc or clicking away cancels.
export function TitleEditor(props: {
  value: string;
  className: string;
  onSave: (title: string) => void;
  onClose: () => void;
}) {
  const [text, setText] = useState(props.value);
  const done = useRef(false);
  const finish = (save: boolean) => {
    if (done.current) return;
    done.current = true;
    props.onClose();
    if (save) props.onSave(text);
  };
  return (
    <input
      className={props.className}
      aria-label="任务名称"
      value={text}
      maxLength={maxTitleLength * 2}
      autoFocus
      onFocus={(e) => e.currentTarget.select()}
      onChange={(e) => setText(e.target.value)}
      onBlur={() => finish(false)}
      onKeyDown={(e) => {
        const k = editKey(e.key, e.nativeEvent.isComposing);
        if (!k) return;
        e.preventDefault();
        e.stopPropagation();
        finish(k === 'save');
      }}
    />
  );
}
