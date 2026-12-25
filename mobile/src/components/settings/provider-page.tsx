import {
  addModel,
  allChecked,
  checkProviderForm,
  filterRows,
  formOf,
  keyHeaderChoices,
  keyHeaderHelp,
  keyHeaderLabel,
  keyless,
  latencyText,
  maxProviderModels,
  modelRows,
  pickFetched,
  probeReady,
  probeRequest,
  probesHere,
  type ProviderForm,
  providerKindLabel,
  providerRequest,
  type SavedProvider,
  splitMessage,
  toggleAll,
  toggleModel,
} from '@shared/providers';
import { routes } from '@shared/routes';
import type {
  ProviderModelsResponse,
  ProviderTestResult,
  ProviderView,
} from '@shared/types';
import { useCallback, useEffect, useRef, useState } from 'react';
import { StyleSheet, View } from 'react-native';

import { Button } from '@/components/button';
import {
  Entry,
  Fact,
  Field,
  Group,
  Note,
  Problem,
  SettingPage,
} from '@/components/setting-page';
import { Confirm } from '@/components/settings/confirm';
import { Pick } from '@/components/settings/pick';
import { useDeviceNamer } from '@/components/settings/providers-page';
import { useProviderView } from '@/components/settings/use-provider-view';
import { Choice } from '@/components/sheet';
import { TextButton } from '@/components/text-button';
import { toast } from '@/components/toast';
import { goBack } from '@/layout/go';
import { useAsk } from '@/rift/use-ask';
import { space } from '@/theme/tokens';

// ProviderPage changes a provider that is there already; its key is neither shown nor typed on the phone (decision 0110).
export function ProviderPage({ id }: { id: string }) {
  const all = useProviderView();
  const v = all.list?.find((x) => x.provider.id === id);
  if (v && all.through) return <Editor key={id} v={v} through={all.through} />;
  return (
    <SettingPage title="编辑供应商" below>
      <Problem>{all.error}</Problem>
      {!all.error && (
        <Note>
          {all.offline
            ? '你的设备都不在线，现在不能修改。'
            : all.list
              ? '找不到这个模型供应商，它可能已经被删除。'
              : '正在读取…'}
        </Note>
      )}
    </SettingPage>
  );
}

type Fetched =
  | { state: 'idle' | 'busy' | 'unsupported' }
  | { state: 'error'; message: string }
  | { state: 'done'; list: ProviderModelsResponse };

function Editor(props: { v: ProviderView; through: string }) {
  const { v, through } = props;
  const { provider: p } = v;
  const ask = useAsk();
  const name = useDeviceNamer();
  const [f, setF] = useState<ProviderForm>(() => formOf(v));
  const [got, setGot] = useState<Fetched>({ state: 'idle' });
  const [capped, setCapped] = useState(false);
  const [filter, setFilter] = useState('');
  const [typed, setTyped] = useState('');
  const [addError, setAddError] = useState('');
  const [model, setModel] = useState('');
  const [test, setTest] = useState<{ model: string; r: ProviderTestResult }>();
  const [busy, setBusy] = useState<'test' | 'save' | null>(null);
  const [error, setError] = useState('');
  const [deleting, setDeleting] = useState(false);
  const saved: SavedProvider = {
    id: p.id,
    baseUrl: p.base_url,
    hasKey: v.has_key,
  };
  const here = probesHere(v);
  const ready = probeReady(f, saved);
  const canProbe = here && ready === 'ok';
  const set = (part: Partial<ProviderForm>) => setF((x) => ({ ...x, ...part }));

  const latest = useRef({ f, saved });
  latest.current = { f, saved };
  const load = useCallback(
    async (part: Partial<ProviderForm> = {}) => {
      setGot({ state: 'busy' });
      const now = latest.current;
      const r = await ask<ProviderModelsResponse>(
        routes.listProviderModels(
          through,
          keyless(probeRequest({ ...now.f, ...part }, now.saved)),
        ),
      );
      if (!r.ok) return setGot({ state: 'error', message: r.error });
      if (r.data.unsupported) return setGot({ state: 'unsupported' });
      setGot({ state: 'done', list: r.data });
      const picked = pickFetched(latest.current.f.models, r.data.models);
      setCapped(picked.capped);
      setF((x) => ({ ...x, models: picked.models }));
    },
    [ask, through],
  );
  // Once, on opening.
  const opened = useRef(false);
  useEffect(() => {
    if (opened.current) return;
    opened.current = true;
    if (canProbe) void load();
  }, [canProbe, load]);

  const rows = modelRows(
    f.models,
    got.state === 'done'
      ? got.list.models
      : got.state === 'unsupported'
        ? []
        : null,
  );
  const visible = filterRows(rows, filter);
  const chosen = f.models.includes(model) ? model : f.models[0];
  const run = async () => {
    if (!chosen) return;
    setBusy('test');
    const r = await ask<ProviderTestResult>(
      routes.testProvider(through, keyless(probeRequest(f, saved, chosen))),
    );
    setBusy(null);
    setTest({
      model: chosen,
      r: r.ok ? r.data : { ok: false, message: r.error },
    });
  };
  const save = async () => {
    const bad = checkProviderForm(f, false);
    if (bad) return setError(bad);
    setBusy('save');
    setError('');
    const r = await ask(
      routes.updateProvider(
        through,
        p.id,
        keyless(providerRequest(f, p.revision)),
      ),
    );
    setBusy(null);
    if (!r.ok) return setError(r.error);
    toast('已保存');
    goBack();
  };
  const add = () => {
    const r = addModel(f.models, typed);
    setAddError(r.error);
    if (r.error) return;
    set({ models: r.models });
    setTyped('');
  };
  const failed = got.state === 'error' ? splitMessage(got.message) : undefined;
  return (
    <SettingPage
      title={p.name}
      below
      foot={
        <View style={styles.foot}>
          <Problem>{error}</Problem>
          <Button
            label="保存"
            primary
            busy={busy === 'save'}
            onPress={() => void save()}
          />
        </View>
      }
    >
      {!here && (
        <Note>
          {`${f.kind === 'local_model' ? '这个本地模型' : '这个供应商的密钥'}在 ${name(p.home_device_id)} 上，获取模型列表和测试连接请在那台设备上操作；名称和模型在这里也能改。`}
        </Note>
      )}
      <Fact name="类型" value={providerKindLabel[f.kind]} />
      <Field
        label="名称"
        value={f.name}
        maxLength={40}
        onChangeText={(t) => set({ name: t })}
      />
      <Field
        label="服务地址"
        mono
        keyboardType="url"
        value={f.baseUrl}
        bad={ready === 'moved'}
        help={
          ready === 'moved'
            ? '改了服务地址要重新填写密钥，请在电脑上改——已保存的密钥不会发到新地址。'
            : undefined
        }
        onChangeText={(t) => {
          set({ baseUrl: t });
          setTest(undefined);
        }}
      />
      <Fact
        name="密钥"
        value={v.has_key ? '已有，在电脑上才能改' : '没有，请在电脑上填写'}
      />
      <Pick
        label="密钥发送方式"
        note={keyHeaderHelp}
        value={f.keyHeader}
        options={keyHeaderChoices.map((k) => ({
          value: k,
          label: keyHeaderLabel[k],
        }))}
        onPick={(keyHeader) => {
          set({ keyHeader });
          setTest(undefined);
          if (canProbe) void load({ keyHeader });
        }}
      />
      <Group
        title={`模型（已选 ${f.models.length} 个）`}
        note="选中的模型会出现在新建任务的模型选择里。"
      >
        {got.state === 'busy' && <Note>正在获取模型列表…</Note>}
        {got.state === 'unsupported' && (
          <Note>这个服务不提供模型列表，请手动填写。</Note>
        )}
        {failed && (
          <>
            <Problem>{failed.main}</Problem>
            {!!failed.detail && <Note>{failed.detail}</Note>}
          </>
        )}
        {rows.length > 8 && (
          <Field
            label="筛选模型"
            mono
            value={filter}
            placeholder={`在 ${rows.length} 个里找`}
            onChangeText={setFilter}
          />
        )}
        <View style={styles.acts}>
          {visible.length > 0 && (
            <TextButton
              label={allChecked(visible) ? '全不选' : '全选'}
              quiet
              onPress={() => set({ models: toggleAll(f.models, visible) })}
            />
          )}
          {canProbe && (
            <TextButton
              label="重新获取"
              quiet
              disabled={got.state === 'busy'}
              onPress={() => void load()}
            />
          )}
        </View>
        {visible.map((r) => (
          <Choice
            key={r.id}
            label={r.id}
            sub={
              r.manual
                ? '手动添加'
                : r.name && r.name !== r.id
                  ? r.name
                  : undefined
            }
            on={r.checked}
            onPress={() =>
              set({ models: toggleModel(f.models, r.id, !r.checked) })
            }
          />
        ))}
        {capped && (
          <Note>{`最多选 ${maxProviderModels} 个模型，后面的没有选上。`}</Note>
        )}
        {got.state === 'done' && got.list.truncated && (
          <Note>
            {`这个服务的模型太多，只列出了前 ${got.list.models.length} 个。`}
          </Note>
        )}
        <Field
          label="手动添加模型"
          mono
          value={typed}
          placeholder="写模型名"
          bad={!!addError}
          help={addError || undefined}
          onChangeText={(t) => {
            setTyped(t);
            setAddError('');
          }}
          onSubmitEditing={add}
        />
        {!!typed.trim() && <TextButton label="添加" onPress={add} />}
      </Group>
      {here && (
        <Group title="测试连接" note="会发一条很短的消息，消耗少量额度。">
          <Pick
            label="用哪个模型"
            value={chosen ?? ''}
            disabled={!f.models.length}
            options={f.models.map((m) => ({ value: m, label: m }))}
            onPick={setModel}
          />
          <Button
            label="测试"
            busy={busy === 'test'}
            disabled={!canProbe || !chosen}
            onPress={() => void run()}
            style={{ marginTop: 14 }}
          />
          {test &&
            (test.r.ok ? (
              <Note>
                {`可用，${test.model} 回复用时 ${latencyText(test.r.latency_ms ?? 0)}`}
              </Note>
            ) : (
              <>
                <Problem>{splitMessage(test.r.message ?? '').main}</Problem>
                {!!splitMessage(test.r.message ?? '').detail && (
                  <Note>{splitMessage(test.r.message ?? '').detail}</Note>
                )}
              </>
            ))}
        </Group>
      )}
      <Group>
        <Entry label="删除供应商" danger onPress={() => setDeleting(true)} />
      </Group>
      {deleting && (
        <Confirm
          title={`删除「${p.name}」？`}
          body="你所有的设备都不能再用它，正在用它的任务会出错。"
          action="删除"
          onYes={async () => {
            const r = await ask(
              routes.deleteProvider(through, p.id, p.revision),
            );
            if (!r.ok) return r.error;
            goBack();
            return null;
          }}
          onClose={() => setDeleting(false)}
        />
      )}
    </SettingPage>
  );
}

const styles = StyleSheet.create({
  acts: { flexDirection: 'row', marginLeft: -space.md },
  foot: {
    width: '100%',
    maxWidth: 640,
    paddingHorizontal: 20,
    paddingVertical: space.sm,
  },
});
