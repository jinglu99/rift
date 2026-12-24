import { addresses } from '@shared/groupworktree';
import { routes } from '@shared/routes';
import type { Project } from '@shared/types';
import { useState } from 'react';
import { StyleSheet, View } from 'react-native';

import { Button } from '@/components/button';
import { Entry, Field, Note, Problem } from '@/components/setting-page';
import { FolderPicker } from '@/components/settings/folder-picker';
import { Sheet } from '@/components/sheet';
import { useAsk } from '@/rift/use-ask';
import { variant } from '@/rift/variant';
import { space } from '@/theme/tokens';

// NewGroup makes a project group from git addresses: the device makes the folder and downloads into it (decision 0138).
export function NewGroup(props: {
  device: string;
  deviceName: string;
  onCreated(p: Project): void;
  onClose(): void;
}) {
  const ask = useAsk();
  const [name, setName] = useState('');
  const [parent, setParent] = useState('');
  const [urls, setUrls] = useState('');
  const [branch, setBranch] = useState('');
  const [picking, setPicking] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const create = async () => {
    setBusy(true);
    setError('');
    const r = await ask<Project>(
      routes.addRepos(props.device, {
        name: name.trim(),
        ...(parent ? { parent } : {}),
        ...(branch.trim() ? { default_branch: branch.trim() } : {}),
        urls: addresses(urls),
      }),
    );
    setBusy(false);
    if (r.ok) props.onCreated(r.data);
    else setError(r.error);
  };
  if (picking)
    return (
      <FolderPicker
        device={props.device}
        title="选择放项目组的文件夹"
        body="Rift 会在里面新建一个以项目组名称命名的文件夹。"
        action="放在这里"
        onPick={async (path) => {
          setParent(path);
          setPicking(false);
          return null;
        }}
        onClose={() => setPicking(false)}
      />
    );
  const title = `在 ${props.deviceName} 上新建项目组`;
  return (
    <Sheet label={title} title={title} onClose={props.onClose}>
      <Note>
        项目组是一个装着多个 git 仓库的文件夹，Agent
        可以同时改里面的几个仓库。创建后在后台下载。
      </Note>
      <Field
        label="名称"
        value={name}
        maxLength={40}
        placeholder="也是文件夹的名字"
        onChangeText={setName}
      />
      <Entry
        label="放在哪个文件夹"
        note={parent || `~/${variant.filesDir}/projects`}
        mono
        onPress={() => setPicking(true)}
      />
      <Field
        label="git 地址"
        mono
        multiline
        value={urls}
        placeholder={'每行一个，例如\ngit@github.com:team/api.git'}
        help="用这台设备上已有的 git 登录或 SSH 密钥下载，地址里不要带密码或令牌。"
        onChangeText={setUrls}
      />
      <Field
        label="默认分支"
        mono
        value={branch}
        placeholder="不填就用每个仓库的主分支"
        onChangeText={setBranch}
      />
      <Problem>{error}</Problem>
      <View style={styles.pair}>
        <Button label="取消" onPress={props.onClose} style={styles.half} />
        <Button
          label="创建并下载"
          primary
          busy={busy}
          disabled={!name.trim() || !addresses(urls).length}
          onPress={() => void create()}
          style={styles.half}
        />
      </View>
    </Sheet>
  );
}

const styles = StyleSheet.create({
  pair: { flexDirection: 'row', gap: space.sm, paddingTop: space.lg },
  half: { flex: 1 },
});
