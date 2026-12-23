import { AccountPage } from '@/components/account-page';
import { SettingsList } from '@/components/settings-list';
import { usePanes } from '@/layout/panes';

export default function SettingsScreen() {
  return usePanes().split ? <AccountPage /> : <SettingsList />;
}
