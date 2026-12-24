import { useEffect, useState } from 'react';
import {
  actionLabel,
  busyText,
  cutOffTitle,
  updateAction,
  updateText,
} from '../../shared/update';
import { ConfirmDialog } from './ConfirmDialog';
import type { AppUpdate } from './updater';

const PAGE = 'https://github.com/jinglu99/rift/releases/latest';

// useAppUpdate is a newer version of this app: off on the web and wherever the app cannot be replaced at all.
function useAppUpdate() {
  const [status, setStatus] = useState<AppUpdate>({ state: 'off' });
  const [asking, setAsking] = useState('');
  const [error, setError] = useState('');
  useEffect(() => {
    let live = true;
    void window.rift.appUpdate().then((s) => live && setStatus(s));
    const off = window.rift.onAppUpdate(setStatus);
    return () => {
      live = false;
      off();
    };
  }, []);
  const install = async (force: boolean) => {
    setAsking('');
    setError('');
    const r = await window.rift.installAppUpdate(force);
    if (r.busy) setAsking(busyText(r.busy));
    else if (r.error) setError(r.error);
  };
  return {
    status,
    error,
    install: () => void install(false),
    check: () => {
      setError('');
      void window.rift.checkAppUpdate().then(setStatus);
    },
    page: () => void window.rift.openExternal(PAGE),
    dialog: asking && (
      <ConfirmDialog
        title={cutOffTitle}
        body={`${asking}。`}
        confirmLabel="仍然更新"
        onConfirm={() => void install(true)}
        onCancel={() => setAsking('')}
      />
    ),
  };
}

const restart = '重启更新';

export function UpdateBannerView(props: {
  status: AppUpdate;
  // What came of pressing the button, if it did not work.
  error: string;
  onInstall: () => void;
  onCheck: () => void;
  onPage: () => void;
}) {
  const { status, error } = props;
  const { state, latest, manual } = status;
  // Trouble the user has no part in is only told in the settings.
  if (state !== 'ready' && state !== 'installing' && !manual && !error)
    return null;
  const [text, label, act] = manual
    ? [`有新版本 ${latest}`, '打开下载页', props.onPage]
    : state === 'installing'
      ? [`正在更新到 ${latest}`, '', undefined]
      : state === 'ready'
        ? [`新版本 ${latest} 已准备好`, restart, props.onInstall]
        : ['', '重试', props.onCheck];
  const why = manual ? status.error : error;
  return (
    <div className="up-note" role="status">
      <span className="up-t">
        {text}
        {why && <span className={manual ? 'up-w' : 'up-e'}>{why}</span>}
      </span>
      {label && (
        <button type="button" className="btn primary sm" onClick={act}>
          {label}
        </button>
      )}
    </div>
  );
}

// UpdateBanner tells of a new version once there is something for the user to do about it.
export function UpdateBanner() {
  const u = useAppUpdate();
  return (
    <>
      <UpdateBannerView
        status={u.status}
        error={u.error}
        onInstall={u.install}
        onCheck={u.check}
        onPage={u.page}
      />
      {u.dialog}
    </>
  );
}

export function AppVersionView(props: {
  name: string;
  version: string;
  status: AppUpdate;
  error: string;
  onInstall: () => void;
  onCheck: () => void;
  onPage: () => void;
}) {
  const { status } = props;
  const act = updateAction(status);
  return (
    <>
      <div className="gr">
        {props.name}
        <span className="v">
          {props.version && updateText(props.version, status)}
        </span>
        {act && (
          <button
            type="button"
            className="btn secondary sm"
            onClick={
              status.manual
                ? props.onPage
                : act === 'install'
                  ? props.onInstall
                  : props.onCheck
            }
          >
            {status.manual
              ? '打开下载页'
              : act === 'install'
                ? restart
                : actionLabel[act]}
          </button>
        )}
      </div>
      {props.error && (
        <div className="gr form-err" role="alert">
          {props.error}
        </div>
      )}
    </>
  );
}

// AppVersion is this app's version and what can be done about it.
export function AppVersion(props: { name: string; version: string }) {
  const u = useAppUpdate();
  return (
    <>
      <AppVersionView
        {...props}
        status={u.status}
        error={u.error}
        onInstall={u.install}
        onCheck={u.check}
        onPage={u.page}
      />
      {u.dialog}
    </>
  );
}
