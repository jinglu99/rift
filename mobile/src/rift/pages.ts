import { hereUrl, isLocalUrl, portOf } from '@shared/localpage';
import { routes } from '@shared/routes';
import type { PortMap, Preview } from '@shared/types';
import { Alert, Linking, Platform } from 'react-native';

import { toast } from '@/components/toast';
import type { RiftClient } from './client';
import { local } from './local';

const VIA = 'rift.pages.server';
const TOLD = 'rift.pages.told';

const browse = (url: string) =>
  Linking.openURL(url).catch(() => toast('没能打开链接'));

// The phone only goes on behind its browser on Android; elsewhere the server has to do it.
export const mayConnect = () => Platform.OS === 'android';
export const viaServer = () => !mayConnect() || local.getItem(VIA) === 'on';
export const setViaServer = (on: boolean) =>
  local.setItem(VIA, on ? 'on' : 'off');

// told asks once whether the server may see the page.
function told(): Promise<boolean> {
  if (local.getItem(TOLD)) return Promise.resolve(true);
  return new Promise((done) =>
    Alert.alert(
      '经服务端打开网页',
      '网页由你的 Rift 服务端转发，服务端能看到网页内容。拿到网址的人在有效期内都能打开，请不要转发给别人。',
      [
        { text: '取消', style: 'cancel', onPress: () => done(false) },
        {
          text: '打开',
          onPress: () => {
            local.setItem(TOLD, 'yes');
            done(true);
          },
        },
      ],
      { cancelable: true, onDismiss: () => done(false) },
    ),
  );
}

// openPage opens an address a task on device gave in the phone's browser. One served by that device is reached through
// this phone's node, which goes on running behind the browser (decision 0167), or through the server (decision 0168).
// task is the one that gave it, when that is known.
export async function openPage(
  client: RiftClient | null,
  device: string,
  url: string,
  task?: string,
): Promise<void> {
  if (!client || !isLocalUrl(url)) return browse(url);
  try {
    if (viaServer()) {
      const route = routes.openPreview(device, url);
      if (!route) {
        toast('https 的本机网页不能经服务端打开');
        return;
      }
      if (!(await told())) return;
      const [page, account] = await Promise.all([
        client.run<Preview>(route),
        client.account(),
      ]);
      await browse(account.server_url?.replace(/\/+$/, '') + page.path);
      return;
    }
    const map = await client.run<PortMap>(
      routes.openPort(device, portOf(url), {
        task,
        https: new URL(url).protocol === 'https:',
      }),
    );
    if (map.local_port !== map.port)
      toast(`手机的 ${map.port} 端口被占用，改用 ${map.local_port}`);
    await browse(hereUrl(url, map));
  } catch (e) {
    toast(e instanceof Error ? e.message : '没能打开网页');
  }
}
