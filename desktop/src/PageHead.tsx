import type { ReactNode } from 'react';

// The title, one line on what the page is for, and the page's main action (artboard settings-redesign, direction A).
export function PageHead(props: {
  title: string;
  desc?: ReactNode;
  children?: ReactNode;
}) {
  return (
    <header className="phead">
      <div className="phead-t">
        <h1>{props.title}</h1>
        {props.desc && <p>{props.desc}</p>}
      </div>
      {props.children}
    </header>
  );
}
