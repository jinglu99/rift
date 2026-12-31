import { accountDeviceFor } from '@shared/account';
import { relayAllowed, pagesAllowed, terminalAllowed } from '@shared/devices';
import {
  toolLines,
  toolsText,
  withoutTool,
  withTool,
} from '@shared/devicetools';
import { projectLabels } from '@shared/projects';
import { forwards, perDevice, routeLabel } from '@shared/providers';
import { type Route, routes } from '@shared/routes';
import type {
  AccountDevice,
  Device,
  DeviceSettings,
  DeviceTools,
  ProvidersView,
  ReadDirs,
} from '@shared/types';
import type { Updating } from '@shared/update';
import { router } from 'expo-router';
import { useState } from 'react';

import { ProjectIcon } from '@/components/project-icon';
import { Entry, Fact, Group, Note, Problem } from '@/components/setting-page';
import { projectHref, settingsHref } from '@/components/settings/at';
import { Confirm } from '@/components/settings/confirm';
import { FolderPicker } from '@/components/settings/folder-picker';
import { removalOf } from '@/components/settings/other-devices';
import { AddProject } from '@/components/settings/projects-page';
import { RoutePick } from '@/components/settings/route-pick';
import { OpenedPages } from '@/components/settings/opened-pages';
import { ShareDevice } from '@/components/settings/share-device';
import { UpdateGroup } from '@/components/settings/update-group';
import { SheetSwitch } from '@/components/sheet';
import { TextButton } from '@/components/text-button';
import { TextPrompt } from '@/components/text-prompt';
import { goBack } from '@/layout/go';
import { useTaskStore } from '@/rift/tasks';
import { useAsk, useRead } from '@/rift/use-ask';

type FolderRoot = { path: string; default: boolean };

// Root is where riftd makes a kind of folder on the device.
function Root(props: {
  device: string;
  title: string;
  note: string;
  pick: string;
  read: Route;
  put(path: string): Route;
}) {
  const ask = useAsk();
  const root = useRead<FolderRoot>(props.read);
  const [picking, setPicking] = useState(false);
  const [error, setError] = useState('');
  const put = async (path: string) => {
    const r = await ask<FolderRoot>(props.put(path));
    if (!r.ok) return r.error;
    root.set(r.data);
    setPicking(false);
    return null;
  };
  return (
    <Group title={props.title} note={props.note}>
      <Entry
        label={root.data?.default ? '默认位置' : '自己选的位置'}
        icon="folder"
        note={root.data?.path ?? (root.error ? '' : '正在读取…')}
        mono
        disabled={!root.data}
        end={
          root.data && !root.data.default ? (
            <TextButton
              label="恢复默认"
              quiet
              onPress={() => void put('').then((e) => setError(e ?? ''))}
            />
          ) : undefined
        }
        onPress={() => setPicking(true)}
      />
      <Problem>{error || root.error}</Problem>
      {picking && (
        <FolderPicker
          device={props.device}
          title={`选${props.title}`}
          body={props.pick}
          action="用这个文件夹"
          onPick={put}
          onClose={() => setPicking(false)}
        />
      )}
    </Group>
  );
}

function ReadOnly({ device }: { device: string }) {
  const ask = useAsk();
  const dirs = useRead<ReadDirs>(routes.readDirs(device));
  const [error, setError] = useState('');
  const list = dirs.data?.dirs ?? [];
  const remove = async (dir: string) => {
    const r = await ask<ReadDirs>(routes.removeReadDir(device, dir));
    setError(r.ok ? '' : r.error);
    if (r.ok) dirs.set(r.data);
  };
  return (
    <Group
      title="只读目录"
      note="这台设备上你自己的任务可以读这些目录里的文件，不能修改；分享给别人的不受影响。"
    >
      {dirs.data && !list.length && (
        <Note>
          还没有。任务要读项目以外的文件时，在确认卡片上选“以后都允许读”就会加到这里。
        </Note>
      )}
      {list.map((dir) => (
        <Entry
          key={dir}
          label={dir.split('/').pop() || dir}
          note={dir}
          mono
          end={
            <TextButton label="移除" danger onPress={() => void remove(dir)} />
          }
        />
      ))}
      <Problem>{error || dirs.error}</Problem>
    </Group>
  );
}

// DeviceSettings are what lives on one of the user's own devices (decision 0111).
export function DeviceSettingsPart(props: {
  d: Device;
  updating: Updating | null;
  onUpdating(u: Updating | null): void;
}) {
  const { d } = props;
  const id = d.info.device_id;
  const ask = useAsk();
  const { projects, deviceName, devices } = useTaskStore();
  const own = projects[id] ?? [];
  const labels = projectLabels(own);
  const settings = useRead<DeviceSettings>(routes.deviceSettings(id));
  const providers = useRead<ProvidersView>(routes.providers(id));
  const [error, setError] = useState('');
  const save = async (s: DeviceSettings) => {
    const r = await ask<DeviceSettings>(routes.setDeviceSettings(id, s));
    setError(r.ok ? '' : r.error);
    if (r.ok) settings.set(r.data);
    return r.ok ? null : r.error;
  };
  const name = (x: string) =>
    devices?.some((y) => y.info.device_id === x) ? deviceName(x) : '另一台设备';
  return (
    <>
      <Group title="项目">
        {[...own]
          .sort((a, b) => a.name.localeCompare(b.name))
          .map((p) => (
            <Entry
              key={p.path}
              label={labels.get(p.path) ?? p.name}
              mark={<ProjectIcon name={p.name} size={26} />}
              note={p.path}
              mono
              onPress={() => router.push(projectHref(id, p.path))}
            />
          ))}
        <AddProject device={id} deviceName={d.info.name || id} />
      </Group>
      <Group
        title="模型供应商"
        note="Agent 总在这台设备上运行。谁能用在「模型供应商」里选；选了自定义的，可以在这里改这台设备怎么用。"
      >
        {providers.data && !providers.data.providers.length && (
          <Note>还没有模型供应商</Note>
        )}
        {providers.data?.providers.map((v) => {
          const self = v.self.device_id;
          const st = v.devices.find((x) => x.device_id === self) ?? v.self;
          const home = v.provider.home_device_id === self;
          if (home ? !forwards(v) : !perDevice(v.provider.sharing))
            return (
              <Fact
                key={v.provider.id}
                name={v.provider.name}
                value={routeLabel(st, name)}
              />
            );
          return !home ? (
            <RoutePick
              key={v.provider.id}
              label={v.provider.name}
              through={id}
              v={v}
              st={st}
              name={name}
              onChanged={() => void providers.reload()}
            />
          ) : (
            <SheetSwitch
              key={v.provider.id}
              label={v.provider.name}
              note={`${routeLabel(st, name)}，打开后替其他设备转发`}
              on={!settings.data || relayAllowed(settings.data, v.provider.id)}
              disabled={!settings.data}
              onChange={(on) =>
                void save({ relay_providers: { [v.provider.id]: on } })
              }
            />
          );
        })}
        <Problem>{providers.error}</Problem>
        <Entry
          label="管理供应商"
          onPress={() => router.push(settingsHref({ cat: 'providers' }))}
        />
      </Group>
      <Root
        device={id}
        title="对话文件夹"
        note="每个对话在这里新建一个自己的文件夹。换位置不会搬动已有的对话。"
        pick="新对话会在这个文件夹里各建一个自己的文件夹，Rift 需要能在这里写文件。"
        read={routes.chatRoot(id)}
        put={(path) => routes.setChatRoot(id, path)}
      />
      <Root
        device={id}
        title="单独的文件夹"
        note="任务另外拿一份项目出来改时（git worktree），新的都放在这里。换位置不会搬动已有的。"
        pick="不能选项目里面或对话文件夹里面的文件夹，Rift 需要能在这里写文件。"
        read={routes.worktreeRoot(id)}
        put={(path) => routes.setWorktreeRoot(id, path)}
      />
      <ReadOnly device={id} />
      <Group title="终端和网页">
        <SheetSwitch
          label="允许从其他设备打开终端"
          note="关闭后，手机和其他电脑都不能打开这台设备的终端"
          on={!settings.data || terminalAllowed(settings.data)}
          disabled={!settings.data}
          onChange={(on) => void save({ remote_terminal: on })}
        />
        <SheetSwitch
          label="允许从其他设备打开网页"
          note="任务在这台设备上起的 localhost 网页；关闭后正在打开的也会断开"
          on={!settings.data || pagesAllowed(settings.data)}
          disabled={!settings.data}
          onChange={(on) => void save({ remote_ports: on })}
        />
        <Problem>{error || settings.error}</Problem>
      </Group>
      <OpenedPages device={id} />
      <Tools device={id} settings={settings.data} onSettings={save} />
      <UpdateGroup
        d={d}
        settings={settings.data}
        updating={props.updating}
        onUpdating={props.onUpdating}
        onSettings={async (s) => void (await save(s))}
      />
    </>
  );
}

// Tools is what the device has that work may need: what Rift found, and what the user says of it.
function Tools(props: {
  device: string;
  settings: DeviceSettings | undefined;
  onSettings(s: DeviceSettings): Promise<string | null>;
}) {
  const tools = useRead<DeviceTools>(routes.capabilities(props.device));
  const [adding, setAdding] = useState(false);
  // An older Rift tells nothing of the kind.
  if (!tools.data) return null;
  const own = props.settings?.tools ?? [];
  return (
    <Group title={toolsText.title} note={toolsText.hint}>
      {toolLines(tools.data.tools).map((l) => (
        <Entry key={l.label} label={l.label} note={l.text} end={null} />
      ))}
      {own.map((t) => (
        <Entry
          key={t.name}
          label={t.name}
          note={t.note}
          end={
            <TextButton
              label="去掉"
              quiet
              onPress={() =>
                void props.onSettings({ tools: withoutTool(own, t.name) })
              }
            />
          }
        />
      ))}
      <Entry
        label="加一个"
        icon="plus"
        end={null}
        onPress={() => setAdding(true)}
      />
      {adding && (
        <TextPrompt
          title="加一个工具"
          label={toolsText.name}
          initial=""
          onSave={(name) =>
            name.trim()
              ? props.onSettings({ tools: withTool(own, { name }) })
              : Promise.resolve('不能空着')
          }
          onClose={() => setAdding(false)}
        />
      )}
    </Group>
  );
}

// DeviceAccount is who a device is shared with, and removing it from the account; also while it is offline.
export function DeviceAccount({ d }: { d: Device }) {
  const ask = useAsk();
  const all = useRead<AccountDevice[]>(routes.server('GET', 'devices'));
  const [removing, setRemoving] = useState(false);
  const mine = accountDeviceFor(all.data ?? null, d);
  if (!mine) return <Problem>{all.error}</Problem>;
  return (
    <>
      <ShareDevice device={mine} />
      <Group note="从账号里移除后它会退出登录，要再用得重新登录。">
        <Entry label="移除设备" danger onPress={() => setRemoving(true)} />
      </Group>
      {removing && (
        <Confirm
          title={`移除 ${mine.name}？`}
          body={removalOf(mine.name)}
          action="确定移除"
          onYes={async () => {
            const r = await ask(
              routes.server('DELETE', `devices/${mine.device_id}`)!,
            );
            if (!r.ok) return r.error;
            goBack();
            return null;
          }}
          onClose={() => setRemoving(false)}
        />
      )}
    </>
  );
}
