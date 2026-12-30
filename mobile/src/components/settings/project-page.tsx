import { addresses, downloading } from '@shared/groupworktree';
import { pathTail } from '@shared/projects';
import { groupSetting } from '@shared/projectgroup';
import { type Route, routes } from '@shared/routes';
import type {
  AddReposRequest,
  Project,
  ProjectGroup,
  ProjectRepo,
} from '@shared/types';
import { useState } from 'react';
import { StyleSheet, View } from 'react-native';

import { Button } from '@/components/button';
import { ProjectIcon } from '@/components/project-icon';
import {
  Entry,
  Field,
  Group,
  Heading,
  Note,
  Problem,
  SettingPage,
} from '@/components/setting-page';
import { ProjectEnv } from '@/components/settings/agent-env';
import { Confirm } from '@/components/settings/confirm';
import { MenuSheet } from '@/components/settings/menu-sheet';
import { RulesEntry } from '@/components/settings/rules-page';
import { TextButton } from '@/components/text-button';
import { copy, toast } from '@/components/toast';
import { goBack } from '@/layout/go';
import { useTaskStore } from '@/rift/tasks';
import { useAsk, useRead } from '@/rift/use-ask';
import { space } from '@/theme/tokens';

const stateText = (r: ProjectRepo) =>
  r.state === 'ready'
    ? '已下载'
    : r.state === 'cloning'
      ? '正在下载…'
      : (r.error ?? '下载失败');

// Repos are the repositories of a project group: how far each is, and adding more by address.
function Repos(props: {
  project: Project;
  device: string;
  onChanged(): Promise<void>;
}) {
  const { project, device } = props;
  const ask = useAsk();
  const [urls, setUrls] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const repos = project.repos ?? [];
  const run = async (route: Route) => {
    setBusy(true);
    const r = await ask(route);
    setError(r.ok ? '' : r.error);
    if (r.ok) await props.onChanged();
    setBusy(false);
    return r.ok;
  };
  const add = (list: string[]) =>
    run(
      routes.addRepos(device, {
        path: project.path,
        urls: list,
      } satisfies AddReposRequest),
    );
  return (
    <Group
      title={`仓库（${repos.length}）`}
      note="不要的仓库直接从文件夹里删掉，Rift 不会删你的代码。"
    >
      {repos.map((r) => (
        <Entry
          key={r.name}
          label={r.name}
          icon="branch"
          note={stateText(r)}
          warn={r.state === 'failed'}
          disabled={busy}
          end={
            r.state === 'ready' ? null : (
              <View style={styles.acts}>
                {r.state === 'failed' && (
                  <TextButton
                    label="重试"
                    disabled={busy}
                    onPress={() => void add([r.url ?? ''])}
                  />
                )}
                <TextButton
                  label="去掉"
                  quiet
                  disabled={busy}
                  onPress={() =>
                    void run(
                      routes.removeRepo(device, {
                        path: project.path,
                        name: r.name,
                      }),
                    )
                  }
                />
              </View>
            )
          }
          onPress={() => r.url && void copy(r.url, '已复制地址')}
        />
      ))}
      {!repos.length && <Note>还没有仓库</Note>}
      <Field
        label="添加仓库"
        mono
        multiline
        value={urls}
        placeholder="git 地址，每行一个"
        onChangeText={setUrls}
      />
      <Problem>{error}</Problem>
      <Button
        label="添加并下载"
        busy={busy}
        disabled={!addresses(urls).length}
        onPress={() =>
          void add(addresses(urls)).then((ok) => ok && setUrls(''))
        }
        style={styles.gap}
      />
    </Group>
  );
}

// ProjectPage is one project on one device.
export function ProjectPage(props: { device: string; path: string }) {
  const { device, path } = props;
  const { deviceName, deviceOnline, devices } = useTaskStore();
  const online = deviceOnline(device);
  const [busy, setBusy] = useState(false);
  const list = useRead<Project[]>(
    online ? routes.projects(device) : null,
    busy ? 2000 : undefined,
  );
  const project = list.data?.find((p) => p.path === path);
  // While something downloads into it, how far that is.
  if (downloading(project) !== busy) setBusy(downloading(project));
  const own = devices?.find((d) => d.info.device_id === device)?.mine !== false;
  if (project && own)
    return (
      <Form
        key={`${device} ${path}`}
        project={project}
        device={device}
        onChanged={list.reload}
      />
    );
  return (
    <SettingPage title={pathTail(path)} sub={deviceName(device)} below>
      <Note>
        {!online
          ? devices === null
            ? '正在读取设备…'
            : '设备离线，上线后才能看和改这个项目。'
          : project
            ? '项目的设置只有设备主人能改。'
            : list.loading
              ? '正在读取…'
              : list.error || '找不到这个项目，它可能已经被移除。'}
      </Note>
    </SettingPage>
  );
}

function Form(props: {
  project: Project;
  device: string;
  onChanged(): Promise<void>;
}) {
  const { project, device } = props;
  const ask = useAsk();
  const store = useTaskStore();
  const [name, setName] = useState(project.default_name ? '' : project.name);
  const [nameWas, setNameWas] = useState(name);
  const [branch, setBranch] = useState(project.default_branch ?? '');
  const [script, setScript] = useState(project.init_script ?? '');
  const [env, setEnv] = useState(project.agent_startup_env ?? {});
  // The group picked here and not saved yet.
  const [group, setGroup] = useState<ProjectGroup>();
  const [grouping, setGrouping] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [removing, setRemoving] = useState(false);
  const fallback = pathTail(project.path).split('/').pop() || project.path;
  const shown = name.trim() || fallback;
  const where = store.deviceName(device);
  const with_ = groupSetting({
    project,
    device,
    group: group ?? project.group ?? { mode: 'auto' },
    projects: store.projects,
    order: store.order,
    self: '',
    deviceName: store.deviceName,
    onPick: setGroup,
  });
  const save = async () => {
    setBusy(true);
    setError('');
    const r = await ask<Project>(
      routes.updateProject(device, {
        path: project.path,
        name: name.trim() ? name : '',
        name_was: nameWas,
        init_script: script,
        agent_startup_env: env,
        ...(group ? { group } : {}),
        ...(project.multi_repo ? { default_branch: branch } : {}),
      }),
    );
    setBusy(false);
    if (!r.ok) return setError(r.error);
    setName(r.data.default_name ? '' : r.data.name);
    setNameWas(r.data.default_name ? '' : r.data.name);
    setEnv(r.data.agent_startup_env ?? {});
    setBranch(r.data.default_branch ?? '');
    await props.onChanged();
    setGroup(undefined);
    store.reloadProjects(device);
    toast('已保存');
  };
  return (
    <SettingPage
      title={shown}
      sub={`在 ${where} 上`}
      below
      foot={
        <View style={styles.foot}>
          <Problem>{error}</Problem>
          <Button
            label="保存"
            primary
            busy={busy}
            onPress={() => void save()}
          />
        </View>
      }
    >
      <Field
        label="名称"
        value={name}
        maxLength={40}
        placeholder={fallback}
        help="留空就用文件夹的名字"
        onChangeText={setName}
      />
      <Entry
        label="路径"
        note={project.path}
        mono
        end={
          <TextButton
            label="复制"
            quiet
            onPress={() => void copy(project.path)}
          />
        }
        onPress={() => void copy(project.path)}
      />
      <Entry
        label="在列表里和谁合成一组"
        mark={<ProjectIcon name={shown} size={24} />}
        note={
          project.group
            ? `${with_.label}。${with_.hint}`
            : '这台设备的 Rift 版本太旧，更新后才能改。'
        }
        disabled={!project.group}
        onPress={() => setGrouping(true)}
      />
      {project.multi_repo && (
        <>
          <RulesEntry project={project} device={device} />
          <Repos
            project={project}
            device={device}
            onChanged={props.onChanged}
          />
          <Field
            label="默认分支"
            mono
            value={branch}
            placeholder="不填就用每个仓库的主分支"
            help="新任务的 worktree 默认从这个分支开始，优先用远端的。新建任务时还能按仓库改。"
            onChangeText={setBranch}
          />
        </>
      )}
      <Field
        label="初始化脚本"
        mono
        multiline
        value={script}
        placeholder="npm install"
        help="每个新任务开始前在项目目录里运行，比如安装依赖、拉最新代码。"
        onChangeText={setScript}
      />
      <Heading>Agent 启动环境</Heading>
      <ProjectEnv
        device={device}
        deviceName={where}
        path={project.path}
        value={env}
        onChange={setEnv}
      />
      <Group>
        <Entry label="移除项目" danger onPress={() => setRemoving(true)} />
      </Group>
      {grouping && (
        <MenuSheet
          title="在列表里和谁合成一组"
          items={with_.menu}
          onClose={() => setGrouping(false)}
        />
      )}
      {removing && (
        <Confirm
          title={`移除项目「${shown}」？`}
          body="移除后 Agent 不能再访问这个目录，已有的任务和这个目录里的文件都不会删除。"
          action="移除"
          onYes={async () => {
            const r = await ask(routes.removeWorkdir(device, project.path));
            if (!r.ok) return r.error;
            store.reloadProjects(device);
            goBack();
            return null;
          }}
          onClose={() => setRemoving(false)}
        />
      )}
    </SettingPage>
  );
}

const styles = StyleSheet.create({
  acts: { flexDirection: 'row' },
  gap: { marginTop: space.md },
  foot: {
    width: '100%',
    maxWidth: 640,
    paddingHorizontal: 20,
    paddingVertical: space.sm,
  },
});
