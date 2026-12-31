import { archiveAll } from '@shared/archive';
import { placeKey } from '@shared/sameproject';
import { projectMenu } from '@shared/projectmenu';
import { allRows, type Section } from '@shared/sessionlist';
import { router } from 'expo-router';
import { useState } from 'react';

import { projectHref } from '@/components/settings/at';
import { Confirm } from '@/components/settings/confirm';
import { MenuSheet } from '@/components/settings/menu-sheet';
import { copy, toast } from '@/components/toast';
import { openNew } from '@/layout/go';
import { useBulk } from '@/rift/bulk';
import { hiddenProjects } from '@/rift/marks';
import { searchHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';

// ProjectMenu is what can be done with a project of the task list, on every device that has it.
export function ProjectMenu(props: { section: Section; onClose(): void }) {
  const { section: s, onClose } = props;
  const { state, me, deviceOnline, deviceName, muted, mute } = useTaskStore();
  const bulk = useBulk();
  const [asking, setAsking] = useState(false);
  const tasks = Object.values(state.tasks);
  const places = s.places ?? [];
  const keys = places.map((p) => placeKey(p.device, p.path));
  const all = archiveAll(tasks, places, me, deviceOnline);
  const gave = all.tasks.filter((t) => s.given?.tasks.includes(t)).length;
  if (asking)
    return (
      <Confirm
        title={`归档「${s.name}」里 ${all.tasks.length} 个没在运行的任务？`}
        body={`${gave ? `其中 ${gave} 件是总管派的。` : ''}${all.left ? `不会归档的：${all.left}。` : ''}归档后可以在列表最下面的“已归档”里找回。`}
        action="归档"
        danger={false}
        onYes={async () => {
          const o = await bulk.start('archive', {
            take: all.tasks,
            skipped: [],
          });
          if (Object.keys(o.failed).length) return o.text;
          toast(o.text);
          return null;
        }}
        onClose={onClose}
      />
    );
  return (
    <MenuSheet
      title={s.name}
      items={projectMenu({
        tasks,
        places,
        me,
        // There is no Finder here, as in a browser.
        web: true,
        online: deviceOnline,
        deviceName,
        muted,
        onSettings: (p) => router.push(projectHref(p.device, p.path)),
        onNew: (p) => openNew(p.device, p.path),
        onSearch: () => router.push(searchHref(allRows(s)[0]?.task.key)),
        onShowInFinder: () => {},
        onCopy: (p) => void copy(p.path),
        onMute: (_, on) => {
          mute(places, on);
          toast(on ? '这个项目不再发通知' : '这个项目会发通知');
        },
        onArchiveAll: () => setAsking(true),
        onHide: () => {
          hiddenProjects.set(keys, true);
          toast('已隐藏，可以在设置的“项目”里找回');
        },
      })}
      onClose={onClose}
      stay={['归档所有任务']}
    />
  );
}
