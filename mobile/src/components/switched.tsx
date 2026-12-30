import type { Switched, Way } from '@shared/agentswitch';
import type { Fact } from '@shared/recipient';
import { decodeAttachmentPreview } from '@shared/attachments';
import type { AttachmentRef } from '@shared/types';
import { useEffect, useState } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';

import { Button } from '@/components/button';
import { Icon } from '@/components/icon';
import { Sheet, SheetError, SheetItem } from '@/components/sheet';
import { Markdown } from '@/markdown/markdown';
import { useRiftClient } from '@/rift/context';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// What the user sees of a conversation another agent goes on with (decision 0267).

export type SwitchAct = NonNullable<Extract<Way, { go: 'no' }>['act']>;

const acts: Record<SwitchAct, string> = {
  stop: '停下',
  answer: '去处理',
  background: '去看看',
  login: '去登录',
};

function FactLine({ of }: { of: Fact }) {
  const c = usePalette();
  return (
    <View style={styles.fact}>
      <View style={[styles.dot, { backgroundColor: c.textTertiary }]} />
      <Text style={[styles.says, { color: c.textSecondary }]}>
        {!!of.strong && (
          <Text style={[styles.strong, { color: c.text }]}>{of.strong}</Text>
        )}
        {of.text}
      </Text>
    </View>
  );
}

// AskSwitch says under the models what the one chosen comes to, and takes the user's word.
export function AskSwitch(props: {
  way: Exclude<Way, { go: 'now' }>;
  busy?: boolean;
  onGo(): void;
  onNewTask?(): void;
  // Leads to what is in the way.
  onAct?(act: SwitchAct): void;
  onLimit?(category: string): void;
}) {
  const c = usePalette();
  const { way } = props;
  const act = way.go === 'no' ? way.act : undefined;
  const limit = way.go === 'no' ? way.category : undefined;
  return (
    <View
      accessibilityLabel="换之前"
      style={[styles.ask, { backgroundColor: c.fill }]}
    >
      {!!way.title && (
        <Text style={[styles.title, { color: c.text }]}>{way.title}</Text>
      )}
      {way.go === 'ask'
        ? way.facts.map((f) => (
            <FactLine key={`${f.strong ?? ''}${f.text}`} of={f} />
          ))
        : !!way.note && (
            <Text style={[styles.says, { color: c.textSecondary }]}>
              {way.note}
            </Text>
          )}
      <View style={styles.acts}>
        {act && props.onAct && (
          <Button
            label={acts[act]}
            onPress={() => props.onAct!(act)}
            style={[styles.act, { backgroundColor: c.surface }]}
          />
        )}
        {!!limit && props.onLimit && (
          <Button
            label="去改名单"
            onPress={() => props.onLimit!(limit)}
            style={[styles.act, { backgroundColor: c.surface }]}
          />
        )}
        {!act && props.onNewTask && (way.go === 'no' || way.agent) && (
          <Button
            label="另开任务"
            onPress={props.onNewTask}
            style={[styles.act, { backgroundColor: c.surface }]}
          />
        )}
        {way.go === 'ask' && (
          <Button
            label="换过去"
            primary
            busy={props.busy}
            onPress={props.onGo}
            style={styles.go}
          />
        )}
      </View>
    </View>
  );
}

// SwitchedLine stands where another agent goes on.
export function SwitchedLine(props: { of: Switched; onHandover?(): void }) {
  const c = usePalette();
  const rule = [styles.rule, { backgroundColor: c.separator }];
  return (
    <View style={styles.mark}>
      <View style={styles.line}>
        <View style={rule} />
        <Text style={[styles.where, { color: c.textSecondary }]}>
          {`从这里起由 ${props.of.to.name} 接着做`}
        </Text>
        <View style={rule} />
      </View>
      {!!props.of.handover && props.onHandover && (
        <Pressable
          accessibilityRole="button"
          accessibilityLabel="看交接内容"
          onPress={props.onHandover}
          style={({ pressed }) => [styles.see, { opacity: pressed ? 0.5 : 1 }]}
        >
          <Text style={[styles.seeText, { color: c.text }]}>看交接内容</Text>
        </Pressable>
      )}
    </View>
  );
}

// BrokeDown is where the agent stopped with an error, with a way for another to go on.
export function BrokeDown(props: {
  name: string;
  why: string;
  disabled?: boolean;
  onSwitch(): void;
}) {
  const c = usePalette();
  return (
    <View
      accessibilityRole="alert"
      style={[styles.broke, { backgroundColor: c.surface }]}
    >
      <View style={styles.brokeHead}>
        <Icon name="alert" size={18} color={c.textError} />
        <Text style={[styles.title, styles.grow, { color: c.text }]}>
          {props.name} 出错停下了
        </Text>
      </View>
      <Text style={[styles.says, { color: c.textSecondary }]}>
        它说：{props.why}
      </Text>
      <Button
        label="换个 Agent 接着做"
        disabled={props.disabled}
        onPress={props.onSwitch}
        style={styles.brokeGo}
      />
    </View>
  );
}

// HandoverSheet shows what the agent was told of the conversation, and leads to the whole of it.
export function HandoverSheet(props: {
  device: string;
  taskId: string;
  of: Switched;
  onWhole(a: AttachmentRef): void;
  onClose(): void;
}) {
  const { device, taskId } = props;
  const c = usePalette();
  const client = useRiftClient();
  const [brief, whole] = props.of.handover ?? [];
  const [text, setText] = useState('');
  const [error, setError] = useState('');
  const id = brief?.id;
  useEffect(() => {
    let live = true;
    if (!client || !id) return;
    client.readAttachment(device, taskId, id).then(
      (f) => {
        const got = decodeAttachmentPreview('', f.mime, f.bytes);
        if (!live) return;
        if (got.kind === 'text') setText(got.text);
        else setError('读不到交接内容');
      },
      (e: unknown) =>
        live && setError(e instanceof Error ? e.message : String(e)),
    );
    return () => {
      live = false;
    };
  }, [client, device, taskId, id]);
  return (
    <Sheet
      label="交接内容"
      title={`交给 ${props.of.to.name} 的内容`}
      onClose={props.onClose}
    >
      {text ? (
        <Markdown text={text} />
      ) : (
        !error && (
          <Text style={[styles.says, { color: c.textTertiary }]}>读取中…</Text>
        )
      )}
      <SheetError>{error}</SheetError>
      {whole && (
        <SheetItem
          label="完整原文，含每一步"
          icon="file"
          onPress={() => props.onWhole(whole)}
        />
      )}
    </Sheet>
  );
}

const styles = StyleSheet.create({
  ask: {
    gap: space.xs,
    marginTop: space.sm,
    padding: space.lg,
    borderRadius: radius.container,
  },
  title: { fontSize: 17, lineHeight: 24, fontWeight: '600' },
  grow: { flex: 1 },
  fact: { flexDirection: 'row', gap: 10 },
  dot: { width: 5, height: 5, marginTop: 9, borderRadius: 3 },
  says: { flexShrink: 1, fontSize: 15, lineHeight: 22 },
  strong: { fontWeight: '600' },
  acts: { flexDirection: 'row', gap: space.sm, marginTop: space.sm },
  act: { flex: 1 },
  go: { flex: 1.5 },
  mark: { alignItems: 'center' },
  line: {
    flexDirection: 'row',
    alignItems: 'center',
    alignSelf: 'stretch',
    gap: 10,
  },
  rule: { flex: 1, height: StyleSheet.hairlineWidth },
  where: { flexShrink: 1, fontSize: 13, lineHeight: 20, fontWeight: '500' },
  see: { minHeight: 44, justifyContent: 'center', paddingHorizontal: space.md },
  seeText: {
    fontSize: 14,
    lineHeight: 20,
    fontWeight: '500',
    textDecorationLine: 'underline',
  },
  broke: {
    gap: space.xs,
    padding: space.lg,
    borderRadius: radius.container,
  },
  brokeHead: { flexDirection: 'row', alignItems: 'center', gap: space.sm },
  brokeGo: { marginTop: space.sm },
});
