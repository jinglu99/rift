import type { MenuEntry } from '@shared/menu';
import { Fragment, useState } from 'react';

import { ProjectIcon } from '@/components/project-icon';
import { Choice, Sheet, SheetHeading, SheetItem } from '@/components/sheet';

// MenuSheet is a menu as every client puts it together; what one of its items opens takes its place.
export function MenuSheet(props: {
  title: string;
  items: MenuEntry[];
  // Those that ask something here before they are done.
  stay?: string[];
  onClose(): void;
}) {
  const [at, setAt] = useState<{ title: string; items: MenuEntry[] }>();
  const { title, items } = at ?? props;
  return (
    <Sheet label={title} title={title} onClose={props.onClose}>
      {items.map((m, i) => (
        <Fragment key={i}>
          {'heading' in m ? (
            <SheetHeading>{m.heading}</SheetHeading>
          ) : 'note' in m ? null : m.checked !== undefined ? (
            <Choice
              label={m.label}
              sub={m.path ?? m.hint}
              mark={
                m.project ? (
                  <ProjectIcon name={m.project} size={24} />
                ) : undefined
              }
              on={m.checked}
              disabled={m.disabled}
              onPress={() => {
                props.onClose();
                m.onPick?.();
              }}
            />
          ) : (
            <SheetItem
              label={m.label}
              icon={m.icon}
              note={m.path}
              why={m.hint}
              disabled={m.disabled}
              danger={m.danger}
              onPress={() => {
                if (m.sub) return setAt({ title: m.label, items: m.sub });
                if (!props.stay?.includes(m.label)) props.onClose();
                m.onPick?.();
              }}
            />
          )}
        </Fragment>
      ))}
    </Sheet>
  );
}
