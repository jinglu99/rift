import type { Letter } from '@shared/bosspage';
import { asksForEnvVar } from '@shared/envvars';
import { baseName } from '@shared/format';
import { agreeText, inMarkdown, isHubTool } from '@shared/hub';
import {
  editDiff,
  permissionTitle,
  requestDetail,
  riftApiTool,
} from '@shared/state';
import type { Event } from '@shared/types';
import { useState } from 'react';
import { ScrollView, StyleSheet, Text, View } from 'react-native';

import { Button } from '@/components/button';
import {
  Dock,
  DockError,
  DockHead,
  dockStyles,
  type Respond,
  Say,
  useRespond,
  waitNote,
} from '@/components/dock';
import { EnvAsked, EnvOnCard } from '@/components/env-on-card';
import { NewProjectPlan } from '@/components/new-project-plan';
import { SheetSwitch } from '@/components/sheet';
import { TextButton } from '@/components/text-button';
import { Markdown } from '@/markdown/markdown';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

const MAX_DIFF = 20;

type Props = {
  // Names the request among all there are.
  id: string;
  request: Event;
  // How many more requests wait after this one.
  more: number;
  workdir: string;
  online: boolean;
  onRespond: Respond;
  // Where what one boss writes to another gets to, and how to have it sent without a question from now on.
  letter?: Letter;
  onFree?(l: Letter): Promise<string | null>;
};

// ApprovalCard asks whether the agent may do what it wants to do next.
export function ApprovalCard(props: Props) {
  const c = usePalette();
  const { request } = props;
  const [saying, setSaying] = useState(false);
  const [free, setFree] = useState(false);
  const [failed, setFailed] = useState('');
  const { letter, onFree } = props;
  const { busy, error, respond } = useRespond(props.onRespond);
  const tool = request.tool ?? '';
  const diff = editDiff(tool, request.input ?? {});
  const prefix = request.suggested_prefix;
  const readDir = request.suggested_read_dir;
  const disabled = busy || !props.online;
  // Its value is typed in on a computer, so there is nothing to approve here.
  const asked = asksForEnvVar(request);

  const agree = async () => {
    if (free && letter && onFree) {
      const e = await onFree(letter);
      if (e) return setFailed(e);
    }
    await respond({ decision: 'allow' });
  };

  return (
    <Dock>
      <DockHead
        title={
          readDir
            ? '想读取项目以外的文件'
            : permissionTitle(tool, request.input)
        }
        note={waitNote(props.online, props.more)}
      />
      <ScrollView
        style={dockStyles.scroll}
        contentContainerStyle={styles.body}
        keyboardShouldPersistTaps="handled"
      >
        {asked ? (
          <EnvAsked ev={request} />
        ) : (
          <>
            {request.new_project ? (
              <NewProjectPlan plan={request.new_project} />
            ) : inMarkdown(tool) ? (
              <Markdown text={requestDetail(request, props.workdir)} />
            ) : (
              <Text
                selectable
                style={[
                  isHubTool(tool) ? styles.said : styles.code,
                  { backgroundColor: c.bg, color: c.text },
                ]}
              >
                {requestDetail(request, props.workdir)}
              </Text>
            )}
            {!!request.limit_of && !!request.text && (
              <Text style={[styles.said, { color: c.textAttention }]}>
                {request.text}
              </Text>
            )}
            {letter && (
              <>
                <Text
                  style={[
                    styles.said,
                    { color: letter.warn ? c.textAttention : c.textSecondary },
                  ]}
                >
                  {letter.note}
                </Text>
                <SheetSwitch
                  label={`以后${letter.from.ways.name}找${letter.to.ways.name}都不用问我`}
                  on={free}
                  onChange={setFree}
                />
              </>
            )}
            <EnvOnCard ev={request} />
          </>
        )}
        {diff && (
          <View style={[styles.diff, { borderColor: c.separator }]}>
            {diff.slice(0, MAX_DIFF).map((l, i) => (
              <Text
                key={i}
                style={[
                  styles.mono,
                  {
                    color: c.text,
                    backgroundColor: l.sign === '+' ? c.diffAdd : c.diffDel,
                  },
                ]}
              >
                {l.sign === '-' ? '−' : '+'} {l.text}
              </Text>
            ))}
            {diff.length > MAX_DIFF && (
              <Text style={[styles.mono, { color: c.textTertiary }]}>
                还有 {diff.length - MAX_DIFF} 行
              </Text>
            )}
          </View>
        )}
      </ScrollView>
      <DockError>{error || failed}</DockError>
      {saying ? (
        <Say
          keep={`deny:${props.id}`}
          label="拒绝理由"
          placeholder="为什么不行，或者该怎么做"
          send="拒绝并告诉它"
          disabled={disabled}
          onSend={(message) => respond({ decision: 'deny', message })}
          onCancel={() => setSaying(false)}
        />
      ) : (
        <>
          <View style={dockStyles.pair}>
            <Button
              label="拒绝"
              disabled={disabled}
              onPress={() => void respond({ decision: 'deny' })}
              style={asked ? dockStyles.more : dockStyles.less}
            />
            {!asked && (
              <Button
                label={agreeText(tool)}
                primary
                disabled={disabled}
                onPress={() => void agree()}
                style={dockStyles.more}
              />
            )}
          </View>
          <View style={dockStyles.small}>
            {prefix ? (
              <TextButton
                label={`本任务总是允许 ${prefix}`}
                quiet
                disabled={disabled}
                onPress={() =>
                  void respond({ decision: 'allow', always_prefix: prefix })
                }
              />
            ) : readDir ? (
              <TextButton
                label={`以后都允许读 ${baseName(readDir)}`}
                quiet
                disabled={disabled}
                onPress={() =>
                  void respond({ decision: 'allow', always_read_dir: readDir })
                }
              />
            ) : tool === riftApiTool ? (
              <TextButton
                label="这个任务以后都允许"
                quiet
                disabled={disabled}
                onPress={() =>
                  void respond({ decision: 'allow', always_rift_api: true })
                }
              />
            ) : (
              <View />
            )}
            <TextButton
              label="拒绝并说明"
              quiet
              disabled={disabled}
              onPress={() => setSaying(true)}
            />
          </View>
        </>
      )}
    </Dock>
  );
}

const styles = StyleSheet.create({
  body: { gap: space.sm },
  said: {
    fontSize: 15,
    lineHeight: 23,
    padding: space.md,
    borderRadius: radius.control,
    overflow: 'hidden',
  },
  code: {
    fontFamily: 'monospace',
    fontSize: 13,
    lineHeight: 20,
    paddingVertical: 10,
    paddingHorizontal: space.md,
    borderRadius: radius.control,
    overflow: 'hidden',
  },
  diff: {
    borderWidth: StyleSheet.hairlineWidth,
    borderRadius: radius.control,
    overflow: 'hidden',
  },
  mono: {
    fontFamily: 'monospace',
    fontSize: 12,
    lineHeight: 20,
    paddingHorizontal: space.md,
  },
});
