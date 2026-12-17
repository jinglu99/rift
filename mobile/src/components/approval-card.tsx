import { agentName, baseName } from '@shared/format';
import {
  editDiff,
  permissionTitle,
  requestDetail,
  requestField,
} from '@shared/state';
import type {
  AgentKind,
  Event,
  PermissionDecisionRequest,
} from '@shared/types';
import { useState } from 'react';
import {
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  View,
} from 'react-native';

import { colors, radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

const MAX_DIFF = 20;

type Props = {
  request: Event;
  agent: AgentKind;
  deviceName: string;
  workdir: string;
  // Name of the project the directory belongs to; the directory name when it is not one.
  project: string;
  online: boolean;
  // Resolves with a message to show (an error, or how someone else settled it), or null on success.
  onRespond(req: PermissionDecisionRequest): Promise<string | null>;
};

export function ApprovalCard({
  request,
  agent,
  deviceName,
  workdir,
  project,
  online,
  onRespond,
}: Props) {
  const c = usePalette();
  const [reason, setReason] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const tool = request.tool ?? '';
  const diff = editDiff(tool, request.input ?? {});
  const prefix = request.suggested_prefix;
  const readDir = request.suggested_read_dir;

  const respond = async (req: PermissionDecisionRequest) => {
    setBusy(true);
    setError('');
    const err = await onRespond(req);
    setBusy(false);
    if (err) setError(err);
  };
  const disabled = busy || !online;

  return (
    <View
      style={[
        styles.sheet,
        { backgroundColor: c.surface, borderColor: c.separator },
      ]}
    >
      <ScrollView style={styles.scroll} contentContainerStyle={styles.body}>
        <View style={styles.head}>
          <View
            style={[styles.dot, { backgroundColor: colors.status.awaiting }]}
          />
          <View style={styles.headText}>
            <Text style={[styles.title, { color: c.text }]}>
              {agentName[agent]}{' '}
              {readDir ? '想读取项目以外的文件' : permissionTitle(tool)}
            </Text>
            <Text style={[styles.sub, { color: c.textTertiary }]}>
              {online
                ? '任务在等你决定，暂停中'
                : '设备离线，重新上线后才能处理'}
            </Text>
          </View>
        </View>
        <Text style={[styles.label, { color: c.textTertiary }]}>
          {requestField(tool)}
        </Text>
        <Text
          selectable
          style={[styles.code, { backgroundColor: c.code, color: c.text }]}
        >
          {requestDetail(request, workdir)}
        </Text>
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
        <View style={styles.kv}>
          <Text style={[styles.k, { color: c.textTertiary }]}>执行设备</Text>
          <Text style={[styles.v, { color: c.text }]}>{deviceName}</Text>
        </View>
        <View style={styles.kv}>
          <Text style={[styles.k, { color: c.textTertiary }]}>项目</Text>
          <View style={styles.vbox}>
            <Text numberOfLines={1} style={[styles.v, { color: c.text }]}>
              {project}
            </Text>
            <Text
              numberOfLines={1}
              ellipsizeMode="head"
              style={[styles.path, { color: c.textTertiary }]}
            >
              {workdir}
            </Text>
          </View>
        </View>
      </ScrollView>
      {error !== '' && (
        <Text
          accessibilityRole="alert"
          style={[styles.err, { color: colors.status.error }]}
        >
          {error}
        </Text>
      )}
      <Pressable
        accessibilityRole="button"
        disabled={disabled}
        onPress={() => respond({ decision: 'allow' })}
        style={[
          styles.btn,
          { backgroundColor: c.cta, opacity: disabled ? 0.5 : 1 },
        ]}
      >
        <Text style={[styles.btnText, { color: c.ctaText }]}>批准这一次</Text>
      </Pressable>
      {prefix && (
        <Pressable
          accessibilityRole="button"
          disabled={disabled}
          onPress={() => respond({ decision: 'allow', always_prefix: prefix })}
          style={[
            styles.btn,
            { backgroundColor: c.fill, opacity: disabled ? 0.5 : 1 },
          ]}
        >
          <Text numberOfLines={1} style={[styles.btnText, { color: c.text }]}>
            本任务内总是允许 {prefix}
          </Text>
        </Pressable>
      )}
      {readDir && (
        <Pressable
          accessibilityRole="button"
          disabled={disabled}
          onPress={() =>
            respond({ decision: 'allow', always_read_dir: readDir })
          }
          style={[
            styles.btn,
            { backgroundColor: c.fill, opacity: disabled ? 0.5 : 1 },
          ]}
        >
          <Text numberOfLines={1} style={[styles.btnText, { color: c.text }]}>
            以后都允许读 {baseName(readDir)}
          </Text>
        </Pressable>
      )}
      <View style={styles.deny}>
        <TextInput
          accessibilityLabel="拒绝理由"
          value={reason}
          onChangeText={setReason}
          editable={!disabled}
          placeholder="拒绝并告诉它原因…"
          placeholderTextColor={c.textTertiary}
          style={[styles.input, { color: c.text, borderColor: c.separator }]}
        />
        <Pressable
          accessibilityRole="button"
          disabled={disabled}
          onPress={() =>
            respond(
              reason.trim()
                ? { decision: 'deny', message: reason.trim() }
                : { decision: 'deny' },
            )
          }
          style={[
            styles.denyBtn,
            { borderColor: c.borderStrong, opacity: disabled ? 0.5 : 1 },
          ]}
        >
          <Text style={[styles.btnText, { color: c.text }]}>拒绝</Text>
        </Pressable>
      </View>
    </View>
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
  scroll: { maxHeight: 320, flexGrow: 0 },
  body: { gap: space.sm },
  head: { flexDirection: 'row', gap: space.md, alignItems: 'center' },
  dot: { width: 10, height: 10, borderRadius: radius.pill },
  headText: { flex: 1 },
  title: { fontSize: 17, lineHeight: 22, fontWeight: '600' },
  sub: { fontSize: 13, lineHeight: 18 },
  label: { fontSize: 12, lineHeight: 16, marginTop: space.xs },
  code: {
    fontFamily: 'monospace',
    fontSize: 13,
    lineHeight: 19,
    padding: space.sm,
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
    paddingHorizontal: space.sm,
  },
  kv: { flexDirection: 'row', justifyContent: 'space-between', gap: space.md },
  k: { fontSize: 13, lineHeight: 20 },
  v: { fontSize: 13, lineHeight: 20, flexShrink: 1, textAlign: 'right' },
  vbox: { flexShrink: 1, alignItems: 'flex-end' },
  path: { fontSize: 12, lineHeight: 16 },
  err: { fontSize: 13, lineHeight: 18 },
  btn: {
    height: 48,
    borderRadius: radius.container,
    alignItems: 'center',
    justifyContent: 'center',
    paddingHorizontal: space.md,
  },
  btnText: { fontSize: 15, lineHeight: 20, fontWeight: '600' },
  deny: { flexDirection: 'row', gap: space.sm, alignItems: 'center' },
  input: {
    flex: 1,
    height: 44,
    borderWidth: StyleSheet.hairlineWidth,
    borderRadius: radius.control,
    paddingHorizontal: space.md,
    fontSize: 15,
  },
  denyBtn: {
    height: 44,
    paddingHorizontal: space.lg,
    borderRadius: radius.control,
    borderWidth: 1,
    alignItems: 'center',
    justifyContent: 'center',
  },
});
