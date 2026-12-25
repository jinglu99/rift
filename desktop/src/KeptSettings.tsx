import { useEffect, useState } from 'react';
import type { LocalSettings } from '../../shared/types';
import { ConfirmDialog } from './ConfirmDialog';
import { Icon } from './Icon';
import { keptText, nothingKept } from './localuse';
import { PageHead } from './PageHead';

const whatAdding =
  '加入后，供应商仍然只有这台电脑能用，密钥也留在这里。要给其他设备用，在「模型供应商」里改「谁能用」。';

function Err({ text }: { text: string }) {
  return text ? (
    <div className="form-err" role="alert">
      {text}
    </div>
  ) : null;
}

// useImport adds what this computer keeps to the account; a failed try can be made again.
function useImport(onAdded: () => void) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const add = async () => {
    setBusy(true);
    setError('');
    const r = await window.rift.importLocalSettings();
    setBusy(false);
    if (r.ok) onAdded();
    else setError(r.error);
  };
  return { busy, error, add };
}

// KeptDialog asks once after a login whether what was set up without an account goes into it.
export function KeptDialog(props: {
  kept: LocalSettings;
  onDone: (added: boolean) => void;
}) {
  const { busy, error, add } = useImport(() => props.onDone(true));
  return (
    <ConfirmDialog
      title="把这台电脑上的设置加入账号？"
      body={`登录前在这台电脑上添加了${keptText(props.kept)}。${whatAdding}先不加的话，之后可以在“设置 › 模型供应商”里加。`}
      confirmLabel={busy ? '正在加入…' : '加入账号'}
      cancelLabel="先不加"
      disabled={busy}
      onConfirm={() => void add()}
      onCancel={() => !busy && props.onDone(false)}
    >
      <Err text={error} />
    </ConfirmDialog>
  );
}

// KeptNote offers the same later on, for as long as something is left.
export function KeptNote({ onAdded }: { onAdded: () => void }) {
  const [kept, setKept] = useState<LocalSettings | null>(null);
  const { busy, error, add } = useImport(() => {
    setKept(null);
    onAdded();
  });
  useEffect(() => {
    void window.rift.localSettings().then((r) => r.ok && setKept(r.data));
  }, []);
  if (!kept || nothingKept(kept)) return null;
  return (
    <div className="grp" role="group" aria-label="没有加入账号的设置">
      <div className="gr stack">
        <div>这台电脑上还有没加入账号的{keptText(kept)}</div>
        <div className="meta">{whatAdding}</div>
        <div>
          <button
            className="btn secondary"
            disabled={busy}
            onClick={() => void add()}
          >
            {busy ? '正在加入…' : '加入账号'}
          </button>
        </div>
        <Err text={error} />
      </div>
    </div>
  );
}

// SignInSection takes the place of the account's page while nobody is logged in.
export function SignInSection({ onLogin }: { onLogin: () => void }) {
  return (
    <section aria-label="账号">
      <div className="grp">
        <div className="gr stack">
          <div>还没有登录，Rift 只在这台电脑上使用</div>
          <div className="meta">
            登录后，可以在手机和其他电脑上使用这台电脑，也可以分享给别人。这台电脑上的任务和项目会保留。
          </div>
          <div>
            <button className="btn primary" onClick={onLogin}>
              登录
            </button>
          </div>
        </div>
      </div>
    </section>
  );
}

// EnvVarsSignIn takes the place of the variables' page while nobody is logged in.
export function EnvVarsSignIn({ onLogin }: { onLogin: () => void }) {
  return (
    <section aria-label="环境变量">
      <PageHead title="环境变量" />
      <div className="grp ev-empty">
        <Icon name="key" size={26} />
        <b>登录后可用</b>
        <span>
          环境变量要登录账号才能使用。值只保存在你选的设备上，不经过服务端。
        </span>
        <button className="btn primary" onClick={onLogin}>
          登录
        </button>
      </div>
    </section>
  );
}
