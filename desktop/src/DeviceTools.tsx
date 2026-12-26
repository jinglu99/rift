import { useCallback, useEffect, useState } from 'react';
import {
  toolLines,
  toolsText,
  withoutTool,
  withTool,
} from '../../shared/devicetools';
import type { DeviceSettings, DeviceTool, OwnTool } from '../../shared/types';
import { Icon } from './Icon';

// DeviceTools is what a device has that work may need: what Rift found, and what the user says of it.
export function DeviceTools(props: {
  device: string;
  settings: DeviceSettings | null;
  onSettings: (s: DeviceSettings) => Promise<string>;
}) {
  const { device, settings } = props;
  const [tools, setTools] = useState<DeviceTool[]>();
  const [name, setName] = useState('');
  const [note, setNote] = useState('');
  const [error, setError] = useState('');
  const load = useCallback(
    () =>
      window.rift.capabilities(device).then((r) => {
        if (r.ok) setTools(r.data.tools);
      }),
    [device],
  );
  useEffect(() => void load(), [load]);
  // An older Rift tells nothing of the kind.
  if (!tools) return null;
  const own = settings?.tools ?? [];
  const save = async (list: OwnTool[]) => {
    const why = await props.onSettings({ tools: list });
    setError(why);
    return !why;
  };
  const add = async () => {
    if (!name.trim() || !(await save(withTool(own, { name, note })))) return;
    setName('');
    setNote('');
  };
  return (
    <section className="dblk" aria-label={toolsText.title}>
      <h2>{toolsText.title}</h2>
      <div className="grp">
        {toolLines(tools).map((l) => (
          <div key={l.label} className="gr dtool">
            <span className="dtool-k">{l.label}</span>
            <span className="dtool-v">{l.text}</span>
          </div>
        ))}
        {own.map((t) => (
          <div key={t.name} className="gr dtool">
            <span className="dtool-k">你写的</span>
            <span className="dtool-v">
              {t.name}
              {t.note && <small>{t.note}</small>}
            </span>
            <button
              className="hbtn icon"
              aria-label={`去掉“${t.name}”`}
              title="去掉"
              onClick={() => void save(withoutTool(own, t.name))}
            >
              <Icon name="close" />
            </button>
          </div>
        ))}
        <form
          className="gr"
          aria-label="加一个工具"
          onSubmit={(e) => {
            e.preventDefault();
            void add();
          }}
        >
          <input
            className="inp"
            aria-label="工具的名字"
            placeholder={toolsText.name}
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
          <input
            className="inp"
            aria-label="工具的说明"
            placeholder={toolsText.note}
            value={note}
            onChange={(e) => setNote(e.target.value)}
          />
          <button
            type="submit"
            className="btn secondary"
            disabled={!name.trim() || !settings}
          >
            加上
          </button>
        </form>
        {error && (
          <div className="gr form-err" role="alert">
            {error}
          </div>
        )}
      </div>
      <p className="dblk-hint">{toolsText.hint}</p>
    </section>
  );
}
