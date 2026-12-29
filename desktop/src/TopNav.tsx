import type { ReactNode } from 'react';
import { Icon } from './Icon';

// TopNav leads back and forward through the pages the user has been at, beside the window's own buttons; without a
// place to go to a button is off. The children come after them.
export function TopNav(props: {
  onBack?: () => void;
  onForward?: () => void;
  children?: ReactNode;
}) {
  const { onBack, onForward } = props;
  return (
    <div className="topnav">
      <button
        className="nb step"
        aria-label="后退"
        title="后退（⌘[）"
        disabled={!onBack}
        onClick={onBack}
      >
        <Icon name="back" size={17} />
      </button>
      <button
        className="nb step"
        aria-label="前进"
        title="前进（⌘]）"
        disabled={!onForward}
        onClick={onForward}
      >
        <Icon name="chevron" size={17} />
      </button>
      {props.children}
    </div>
  );
}
