import type { ReactNode } from 'react';

import { IconButton } from '@/components/icon-button';
import { Page, PageHead } from '@/layout/page';
import { usePanes } from '@/layout/panes';

// PanelPage is a panel with its head: the way back to what lies under it, and out of all of them.
export function PanelPage(props: {
  title: string;
  sub?: string;
  // Absent for the first one.
  onBack?(): void;
  onClose(): void;
  right?: ReactNode;
  children: ReactNode;
}) {
  const { split } = usePanes();
  return (
    <Page as="panel">
      <PageHead
        small
        title={props.title}
        sub={props.sub}
        back={
          props.onBack
            ? { label: '返回上一层', go: props.onBack }
            : split
              ? false
              : { go: props.onClose }
        }
        right={
          <>
            {props.right}
            {split && (
              <IconButton icon="close" label="关闭" onPress={props.onClose} />
            )}
          </>
        }
      />
      {props.children}
    </Page>
  );
}
