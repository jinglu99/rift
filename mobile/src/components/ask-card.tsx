import {
  buildAnswers,
  type Choice,
  emptyChoice,
  pickOption,
  pickOther,
  planOf,
  type Question,
  questionsOf,
  reviseMessage,
  setOtherText,
  skipMessage,
} from '@shared/ask';
import type { PermissionDecisionRequest } from '@shared/types';
import { type ReactNode, useMemo, useState } from 'react';
import {
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  View,
} from 'react-native';

import { Markdown } from '@/markdown/markdown';
import { colors, radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

type Respond = (req: PermissionDecisionRequest) => Promise<string | null>;

type CardProps = {
  input: Record<string, unknown>;
  // How many more requests wait after this one.
  more: number;
  online: boolean;
  onRespond: Respond;
};

// useRespond runs one answer at a time and keeps why it failed.
function useRespond(onRespond: Respond) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const respond = async (req: PermissionDecisionRequest) => {
    setBusy(true);
    setError('');
    const err = await onRespond(req);
    setBusy(false);
    if (err) setError(err);
  };
  return { busy, error, respond };
}

function Sheet(props: {
  title: string;
  sub: string;
  error: string;
  children: ReactNode;
  actions: ReactNode;
}) {
  const c = usePalette();
  return (
    <View
      style={[
        styles.sheet,
        { backgroundColor: c.surface, borderColor: c.separator },
      ]}
    >
      <View style={styles.head}>
        <View
          style={[styles.dot, { backgroundColor: colors.status.awaiting }]}
        />
        <View style={styles.headText}>
          <Text style={[styles.title, { color: c.text }]}>{props.title}</Text>
          <Text style={[styles.sub, { color: c.textTertiary }]}>
            {props.sub}
          </Text>
        </View>
      </View>
      <ScrollView
        style={styles.scroll}
        contentContainerStyle={styles.body}
        keyboardShouldPersistTaps="handled"
      >
        {props.children}
      </ScrollView>
      {props.error !== '' && (
        <Text
          accessibilityRole="alert"
          style={[styles.err, { color: colors.status.error }]}
        >
          {props.error}
        </Text>
      )}
      {props.actions}
    </View>
  );
}

function Button(props: {
  label: string;
  primary?: boolean;
  disabled: boolean;
  onPress(): void;
}) {
  const c = usePalette();
  return (
    <Pressable
      accessibilityRole="button"
      disabled={props.disabled}
      onPress={props.onPress}
      style={[
        styles.btn,
        {
          backgroundColor: props.primary ? c.cta : c.fill,
          opacity: props.disabled ? 0.5 : 1,
        },
      ]}
    >
      <Text
        style={[styles.btnText, { color: props.primary ? c.ctaText : c.text }]}
      >
        {props.label}
      </Text>
    </Pressable>
  );
}

const waitText = (online: boolean, what: string, more: number) =>
  online
    ? `任务暂停中，等你${what}${more > 0 ? `（还有 ${more} 个）` : ''}`
    : '设备离线，重新上线后才能处理';

function QuestionBlock(props: {
  q: Question;
  choice: Choice;
  onChange(c: Choice): void;
}) {
  const c = usePalette();
  const { q, choice } = props;
  const role = q.multiSelect ? 'checkbox' : 'radio';
  const option = (
    label: string,
    description: string,
    on: boolean,
    onPress: () => void,
  ) => (
    <Pressable
      key={label}
      accessibilityRole={role}
      accessibilityState={{ checked: on }}
      accessibilityLabel={label}
      onPress={onPress}
      style={[
        styles.opt,
        {
          borderColor: on ? c.cta : c.separator,
          backgroundColor: on ? c.fill : c.surface,
        },
      ]}
    >
      <Text style={[styles.mark, { color: on ? c.text : c.textTertiary }]}>
        {q.multiSelect ? (on ? '☑' : '☐') : on ? '◉' : '○'}
      </Text>
      <View style={styles.optText}>
        <Text style={[styles.optLabel, { color: c.text }]}>{label}</Text>
        {description !== '' && (
          <Text style={[styles.sub, { color: c.textTertiary }]}>
            {description}
          </Text>
        )}
      </View>
    </Pressable>
  );
  return (
    <View accessibilityLabel={q.question} style={styles.q}>
      <Text style={[styles.qText, { color: c.text }]}>
        {q.header ? (
          <Text style={{ color: c.textTertiary }}>{q.header} · </Text>
        ) : null}
        {q.question}
        {q.multiSelect ? (
          <Text style={{ color: c.textTertiary }}>（可多选）</Text>
        ) : null}
      </Text>
      {q.options.map((o) =>
        option(o.label, o.description, choice.picked.includes(o.label), () =>
          props.onChange(pickOption(q, choice, o.label)),
        ),
      )}
      {option('其他', '自己写一句', choice.other, () =>
        props.onChange(pickOther(q, choice)),
      )}
      {choice.other && (
        <TextInput
          accessibilityLabel={`其他：${q.question}`}
          autoFocus
          placeholder="写下你的回答"
          placeholderTextColor={c.textTertiary}
          value={choice.otherText}
          onChangeText={(t) => props.onChange(setOtherText(choice, t))}
          style={[styles.input, { color: c.text, borderColor: c.separator }]}
        />
      )}
    </View>
  );
}

// AskCard is where the user answers Claude's AskUserQuestion; every question must be answered to submit.
export function AskCard(props: CardProps) {
  const c = usePalette();
  const qs = useMemo(() => questionsOf(props.input), [props.input]);
  const [choices, setChoices] = useState<Choice[]>(() =>
    qs.map(() => emptyChoice),
  );
  const [note, setNote] = useState('');
  const { busy, error, respond } = useRespond(props.onRespond);
  const answers = buildAnswers(qs, choices);
  const disabled = busy || !props.online;
  return (
    <Sheet
      title="Claude 有问题想问你"
      sub={waitText(props.online, '回答', props.more)}
      error={error}
      actions={
        <>
          <Button
            label="提交回答"
            primary
            disabled={disabled || !answers}
            onPress={() =>
              answers && void respond({ decision: 'allow', answers })
            }
          />
          <View style={styles.row}>
            <TextInput
              accessibilityLabel="跳过时的补充说明"
              value={note}
              onChangeText={setNote}
              editable={!disabled}
              placeholder="跳过时可以补充说明…"
              placeholderTextColor={c.textTertiary}
              style={[
                styles.input,
                styles.grow,
                { color: c.text, borderColor: c.separator },
              ]}
            />
            <Button
              label="跳过"
              disabled={disabled}
              onPress={() =>
                void respond({
                  decision: 'deny',
                  message: note.trim()
                    ? `${skipMessage}用户补充：${note.trim()}`
                    : skipMessage,
                })
              }
            />
          </View>
        </>
      }
    >
      {qs.map((q, i) => (
        <QuestionBlock
          key={q.question}
          q={q}
          choice={choices[i] ?? emptyChoice}
          onChange={(ch) =>
            setChoices((cs) => cs.map((x, j) => (j === i ? ch : x)))
          }
        />
      ))}
    </Sheet>
  );
}

// PlanCard asks the user to approve the plan Claude wrote, or to send it back with what to change.
export function PlanCard(props: CardProps) {
  const c = usePalette();
  const [note, setNote] = useState('');
  const { busy, error, respond } = useRespond(props.onRespond);
  const disabled = busy || !props.online;
  return (
    <Sheet
      title="计划已写好，等你确认"
      sub={
        props.online
          ? `批准后开始动手${props.more > 0 ? `（还有 ${props.more} 个）` : ''}`
          : waitText(false, '', 0)
      }
      error={error}
      actions={
        <>
          <Button
            label="批准并开始"
            primary
            disabled={disabled}
            onPress={() => void respond({ decision: 'allow' })}
          />
          <View style={styles.row}>
            <TextInput
              accessibilityLabel="修改意见"
              value={note}
              onChangeText={setNote}
              editable={!disabled}
              placeholder="想怎么改计划…"
              placeholderTextColor={c.textTertiary}
              style={[
                styles.input,
                styles.grow,
                { color: c.text, borderColor: c.separator },
              ]}
            />
            <Button
              label="继续完善"
              disabled={disabled}
              onPress={() =>
                void respond({
                  decision: 'deny',
                  message: note.trim() || reviseMessage,
                })
              }
            />
          </View>
        </>
      }
    >
      <View accessibilityLabel="计划">
        <Markdown text={planOf(props.input) || '（计划是空的）'} />
      </View>
    </Sheet>
  );
}

const styles = StyleSheet.create({
  sheet: {
    borderTopLeftRadius: radius.container * 2,
    borderTopRightRadius: radius.container * 2,
    borderWidth: StyleSheet.hairlineWidth,
    padding: space.lg,
    gap: space.sm,
  },
  scroll: { maxHeight: 360, flexGrow: 0 },
  body: { gap: space.lg },
  head: { flexDirection: 'row', gap: space.md, alignItems: 'center' },
  dot: { width: 10, height: 10, borderRadius: radius.pill },
  headText: { flex: 1 },
  title: { fontSize: 17, lineHeight: 22, fontWeight: '600' },
  sub: { fontSize: 13, lineHeight: 18 },
  q: { gap: space.sm },
  qText: { fontSize: 15, lineHeight: 21, fontWeight: '600' },
  opt: {
    flexDirection: 'row',
    gap: space.sm,
    borderWidth: StyleSheet.hairlineWidth,
    borderRadius: radius.control,
    padding: space.md,
  },
  mark: { fontSize: 15, lineHeight: 21 },
  optText: { flex: 1 },
  optLabel: { fontSize: 15, lineHeight: 21 },
  err: { fontSize: 13, lineHeight: 18 },
  row: { flexDirection: 'row', gap: space.sm, alignItems: 'center' },
  grow: { flex: 1 },
  input: {
    height: 44,
    borderWidth: StyleSheet.hairlineWidth,
    borderRadius: radius.control,
    paddingHorizontal: space.md,
    fontSize: 15,
  },
  btn: {
    minHeight: 44,
    borderRadius: radius.container,
    alignItems: 'center',
    justifyContent: 'center',
    paddingHorizontal: space.lg,
  },
  btnText: { fontSize: 15, lineHeight: 20, fontWeight: '600' },
});
