import { groupLabel } from '@shared/groupworktree';
import { hiddenKey, wholeProject } from '@shared/hidden';
import { projectLabels } from '@shared/projects';
import { routes } from '@shared/routes';
import { placeKey } from '@shared/sameproject';
import { categoryDesc } from '@shared/settingsnav';
import { router } from 'expo-router';
import { useState } from 'react';

import { shownDevices } from '@/components/device-list';
import { ProjectIcon } from '@/components/project-icon';
import { Entry, Group, Note, SettingPage } from '@/components/setting-page';
import { projectHref } from '@/components/settings/at';
import { FolderPicker } from '@/components/settings/folder-picker';
import { NewGroup } from '@/components/settings/new-group';
import { TextButton } from '@/components/text-button';
import { hiddenProjects } from '@/rift/marks';
import { useTaskStore } from '@/rift/tasks';
import { useAsk } from '@/rift/use-ask';

// AddProject adds a folder of a device, or makes a project group there.
export function AddProject(props: { device: string; deviceName: string }) {
  const { device, deviceName } = props;
  const ask = useAsk();
  const { reloadProjects } = useTaskStore();
  const [open, setOpen] = useState<'folder' | 'group' | null>(null);
  const done = (path: string) => {
    setOpen(null);
    reloadProjects(device);
    router.push(projectHref(device, path));
  };
  return (
    <>
      <Entry
        label="添加项目"
        icon="plus"
        end={null}
        onPress={() => setOpen('folder')}
      />
      <Entry
        label="新建项目组"
        icon="plus"
        end={null}
        onPress={() => setOpen('group')}
      />
      {open === 'folder' && (
        <FolderPicker
          device={device}
          title={`在 ${deviceName} 上添加项目`}
          body="选一个文件夹，Agent 就能读写它里面的文件。"
          action="添加这个文件夹"
          onPick={async (path) => {
            const r = await ask(routes.addWorkdirAt(device, path));
            if (!r.ok) return r.error;
            setOpen(null);
            reloadProjects(device);
            return null;
          }}
          onClose={() => setOpen(null)}
        />
      )}
      {open === 'group' && (
        <NewGroup
          device={device}
          deviceName={deviceName}
          onCreated={(p) => done(p.path)}
          onClose={() => setOpen(null)}
        />
      )}
    </>
  );
}

export function ProjectsPage() {
  const { devices, projects, same } = useTaskStore();
  const hidden = hiddenProjects.useAll();
  const list = shownDevices(devices).filter((d) => d.kind !== 'phone');
  return (
    <SettingPage title="项目">
      <Note>{categoryDesc('projects', 'phone')}</Note>
      {devices === null && <Note>正在读取设备…</Note>}
      {devices !== null && !list.length && <Note>你还没有设备。</Note>}
      {list.map((d) => {
        const id = d.info.device_id;
        const name = d.info.name || id;
        const own = d.online ? (projects[id] ?? []) : [];
        const labels = projectLabels(own);
        return (
          <Group key={id} title={d.online ? name : `${name}，离线`}>
            {!d.online && <Note>设备上线后才能看到它的项目</Note>}
            {d.online && !own.length && <Note>这台设备还没有项目</Note>}
            {[...own]
              .sort((a, b) => a.name.localeCompare(b.name))
              .map((p) => {
                const label = labels.get(p.path) ?? p.name;
                const away = hidden.has(hiddenKey(id, p.path));
                return (
                  <Entry
                    key={p.path}
                    label={label}
                    mark={<ProjectIcon name={p.name} size={26} />}
                    value={p.multi_repo ? groupLabel(p) : undefined}
                    note={p.path}
                    mono
                    end={
                      away ? (
                        <TextButton
                          label="取消隐藏"
                          quiet
                          onPress={() =>
                            hiddenProjects.set(
                              wholeProject(same, {
                                device: id,
                                path: p.path,
                              }).map((x) => placeKey(x.device, x.path)),
                              false,
                            )
                          }
                        />
                      ) : undefined
                    }
                    onPress={() => router.push(projectHref(id, p.path))}
                  />
                );
              })}
            {d.online && d.mine !== false && (
              <AddProject device={id} deviceName={name} />
            )}
          </Group>
        );
      })}
      <Note>
        一个文件夹里直接放着几个 git
        仓库时，添加它就是项目组。移除只取消登记，不删除那台设备上的文件。
      </Note>
    </SettingPage>
  );
}
