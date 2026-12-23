import { Fragment, type ReactNode, useState } from 'react';

import { Entry } from '@/components/setting-page';
import { Choice, Sheet, SheetHeading } from '@/components/sheet';
import type { IconName } from '@/components/icon';

export type Option<T> =
  | { heading: string }
  | { value: T; label: string; sub?: string; mark?: ReactNode };

// Pick is a setting that is one of several, chosen on a sheet of its own.
export function Pick<T extends string>(props: {
  label: string;
  icon?: IconName;
  note?: string;
  value: T;
  // What it is set to, when that is not among the options.
  shown?: string;
  options: Option<T>[];
  disabled?: boolean;
  // The note says already what it is set to.
  brief?: boolean;
  onPick(value: T): void;
}) {
  const [open, setOpen] = useState(false);
  const now = props.options.find(
    (o) => 'value' in o && o.value === props.value,
  );
  return (
    <>
      <Entry
        label={props.label}
        icon={props.icon}
        note={props.note}
        value={
          props.brief
            ? undefined
            : now && 'value' in now
              ? now.label
              : (props.shown ?? '')
        }
        disabled={props.disabled}
        onPress={() => setOpen(true)}
      />
      {open && (
        <Sheet
          label={props.label}
          title={props.label}
          onClose={() => setOpen(false)}
        >
          {props.options.map((o, i) => (
            <Fragment key={i}>
              {'heading' in o ? (
                <SheetHeading>{o.heading}</SheetHeading>
              ) : (
                <Choice
                  label={o.label}
                  sub={o.sub}
                  mark={o.mark}
                  on={o.value === props.value}
                  onPress={() => {
                    setOpen(false);
                    if (o.value !== props.value) props.onPick(o.value);
                  }}
                />
              )}
            </Fragment>
          ))}
        </Sheet>
      )}
    </>
  );
}
