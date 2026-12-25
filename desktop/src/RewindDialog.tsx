import { useEffect, useState } from 'react';
import type { RewindOptions } from '../../shared/types';
import { ConfirmDialog } from './ConfirmDialog';

export type RewindKind = 'both' | 'conversation' | 'code';

const shownFiles = 8;

// useRewindOptions asks the device what going back to before the message at seq can take back.
export function useRewindOptions(device: string, taskId: string, seq: number) {
  const [opts, setOpts] = useState<RewindOptions | null>(null);
  const [error, setError] = useState('');
  useEffect(() => {
    let live = true;
    void window.rift.rewindOptions(device, taskId, seq).then((r) => {
      if (!live) return;
      if (!r.ok) return setError(r.error);
      setOpts(r.data);
    });
    return () => {
      live = false;
    };
  }, [device, taskId, seq]);
  return { opts, error };
}

// RewindFiles lists the files going back would restore.
export function RewindFiles({ opts }: { opts: RewindOptions }) {
  const files = opts.files ?? [];
  return (
    <div className="rewind-files">
      <div className="fork-opt-s">
        会恢复 {files.length} 个文件
        {!!(opts.insertions || opts.deletions) && (
          <>
            {'（'}
            <span className="add">+{opts.insertions ?? 0}</span>{' '}
            <span className="del">−{opts.deletions ?? 0}</span>
            {'）'}
          </>
        )}
      </div>
      <ul aria-label="会恢复的文件">
        {files.slice(0, shownFiles).map((f) => (
          <li key={f} className="mono">
            {f}
          </li>
        ))}
        {files.length > shownFiles && (
          <li>等 {files.length - shownFiles} 个文件</li>
        )}
      </ul>
      <div className="fork-opt-s">
        只能恢复 Claude
        用编辑、写文件工具改过的文件；它在终端里跑命令改出的东西恢复不了。
      </div>
    </div>
  );
}

// Asks what going back to a message takes back: the conversation, the files Claude changed since, or both.
export function RewindDialog(props: {
  device: string;
  taskId: string;
  seq: number;
  busy: boolean;
  error: string;
  onConfirm: (kind: RewindKind) => void;
  onCancel: () => void;
}) {
  const { opts, error: optsErr } = useRewindOptions(
    props.device,
    props.taskId,
    props.seq,
  );
  const [kind, setKind] = useState<RewindKind | null>(null);

  const files = opts?.files ?? [];
  const codeWhy = !opts
    ? ''
    : !opts.code_ok
      ? (opts.code_reason ?? '不能恢复文件')
      : files.length === 0
        ? '这条消息之后 Claude 没有改过文件'
        : '';
  const convWhy = !opts
    ? ''
    : opts.conversation_ok
      ? ''
      : (opts.conversation_reason ?? '不能回退对话');
  const why: Record<RewindKind, string> = {
    both: convWhy || codeWhy,
    conversation: convWhy,
    code: codeWhy,
  };
  const usable = (k: RewindKind) => !!opts && !why[k];
  const choice =
    kind && usable(kind)
      ? kind
      : (['both', 'conversation', 'code'] as const).find(usable);
  const options: { k: RewindKind; title: string; sub: string }[] = [
    {
      k: 'both',
      title: '对话和代码',
      sub: '对话回到这条消息之前，Claude 改过的文件也恢复到那时',
    },
    {
      k: 'conversation',
      title: '只回退对话',
      sub: '文件保持现在的样子',
    },
    {
      k: 'code',
      title: '只回退代码',
      sub: '对话不动，只把文件恢复到这条消息发出之前',
    },
  ];
  return (
    <ConfirmDialog
      title="回退到这条消息之前？"
      body="回退对话后，这条消息会放回输入框，Claude 不再记得之后的内容；回退掉的几轮仍保留在记录里，可以展开查看。"
      confirmLabel={props.busy ? '正在回退…' : '回退'}
      disabled={props.busy || !choice}
      onConfirm={() => choice && props.onConfirm(choice)}
      onCancel={props.onCancel}
    >
      {optsErr ? (
        <div className="err-line rewind-gap" role="alert">
          没能检查：{optsErr}
        </div>
      ) : !opts ? (
        <div className="fork-opt-s rewind-gap">正在检查 Claude 改过的文件…</div>
      ) : (
        <div className="fork-where" role="radiogroup" aria-label="回退什么">
          {options.map((o) => (
            <label key={o.k} className={`fork-opt${usable(o.k) ? '' : ' off'}`}>
              <input
                type="radio"
                name="rewind-kind"
                checked={choice === o.k}
                disabled={!usable(o.k)}
                onChange={() => setKind(o.k)}
              />
              <span>
                <span className="fork-opt-t">{o.title}</span>
                <span className="fork-opt-s">{why[o.k] || o.sub}</span>
              </span>
            </label>
          ))}
        </div>
      )}
      {opts && files.length > 0 && <RewindFiles opts={opts} />}
      {props.error && (
        <div className="err-line rewind-gap" role="alert">
          {props.error}
        </div>
      )}
    </ConfirmDialog>
  );
}
