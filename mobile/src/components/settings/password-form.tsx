import { checkNewPassword } from '@shared/account';
import { routes } from '@shared/routes';
import { useState } from 'react';

import { Button } from '@/components/button';
import { Field, Problem } from '@/components/setting-page';
import { useAsk } from '@/rift/use-ask';

// PasswordForm changes the password. What is typed stays in this form.
export function PasswordForm({ onDone }: { onDone(): void }) {
  const ask = useAsk();
  const [old, setOld] = useState('');
  const [next, setNext] = useState('');
  const [again, setAgain] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const save = async () => {
    const bad = !old ? '请填写现在的密码' : checkNewPassword(next, again);
    if (bad) return setError(bad);
    setBusy(true);
    setError('');
    const r = await ask(
      routes.server('PUT', 'password', {
        old_password: old,
        new_password: next,
      })!,
    );
    setBusy(false);
    setOld('');
    setNext('');
    setAgain('');
    if (r.ok) onDone();
    else setError(r.error);
  };
  return (
    <>
      <Field
        label="现在的密码"
        secureTextEntry
        autoComplete="current-password"
        value={old}
        onChangeText={setOld}
      />
      <Field
        label="新密码"
        help="至少 8 位"
        secureTextEntry
        autoComplete="new-password"
        value={next}
        onChangeText={setNext}
      />
      <Field
        label="再输一次新密码"
        secureTextEntry
        autoComplete="new-password"
        value={again}
        onChangeText={setAgain}
      />
      <Problem>{error}</Problem>
      <Button
        label="保存新密码"
        primary
        busy={busy}
        onPress={() => void save()}
        style={{ marginTop: 14 }}
      />
    </>
  );
}
