import { categoryDesc } from '@shared/settingsnav';
import { Linking } from 'react-native';

import {
  Entry,
  Fact,
  Group,
  Note,
  SettingPage,
} from '@/components/setting-page';
import { appVersion } from '@/components/settings-list';
import { toast } from '@/components/toast';
import { useAccount } from '@/rift/session';

const REPO = 'https://github.com/jinglu99/rift';

const open = (url: string) =>
  void Linking.openURL(url).catch(() => toast('没能打开浏览器'));

export function AboutPage() {
  const account = useAccount();
  return (
    <SettingPage title="关于">
      <Note>{categoryDesc('about', 'phone')}</Note>
      <Group>
        <Fact name="手机端版本" value={appVersion} />
        <Fact name="服务端" value={account?.server_url ?? '—'} />
      </Group>
      <Group title="帮助" note="会用手机的浏览器打开。">
        <Entry label="使用说明" onPress={() => open(REPO)} />
        <Entry label="反馈问题" onPress={() => open(`${REPO}/issues`)} />
      </Group>
    </SettingPage>
  );
}
