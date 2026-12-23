import {
  answerOf,
  buildAnswers,
  type Choice,
  directMessage,
  emptyChoice,
  pickOption,
  pickOther,
  type Question,
  questionsOf,
  reviseMessage,
  setOtherText,
  skipMessage,
} from '@shared/ask';
import { useMemo } from 'react';
import { Pressable, ScrollView, StyleSheet, Text, View } from 'react-native';

import { Button } from '@/components/button';
import {
  Dock,
  DockError,
  DockHead,
  DockInput,
  dockStyles,
  type Respond,
  Say,
  useRespond,
  waitNote,
} from '@/components/dock';
import { Icon } from '@/components/icon';
import { TextButton } from '@/components/text-button';
import { drop, useKept } from '@/rift/kept';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

type CardProps = {
  // Names the request among all there are.
  id: string;
  input: Record<string, unknown>;
  // How many more requests wait after this one.
  more: number;
  online: boolean;
  onRespond: Respond;
};

function QuestionBlock(props: {
  q: Question;
  choice: Choice;
  onChange(c: Choice): void;
}) {
  const c = usePalette();
  const { q, choice } = props;
  const option = (
    label: string,
    description: string,
    on: boolean,
    onPress: () => void,
  ) => (
    <Pressable
      key={label}
      accessibilityRole={q.multiSelect ? 'checkbox' : 'radio'}
      accessibilityState={{ checked: on }}
      accessibilityLabel={label}
      onPress={onPress}
      style={({ pressed }) => [
        styles.opt,
        {
          backgroundColor: c.bg,
          borderColor: on ? c.text : c.bg,
          opacity: pressed ? 0.7 : 1,
        },
      ]}
    >
      <View
        style={[
          styles.mark,
          q.multiSelect && styles.box,
          on
            ? { backgroundColor: c.cta, borderColor: c.cta }
            : { borderColor: c.borderStrong },
        ]}
      >
        {on && <Icon name="check" size={14} weight={3} color={c.ctaText} />}
      </View>
      <View style={styles.words}>
        <Text style={[styles.label, { color: c.text }]}>{label}</Text>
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
      <Text style={[styles.question, { color: c.text }]}>
        {q.question}
        {q.multiSelect ? (
          <Text style={[styles.sub, { color: c.textTertiary }]}> 可多选</Text>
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
        <DockInput
          accessibilityLabel={`其他：${q.question}`}
          autoFocus
          placeholder="写下你的回答"
          value={choice.otherText}
          onChangeText={(t) => props.onChange(setOtherText(choice, t))}
        />
      )}
    </View>
  );
}

type Answering = { at: number; choices: Choice[]; saying: boolean };

// AskCard is where the user answers Claude's AskUserQuestion, one question at a time.
export function AskCard(props: CardProps) {
  const qs = useMemo(() => questionsOf(props.input), [props.input]);
  const key = `ask:${props.id}`;
  const [{ at, choices, saying }, set] = useKept<Answering>(key, () => ({
    at: 0,
    choices: qs.map(() => emptyChoice),
    saying: false,
  }));
  const { busy, error, respond } = useRespond(props.onRespond);
  const disabled = busy || !props.online;
  const q: Question | undefined = qs[at];
  const choice = choices[at] ?? emptyChoice;
  const last = at >= qs.length - 1;
  const answers = buildAnswers(qs, choices);
  const go = (to: number) => set((s) => ({ ...s, at: to }));
  const say = (on: boolean) => set((s) => ({ ...s, saying: on }));
  const skip = async (note: string) => {
    const done = await respond({
      decision: 'deny',
      message: note ? `${skipMessage}用户补充：${note}` : skipMessage,
    });
    if (done) drop(key);
    return done;
  };
  const submit = async () => {
    if (answers && (await respond({ decision: 'allow', answers }))) drop(key);
  };
  return (
    <Dock>
      <DockHead
        title="有问题想问你"
        note={waitNote(
          props.online,
          props.more,
          qs.length > 1 ? `第 ${at + 1} 题，共 ${qs.length} 题` : undefined,
        )}
      />
      {q && (
        <ScrollView
          key={at}
          style={dockStyles.scroll}
          keyboardShouldPersistTaps="handled"
        >
          <QuestionBlock
            q={q}
            choice={choice}
            onChange={(ch) =>
              set((s) => ({
                ...s,
                choices: s.choices.map((x, i) => (i === at ? ch : x)),
              }))
            }
          />
        </ScrollView>
      )}
      <DockError>{error}</DockError>
      {saying ? (
        <Say
          keep={`skip:${props.id}`}
          label="跳过时的补充说明"
          placeholder="让它自己定时要注意什么"
          send="跳过并告诉它"
          disabled={disabled}
          onSend={skip}
          onCancel={() => say(false)}
        />
      ) : (
        <>
          <View style={dockStyles.pair}>
            <Button
              label={qs.length > 1 ? '全部跳过' : '跳过'}
              disabled={disabled}
              onPress={() => void skip('')}
              style={dockStyles.less}
            />
            {last ? (
              <Button
                label="提交回答"
                primary
                disabled={disabled || !answers}
                onPress={() => void submit()}
                style={dockStyles.more}
              />
            ) : (
              <Button
                label="下一题"
                primary
                disabled={!q || answerOf(q, choice) === undefined}
                onPress={() => go(at + 1)}
                style={dockStyles.more}
              />
            )}
          </View>
          <View style={dockStyles.small}>
            {at > 0 ? (
              <TextButton label="上一题" quiet onPress={() => go(at - 1)} />
            ) : (
              <View />
            )}
            <TextButton
              label="跳过并说明"
              quiet
              disabled={disabled}
              onPress={() => say(true)}
            />
          </View>
        </>
      )}
    </Dock>
  );
}

// EnterPlanCard is where Claude asks to write a plan first (decision 0046).
export function EnterPlanCard(props: Omit<CardProps, 'input'>) {
  const { busy, error, respond } = useRespond(props.onRespond);
  const disabled = busy || !props.online;
  return (
    <Dock>
      <DockHead
        title="想先写个计划"
        note={waitNote(props.online, props.more, '写好后你确认再动手')}
      />
      <DockError>{error}</DockError>
      <View style={dockStyles.pair}>
        <Button
          label="不用，直接做"
          disabled={disabled}
          onPress={() =>
            void respond({ decision: 'deny', message: directMessage })
          }
          style={dockStyles.less}
        />
        <Button
          label="先写计划"
          primary
          disabled={disabled}
          onPress={() => void respond({ decision: 'allow' })}
          style={dockStyles.more}
        />
      </View>
    </Dock>
  );
}

// PlanCard asks the user to approve the plan above it, or to send it back with what to change.
export function PlanCard(props: Omit<CardProps, 'input'>) {
  const key = `plan:${props.id}`;
  const [note, setNote] = useKept(key, () => '');
  const { busy, error, respond } = useRespond(props.onRespond);
  const disabled = busy || !props.online;
  const answer = async (req: Parameters<Respond>[0]) => {
    if (await respond(req)) drop(key);
  };
  return (
    <Dock>
      <DockHead
        title="计划写好了"
        note={waitNote(props.online, props.more, '批准后才会改文件')}
      />
      <DockError>{error}</DockError>
      <Button
        label="批准并开始"
        primary
        disabled={disabled}
        onPress={() => void answer({ decision: 'allow' })}
      />
      <View style={styles.row}>
        <DockInput
          accessibilityLabel="修改意见"
          multiline
          value={note}
          onChangeText={setNote}
          editable={!disabled}
          placeholder="想怎么改，写在这里"
          style={styles.note}
        />
        <TextButton
          label="让它改"
          disabled={disabled}
          onPress={() =>
            void answer({
              decision: 'deny',
              message: note.trim() || reviseMessage,
            })
          }
        />
      </View>
    </Dock>
  );
}

const styles = StyleSheet.create({
  q: { gap: space.sm },
  question: {
    fontSize: 19,
    lineHeight: 27,
    fontWeight: '600',
    paddingBottom: space.xs,
  },
  opt: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    minHeight: 60,
    borderWidth: 2,
    borderRadius: radius.container,
    paddingVertical: space.sm,
    paddingHorizontal: space.md,
  },
  mark: {
    width: 22,
    height: 22,
    borderWidth: 1.5,
    borderRadius: radius.pill,
    alignItems: 'center',
    justifyContent: 'center',
  },
  box: { borderRadius: radius.micro },
  words: { flex: 1 },
  label: { fontSize: 16, lineHeight: 22, fontWeight: '600' },
  sub: { fontSize: 13, lineHeight: 18, fontWeight: '400' },
  row: { flexDirection: 'row', alignItems: 'flex-end' },
  note: {
    flex: 1,
    maxHeight: 120,
    lineHeight: 22,
    paddingVertical: space.md,
  },
});
