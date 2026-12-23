import { act, fireEvent } from '@testing-library/react-native';
import { screen } from 'expo-router/testing-library';

import type { LocalAccount } from '@shared/types';
import { keep, peekKept } from '@/rift/kept';
import { RiftProvider } from '@/rift/session';
import { fakeAppState } from '@/test-utils/app-state';
import { loggedIn } from '@/test-utils/fake-client';
import { fakeNode, type Reply } from '@/test-utils/fake-node';
import { openPages } from '@/test-utils/pages';

const loggedOut: LocalAccount = { logged_in: false, server_online: false };

type Phone = ReturnType<typeof fakeNode>;

function phone(
  account: () => LocalAccount,
  routes: Record<string, (body: unknown) => Reply> = {},
): Phone {
  return fakeNode({
    'GET /v1/account': () => ({ status: 200, body: account() }),
    'GET /v1/devices': () => ({ status: 200, body: [] }),
    'GET /v1/account/server/devices': () => ({ status: 200, body: [] }),
    ...routes,
  });
}

const open = (p: Phone, url = '/') =>
  openPages(
    ({ children }) => (
      <RiftProvider node={p.node} fetch={p.fetch}>
        {children}
      </RiftProvider>
    ),
    { url },
  );

async function fill(label: string, text: string) {
  await fireEvent.changeText(screen.getByLabelText(label), text);
}

async function fillPassword() {
  await fill('服务端地址', 'https://rift.example.com');
  await fill('登录名', 'jinglu');
  await fill('密码', 'secret12');
}

describe('launch', () => {
  it('starts the node and sends a logged-out phone to the login screen', async () => {
    const p = phone(() => loggedOut);
    await open(p);
    expect(screen).toHavePathname('/login');
    expect(p.node.start).toHaveBeenCalledTimes(1);
    expect(p.node.start).toHaveBeenCalledWith();
    expect(screen.queryByText(/登录码/)).toBeNull();
  });

  it('opens the task list for a logged-in phone', async () => {
    await open(phone(() => loggedIn));
    expect(screen).toHavePathname('/');
    await fireEvent.press(screen.getByLabelText('设置'));
    expect(screen).toHavePathname('/settings');
  });

  it('gives the next account nothing of what the last one wrote', async () => {
    let account = loggedIn;
    const p = phone(() => account, {
      'POST /v1/logout': () => {
        account = loggedOut;
        return { status: 204 };
      },
      'POST /v1/login': () => {
        account = {
          ...loggedIn,
          account: { ...loggedIn.account!, user_id: 'u2' },
        };
        return { status: 200, body: account };
      },
    });
    await open(p, '/settings/account');
    keep('draft:nA/t1', '还没发出去的话');
    await fireEvent.press(screen.getByText('退出登录'));
    await fireEvent.press(screen.getByText('确定退出'));
    expect(screen).toHavePathname('/login');
    expect(peekKept('draft:nA/t1')).toBeUndefined();
    await fillPassword();
    await fireEvent.press(screen.getByText('登录'));
    expect(screen).toHavePathname('/');
  });

  it('shows why the node did not start and retries', async () => {
    const p = phone(() => loggedOut);
    p.node.start.mockRejectedValueOnce(
      new Error('rejected.\n→ Caused by: 手机里的 Rift 没能启动'),
    );
    await open(p, '/login');
    expect(screen.getByRole('alert')).toHaveTextContent(
      '手机里的 Rift 没能启动',
    );
    await fireEvent.press(screen.getByText('重试'));
    expect(p.node.start).toHaveBeenCalledTimes(2);
    expect(screen.getByLabelText('服务端地址')).toBeOnTheScreen();
  });
});

describe('login', () => {
  it('checks the form before asking the node', async () => {
    const p = phone(() => loggedOut);
    await open(p, '/login');
    await fireEvent.press(screen.getByText('登录'));
    expect(screen.getByRole('alert')).toHaveTextContent('请填写服务端地址');
    await fill('服务端地址', 'http://rift.example.com:18080');
    await fireEvent.press(screen.getByText('登录'));
    expect(screen.getByRole('alert')).toHaveTextContent(
      '服务端地址要以 https:// 开头（局域网地址可以用 http://）',
    );
    expect(p.sent('POST /v1/login')).toHaveLength(0);
  });

  it('logs in and lands on the task list', async () => {
    let account = loggedOut;
    const p = phone(() => account, {
      'POST /v1/login': () => {
        account = loggedIn;
        return { status: 200, body: loggedIn };
      },
    });
    await open(p, '/login');
    await fillPassword();
    await fireEvent.press(screen.getByText('登录'));
    expect(p.sent('POST /v1/login')).toEqual([
      {
        server_url: 'https://rift.example.com',
        login: 'jinglu',
        password: 'secret12',
      },
    ]);
    expect(screen).toHavePathname('/');
  });

  it('shows the node error as is and clears the password', async () => {
    const p = phone(() => loggedOut, {
      'POST /v1/login': () => ({
        status: 401,
        body: { error: '登录名或密码不对' },
      }),
    });
    await open(p, '/login');
    await fillPassword();
    await fireEvent.press(screen.getByText('登录'));
    expect(screen.getByRole('alert')).toHaveTextContent('登录名或密码不对');
    expect(screen.getByLabelText('密码')).toHaveDisplayValue('');
    expect(screen.getByLabelText('登录名')).toHaveDisplayValue('jinglu');
    expect(screen).toHavePathname('/login');
  });

  it('registers with an invite link', async () => {
    const p = phone(() => loggedOut, {
      'POST /v1/login': () => ({ status: 200, body: loggedIn }),
    });
    await open(p, '/login');
    await fireEvent.press(screen.getByText('我有邀请链接'));
    expect(screen.queryByLabelText('服务端地址')).toBeNull();
    await fill('邀请链接', 'https://rift.example.com/x');
    await fill('新的登录名', 'amy');
    await fill('密码', 'secret12');
    await fireEvent.press(screen.getByText('注册并登录'));
    expect(screen.getByRole('alert')).toHaveTextContent(/邀请链接格式不对/);
    await fill('邀请链接', 'https://rift.example.com/invite/abc');
    await fill('密码', 'secret12');
    await fireEvent.press(screen.getByText('注册并登录'));
    expect(p.sent('POST /v1/login')).toEqual([
      {
        invite_link: 'https://rift.example.com/invite/abc',
        login: 'amy',
        password: 'secret12',
      },
    ]);
    expect(screen).toHavePathname('/');
  });

  it('asks before switching accounts and resends with the confirmation', async () => {
    const p = phone(() => loggedOut, {
      'POST /v1/login': (body) =>
        (body as { confirm_switch?: boolean }).confirm_switch
          ? { status: 200, body: loggedIn }
          : {
              status: 409,
              body: { error: '这部手机登录过别的账号', switch_from: 'amy' },
            },
    });
    await open(p, '/login');
    await fillPassword();
    await fireEvent.press(screen.getByText('登录'));
    expect(screen.getByText(/之前登录的是 amy/)).toHaveTextContent(
      /换账号会清空这部手机上的任务记录/,
    );
    await fireEvent.press(screen.getByText('换账号'));
    expect(p.sent('POST /v1/login')).toEqual([
      {
        server_url: 'https://rift.example.com',
        login: 'jinglu',
        password: 'secret12',
      },
      {
        server_url: 'https://rift.example.com',
        login: 'jinglu',
        password: 'secret12',
        confirm_switch: true,
      },
    ]);
    expect(screen).toHavePathname('/');
  });

  it('keeps the old account when the switch is cancelled', async () => {
    const p = phone(() => loggedOut, {
      'POST /v1/login': () => ({
        status: 409,
        body: { error: 'x', switch_from: 'amy' },
      }),
    });
    await open(p, '/login');
    await fillPassword();
    await fireEvent.press(screen.getByText('登录'));
    await fireEvent.press(screen.getByText('取消'));
    expect(p.sent('POST /v1/login')).toHaveLength(1);
    expect(screen.getByLabelText('服务端地址')).toBeOnTheScreen();
  });
});

describe('while logged in', () => {
  beforeEach(() => jest.useFakeTimers());
  afterEach(() => jest.useRealTimers());

  it('polls the account and shows the offline banner', async () => {
    let account = loggedIn;
    const p = phone(() => account);
    await open(p);
    expect(screen.queryByLabelText(/服务端连不上/)).toBeNull();
    account = {
      ...loggedIn,
      server_online: false,
      token_expires_at: new Date(Date.now() + 5 * 3600_000).toISOString(),
    };
    await act(async () => jest.advanceTimersByTime(15_000));
    expect(screen.getByLabelText('服务端连不上')).toHaveTextContent(
      /已登录的设备还能用到 .*；现在不能登录新设备或移除设备/,
    );
    account = {
      ...account,
      token_expires_at: new Date(Date.now() + 30 * 60_000).toISOString(),
    };
    await act(async () => jest.advanceTimersByTime(15_000));
    expect(screen.getByLabelText('服务端连不上（警告）')).toBeOnTheScreen();
  });

  it('wakes the node and rereads the account on return to the foreground', async () => {
    const app = fakeAppState();
    try {
      let account = loggedIn;
      const p = phone(() => account);
      await open(p);
      account = loggedOut;
      await app.set('background');
      expect(p.node.resume).not.toHaveBeenCalled();
      await app.set('active');
      // The fake keeps listeners of earlier renders, so only "called" is meaningful.
      expect(p.node.resume).toHaveBeenCalled();
      expect(screen).toHavePathname('/login');
    } finally {
      app.restore();
    }
  });
});
