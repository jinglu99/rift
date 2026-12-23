// The web app has no device of its own, so '' (this device) never exists there (decision 0077).
export const isWeb = () =>
  typeof window !== 'undefined' && window.rift?.platform === 'web';

export const noDeviceOnline =
  '现在没有在线的设备。在电脑或服务器上安装 Rift 并登录这个账号后，就能在这里使用它。';

export const clientKind = () => (isWeb() ? 'web' : 'desktop');
