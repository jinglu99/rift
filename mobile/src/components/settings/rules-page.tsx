import { pathTail } from '@shared/projects';
import {
  fileSays,
  lengthSays,
  type RuleCard,
  ruleCards,
  rulesSummary,
} from '@shared/projectrules';
import { routes } from '@shared/routes';
import type { Project, ProjectRules } from '@shared/types';
import { router } from 'expo-router';
import { StyleSheet, Text, View } from 'react-native';

import { Entry, Group, Note, SettingPage } from '@/components/setting-page';
import { rulesHref } from '@/components/settings/at';
import { useTaskStore } from '@/rift/tasks';
import { useRead } from '@/rift/use-ask';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

const intro = '写给 Agent 的规矩，这个项目组的任务都会先读。';
const tooOld = '这台设备的 Rift 版本太旧，更新后才能看这里的规范。';

function useRules(device: string, path: string) {
  const { devices, deviceOnline } = useTaskStore();
  const dev = devices?.find((d) => d.info.device_id === device);
  const old = !!dev && !dev.info.edits_rules;
  const online = deviceOnline(device);
  const read = useRead<ProjectRules>(
    online && !old ? routes.projectRules(device, path) : null,
  );
  return { ...read, dev, old, online };
}

// RulesEntry leads from a project group to its rules.
export function RulesEntry(props: { project: Project; device: string }) {
  const { path } = props.project;
  const { data, error, old } = useRules(props.device, path);
  const sum = data && rulesSummary(data, new Date());
  const says = old
    ? tooOld
    : error || (sum ? [sum.names, sum.says].filter(Boolean).join(' ') : '');
  return (
    <Group title="规范" note={intro}>
      <Entry
        label="规范"
        icon="file"
        note={says || '正在读取…'}
        disabled={old}
        onPress={() => router.push(rulesHref(props.device, path))}
      />
    </Group>
  );
}

// One text of all of a long file is more than Android lays out at once.
const PART = 4000;
function parts(text: string): string[] {
  const out: string[] = [];
  let part = '';
  for (const line of text.replace(/\r?\n$/, '').split(/\r?\n/)) {
    if (part && part.length + line.length > PART) {
      out.push(part);
      part = '';
    }
    part += part ? `\n${line}` : line || ' ';
  }
  return part ? [...out, part] : out;
}

function Rules({ card }: { card: RuleCard }) {
  const c = usePalette();
  const { file } = card;
  const missing = file.state === 'missing';
  const length = lengthSays(file.name, file.text ?? '');
  return (
    <Group title={file.name}>
      {file.state !== 'blocked' && (
        <Note>
          {`${card.who}\n${missing ? '还没有' : fileSays(file, new Date())}`}
        </Note>
      )}
      {file.state === 'blocked' && <Note>{`${file.problem}。`}</Note>}
      {!!file.text && (
        <View style={[styles.text, { backgroundColor: c.code }]}>
          {parts(file.text).map((p, i) => (
            <Text key={i} selectable style={[styles.mono, { color: c.text }]}>
              {p}
            </Text>
          ))}
        </View>
      )}
      {!!length && <Note>{length}</Note>}
      {!!card.note && <Note>{card.note}</Note>}
    </Group>
  );
}

// RulesPage shows the rules of a project group; they are written on a computer (decision 0283).
export function RulesPage(props: { device: string; path: string }) {
  const { deviceName, devices } = useTaskStore();
  const { data, error, old, online, dev } = useRules(props.device, props.path);
  return (
    <SettingPage
      title="规范"
      sub={`${pathTail(props.path)}，在 ${deviceName(props.device)} 上`}
      below
    >
      {dev?.mine === false ? (
        <Note>项目组的规范只有设备主人能看。</Note>
      ) : devices === null ? (
        <Note>正在读取设备…</Note>
      ) : !online ? (
        <Note>设备离线，上线后才能看这里的规范。</Note>
      ) : old ? (
        <Note>{tooOld}</Note>
      ) : !data ? (
        <Note>{error || '正在读取…'}</Note>
      ) : (
        <>
          <Note>{intro}</Note>
          {ruleCards(data).map((card) => (
            <Rules key={card.file.name} card={card} />
          ))}
          {ruleCards(data).some((x) => x.file.state !== 'blocked') && (
            <Note>要改请到电脑上，在“设置 → 项目”里改。</Note>
          )}
        </>
      )}
    </SettingPage>
  );
}

const styles = StyleSheet.create({
  text: {
    padding: space.md,
    borderRadius: radius.control,
    marginTop: space.sm,
  },
  mono: { fontFamily: 'monospace', fontSize: 13, lineHeight: 20 },
});
