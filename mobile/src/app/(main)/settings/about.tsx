import { Fact, SettingPage } from '@/components/setting-page';
import { appVersion } from '@/components/settings-list';

export default function AboutScreen() {
  return (
    <SettingPage title="关于">
      <Fact name="版本" value={appVersion} />
    </SettingPage>
  );
}
