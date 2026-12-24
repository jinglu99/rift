import type { EnvVarRef, Event } from '@shared/types';
import { StyleSheet, Text, View } from 'react-native';

import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

function Vars(props: {
  title: string;
  vars: EnvVarRef[];
  // What to say beside a variable besides its note, '' for nothing.
  mark(v: EnvVarRef): string;
}) {
  const c = usePalette();
  return (
    <View style={styles.block}>
      {props.title !== '' && (
        <Text style={[styles.title, { color: c.textTertiary }]}>
          {props.title}
        </Text>
      )}
      <View style={[styles.box, { borderColor: c.separator }]}>
        {props.vars.map((v, i) => (
          <View
            key={v.name}
            style={[
              styles.row,
              i > 0 && {
                borderTopWidth: StyleSheet.hairlineWidth,
                borderTopColor: c.separator,
              },
            ]}
          >
            <Text selectable style={[styles.name, { color: c.text }]}>
              {v.name}
            </Text>
            {!!v.note && (
              <Text style={[styles.note, { color: c.textSecondary }]}>
                {v.note}
              </Text>
            )}
            {props.mark(v) !== '' && (
              <Text style={[styles.note, styles.mark, { color: c.text }]}>
                {props.mark(v)}
              </Text>
            )}
          </View>
        ))}
      </View>
    </View>
  );
}

// EnvOnCard is what an approval card adds for a command that uses or saves variables.
export function EnvOnCard({ ev }: { ev: Event }) {
  return (
    <>
      {!!ev.env_vars?.length && (
        <Vars
          title="会用到这些环境变量，批准后本任务内不再单独询问"
          vars={ev.env_vars}
          mark={(v) => (v.has_value ? '' : '这台设备没有值')}
        />
      )}
      {!!ev.env_saves?.length && (
        <Vars
          title="会把结果保存成环境变量，值不会进入对话"
          vars={ev.env_saves.map((v) => ({
            ...v,
            note: v.note || (v.has_value ? '' : '新变量，只保存在这台设备'),
          }))}
          mark={(v) => (v.has_value ? '会替换现有的值' : '')}
        />
      )}
    </>
  );
}

// EnvAsked is the variable the agent asks for; its value is typed in on a computer.
export function EnvAsked({ ev }: { ev: Event }) {
  const c = usePalette();
  return (
    <>
      <Vars
        title=""
        vars={
          ev.env_vars ?? [
            { name: String(ev.input?.name ?? ''), has_value: false },
          ]
        }
        mark={() => ''}
      />
      <Text style={[styles.hint, { color: c.textSecondary }]}>
        值只能在电脑上填写。请打开电脑上的 Rift，在这个任务里填好后会自动继续。
      </Text>
    </>
  );
}

const styles = StyleSheet.create({
  block: { gap: 6 },
  title: { fontSize: 12, lineHeight: 17, fontWeight: '600' },
  box: { borderWidth: StyleSheet.hairlineWidth, borderRadius: radius.control },
  row: {
    flexDirection: 'row',
    flexWrap: 'wrap',
    alignItems: 'baseline',
    columnGap: 10,
    paddingVertical: space.sm,
    paddingHorizontal: space.md,
  },
  name: {
    fontFamily: 'monospace',
    fontSize: 13.5,
    lineHeight: 20,
    fontWeight: '600',
  },
  note: { fontSize: 14, lineHeight: 20 },
  mark: { fontWeight: '600' },
  hint: { fontSize: 14, lineHeight: 20 },
});
