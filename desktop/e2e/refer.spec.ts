import { execFileSync } from 'node:child_process';
import * as fs from 'node:fs';
import * as path from 'node:path';
import { expect, type Locator, test } from '@playwright/test';
import { launchWeb, loginWeb, openSettings, riftdCall } from './launch';
import type { Event, Project, Task } from '../../shared/types';

let close: (() => Promise<void>) | undefined;
test.afterEach(async () => {
  await close?.();
  close = undefined;
});

// A "#" in a message to a boss (decision 0294).
test('has a message be about projects picked with a "#", by the keys and by the mouse', async () => {
  test.setTimeout(120_000);
  const rig = await launchWeb();
  close = rig.close;
  const { page } = rig;
  const { socket } = rig.box;
  const base = fs.realpathSync(path.dirname(rig.workdir));
  const git = (...args: string[]) => execFileSync('git', args);
  const mall = path.join(base, 'mall');
  for (const repo of ['admin', 'coupon', 'shop-api', 'shop-web'])
    git('init', '-q', path.join(mall, repo));
  const docs = path.join(base, 'docs');
  git('init', '-q', docs);
  git(
    '-C',
    docs,
    'remote',
    'add',
    'origin',
    'https://lin:s3cret@example.com/shop/docs.git',
  );
  for (const dir of [mall, docs])
    expect(
      (await riftdCall(socket, 'POST', '/v1/workdirs', { path: dir })).status,
    ).toBeLessThan(300);
  await expect
    .poll(async () => {
      const { data } = await riftdCall(socket, 'GET', '/v1/projects');
      const list = data as Project[];
      return [
        list.find((p) => p.path === mall)?.repos?.length,
        list.find((p) => p.path === docs)?.repo,
      ];
    })
    .toEqual([4, 'example.com/shop/docs']);
  await loginWeb(page);
  await openSettings(page, '总管');
  await page.getByRole('button', { name: '展开没有总管的项目' }).click();
  await page.getByRole('button', { name: 'proj归小北' }).click();
  await page.getByRole('button', { name: '让小北开始工作' }).click();
  await expect(page.locator('.head .title')).toHaveText('小北');

  const box = page.getByLabel('消息', { exact: true });
  const list = page.getByRole('listbox', { name: '引用项目' });
  const option = list.getByRole('option');
  const on = page.locator('.ref-o[aria-selected="true"]');
  const tags = page.locator('.composer .tag-in b');
  const sent = page.locator('.me');

  // A whole group by the keys; its own come first, and Enter sends nothing.
  await box.pressSequentially('比较 #');
  await expect(option.first()).toContainText('proj');
  await expect(option).toHaveCount(3);
  await expect(option.first()).toHaveAttribute('aria-selected', 'true');
  await box.press('ArrowUp');
  await expect(option.last()).toHaveAttribute('aria-selected', 'true');
  await box.press('ArrowDown');
  await expect(option.first()).toHaveAttribute('aria-selected', 'true');
  while (!(await on.innerText()).includes('mall')) await box.press('ArrowDown');
  await expect(on).toContainText('项目组，4 个');
  await box.press('Enter');
  await expect(box).toHaveValue('比较 「mall」');
  await expect(tags).toHaveText(['mall']);
  await expect(sent).toHaveCount(0);

  // Some of it: → opens it only from the end of what was typed.
  await box.pressSequentially(' 里的 #mall');
  await box.press('ArrowLeft');
  await box.press('ArrowRight');
  const find = page.getByRole('textbox', { name: '在mall里找' });
  await expect(find).toHaveCount(0);
  await box.press('ArrowRight');
  await expect(find).toBeFocused();
  await find.press('ArrowLeft');
  await expect(box).toBeFocused();
  await expect(option).toHaveCount(1);
  await box.press('ArrowRight');
  await page.getByRole('button', { name: '全不选' }).click();
  await expect(page.getByRole('button', { name: '先勾一个' })).toBeDisabled();
  await find.click();
  await find.press('Enter');
  await expect(find).toBeVisible();
  await find.press('Space');
  await find.pressSequentially('shop');
  await expect(page.locator('.ref-o')).toHaveText(['shop-api', 'shop-web']);
  await find.press('ArrowDown');
  await find.press('Space');
  await find.press('Enter');
  await expect(box).toHaveValue('比较 「mall」 里的 「mall 2 个」');
  await expect(box).toBeFocused();

  // One in a group is found by its name, and picked with the mouse.
  await box.pressSequentially('、#coup');
  await expect(option).toContainText('mall里的，只引用这一个');
  await option.click();
  await box.pressSequentially('和#docs');
  await box.press('Tab');
  await expect(tags).toHaveText(['mall', 'mall 2 个', 'mall/coupon', 'docs']);
  // A name goes as one, and is not what is typed again.
  await box.press('ArrowLeft');
  await box.press('Delete');
  await expect(tags).toHaveCount(3);
  await expect(box).toHaveValue(/「mall\/coupon」和$/);
  await box.pressSequentially('「docs」');
  await expect(tags).toHaveCount(3);
  for (let i = 0; i < 6; i++) await box.press('Backspace');
  await box.pressSequentially('#docs');
  await box.press('Enter');
  // The tags lie on their names.
  expect(
    await page.locator('.tag-layer').evaluate((l) => {
      const t = l.parentElement!.querySelector('textarea')!;
      return [
        l.clientWidth - t.clientWidth,
        l.scrollHeight - t.scrollHeight,
        l.textContent!.replace('​', '') === t.value,
      ];
    }),
  ).toEqual([0, 0, true]);
  await box.press('Enter');

  // Sent, they are tags that say what they are; the agent gets where each is, without who signs in.
  const said = sent.last();
  await expect(said.locator('.hsh')).toHaveText([
    'mall',
    'mall 2 个',
    'mall/coupon',
    'docs',
  ]);
  await expect(said).not.toContainText('quoted_message');
  await said.getByRole('button', { name: 'mall 2 个' }).click();
  const card = page.getByRole('dialog', { name: '项目 mall 2 个' });
  await expect(card).toContainText(path.join(mall, 'admin'));
  await expect(card).toContainText(path.join(mall, 'shop-web'));
  await expect(card).not.toContainText(path.join(mall, 'shop-api'));
  await page.keyboard.press('Escape');
  await expect(card).toHaveCount(0);
  const { data } = await riftdCall(socket, 'GET', '/v1/tasks');
  const boss = (data as Task[]).find((t) => t.role === 'boss')!;
  const answer = async () => {
    const r = await riftdCall(socket, 'GET', `/v1/tasks/${boss.id}/events`);
    return (r.data as Event[])
      .filter((e) => e.type === 'assistant_text')
      .map((e) => e.text)
      .join('\n');
  };
  await expect.poll(answer).toContain(`路径 ${docs}`);
  expect(await answer()).toContain('仓库 example.com/shop/docs\n');
  expect(await answer()).not.toMatch(/s3cret|没找到|没能核对/);

  // Where nothing is found, and where a "#" is none.
  await box.pressSequentially('#没有这个');
  await expect(page.locator('.refer')).toContainText(
    '没有找到叫「没有这个」的项目',
  );
  await box.press('Enter');
  await expect(page.locator('.refer')).toHaveCount(0);
  await expect(sent).toHaveCount(1);
  for (const text of ['# 标题', '看#12', 'C#']) {
    await box.fill('');
    await box.pressSequentially(text);
    await expect(page.locator('.refer')).toHaveCount(0);
  }
  await box.fill('看 #docs');
  await expect(page.locator('.refer')).toHaveCount(0);

  // While an input method composes, the keys are its own.
  await box.fill('');
  await box.pressSequentially('#');
  const cdp = await page.context().newCDPSession(page);
  const composes = async (input: Locator) => {
    await cdp.send('Input.imeSetComposition', {
      text: 'wen dang',
      selectionStart: 8,
      selectionEnd: 8,
    });
    await expect(input).toHaveValue('#wen dang');
    await expect(option).toHaveCount(3);
    for (const key of ['Enter', 'ArrowDown', 'ArrowRight', ' '])
      await input.evaluate(
        (el, key) =>
          el.dispatchEvent(
            new KeyboardEvent('keydown', {
              key,
              isComposing: true,
              bubbles: true,
              cancelable: true,
            }),
          ),
        key,
      );
    await expect(option.first()).toHaveAttribute('aria-selected', 'true');
    await expect(input).toHaveValue('#wen dang');
  };
  await composes(box);
  await cdp.send('Input.insertText', { text: 'docs' });
  await expect(option).toHaveCount(1);
  await box.fill('');

  // The page for something new has it for a boss, and not for a new agent.
  await page
    .getByRole('button', { name: /^新建/ })
    .first()
    .click();
  await page.getByRole('radio', { name: /小北/ }).click();
  const fresh = page.getByLabel('告诉小北的事');
  await fresh.pressSequentially('#');
  await composes(fresh);
  await cdp.send('Input.insertText', { text: '' });
  await fresh.fill('');
  await fresh.pressSequentially('给 #docs');
  await fresh.press('Enter');
  await fresh.pressSequentially(' 写个说明');
  await expect(page.locator('.big .tag-in b')).toHaveText(['docs']);
  await page.getByRole('radio', { name: /新的 Agent/ }).click();
  await expect(page.locator('.tag-in')).toHaveCount(0);
  const agent = page.getByLabel('要做的事');
  await expect(agent).toHaveValue('给 「docs」 写个说明');
  await agent.press('End');
  await agent.pressSequentially(' #');
  await expect(page.locator('.refer')).toHaveCount(0);
  await agent.press('Backspace');
  await agent.press('Backspace');
  await page.getByRole('radio', { name: /小北/ }).click();
  await fresh.press('Enter');
  await expect(sent.last().locator('.hsh')).toHaveText(['docs']);
});
