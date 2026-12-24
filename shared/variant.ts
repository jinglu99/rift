// What each edition of Rift keeps on a computer under its own name, so both run side by side (decision 0156).
// The folders and service names mirror internal/variant.
export type Variant = {
  // The app's and the service's name where people see it.
  title: string;
  appId: string;
  // Folders under home: riftd's own data, and the default place of chats, worktrees and groups.
  dataDir: string;
  filesDir: string;
  // The launchd and the systemd service.
  label: string;
  unit: string;
};

const release: Variant = {
  title: 'Rift',
  appId: 'wang.jinglu.rift',
  dataDir: '.rift',
  filesDir: 'Rift',
  label: 'dev.rift.riftd',
  unit: 'riftd.service',
};

const test: Variant = {
  title: 'Rift 测试版',
  appId: 'wang.jinglu.rift.test',
  dataDir: '.rift-test',
  filesDir: 'Rift-test',
  label: 'dev.rift.riftd.test',
  unit: 'riftd-test.service',
};

// variantNamed takes a build's RIFT_APP_VARIANT: unset is the release, and an unknown one never passes for it.
export function variantNamed(name: string | undefined): Variant {
  if (!name) return release;
  if (name === 'test') return test;
  throw new Error(`未知的 RIFT_APP_VARIANT：${name}`);
}
