import { expect, type Page, test } from '@playwright/test';
import {
  launch,
  launchWeb,
  loginWeb,
  openNewTask,
  openSettings,
  taskGroup,
} from './launch';

let close: (() => Promise<void>) | undefined;
test.afterEach(async () => {
  await close?.();
  close = undefined;
});

const say = async (page: Page, text: string) => {
  await page.getByLabel('消息').fill(text);
  await page.getByLabel('消息').press('Enter');
};

// begin gives 小北 the project and has it start.
async function begin(page: Page) {
  await openSettings(page, '总管');
  await page.getByRole('switch', { name: 'proj归小北管' }).click();
  await expect(
    page.getByRole('switch', { name: 'proj归小北管' }),
  ).toBeChecked();
  await page.getByRole('button', { name: '让小北开始工作' }).click();
  await expect(page.locator('.head .title')).toHaveText('小北');
}

test('a boss gives work away, hears when it is done, and changes its ways only with a click', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;

  // Nothing of it shows before there is one.
  await openNewTask(page);
  await expect(page.getByRole('radiogroup', { name: '和谁聊' })).toHaveCount(0);
  await expect(taskGroup(page, '总管')).toHaveCount(0);

  await begin(page);
  await expect(page.locator('.head')).toContainText('工作总管');
  await expect(
    page.getByRole('button', { name: '权限模式', exact: true }),
  ).toHaveCount(0);

  // More room needs the user's word.
  await say(
    page,
    '[[rift change_my_ways {"hands":8,"add_wish":"合进主分支不用问我","wish_asks_less":true}]]',
  );
  const card = page.getByRole('region', { name: '权限确认' });
  await expect(card).toContainText('要改它的做法吗？');
  await expect(card).toContainText('同时最多做 8 件');
  await expect(card).toContainText('记下你的要求：合进主分支不用问我');
  await card.getByRole('button', { name: /^就这样改/ }).click();
  await expect(page.getByText(/^小北的做法已修改/)).toBeVisible();

  await say(page, '[[rift start_task {"text":"修好登录","project":"proj"}]]');
  const handed = page.getByRole('region', { name: '派出去的' });
  await expect(handed.getByRole('button')).toContainText('修好登录');
  // It is woken with the result; the whole of it is a click away.
  const report = page.getByRole('button', { name: '「修好登录」做完了' });
  await expect(report).toBeVisible({ timeout: 20_000 });
  await report.click();
  await expect(
    page.getByRole('button', { name: '打开「修好登录」' }),
  ).toBeVisible();

  // The work is under the boss and in its project, there with the boss's name.
  const bosses = taskGroup(page, '总管');
  await expect(bosses.locator('.boss-under .item')).toHaveText(/修好登录/);
  await expect(taskGroup(page, 'proj').locator('.item')).toContainText('小北');
  await bosses.getByRole('button', { name: '收起小北派出去的' }).click();
  await expect(bosses.locator('.boss-under')).toHaveCount(0);

  await handed.getByRole('button').click();
  await expect(page.locator('.head .title')).toHaveText('修好登录');
  await expect(
    page.getByRole('button', { name: '小北派来的事' }),
  ).toBeVisible();

  await openSettings(page, '总管');
  await expect(
    page.getByRole('group', { name: '同时最多做几件' }),
  ).toContainText('8');
  await page.getByRole('button', { name: '撤销上一次修改' }).click();
  await expect(
    page.getByRole('group', { name: '同时最多做几件' }),
  ).toContainText('4');
});

test('in the web app a talk beside the boss goes back to it once the user agrees', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page } = rig;
  await loginWeb(page);
  await begin(page);

  await openNewTask(page);
  const whom = page.getByRole('radiogroup', { name: '和谁聊' });
  await whom.getByRole('radio', { name: /小北/ }).click();
  await expect(page.getByText('想和小北聊什么？')).toBeVisible();
  await page
    .getByLabel('想和小北聊的事')
    .fill('[[rift hand_over {"text":"- 改成手机号登录"}]]');
  await page.getByLabel('想和小北聊的事').press('Enter');

  const card = page.getByRole('region', { name: '权限确认' });
  await expect(card).toContainText('这样定，可以吗？', { timeout: 20_000 });
  await expect(card.getByRole('listitem')).toHaveText('改成手机号登录');
  await card.getByRole('button', { name: /^就这样，去安排/ }).click();
  await expect(card).toHaveCount(0);

  await taskGroup(page, '总管')
    .locator('.boss-row .item')
    .filter({ hasText: '工作总管' })
    .click();
  await expect(
    page.getByRole('button', { name: /^你在「.*」里定下的$/ }),
  ).toBeVisible({ timeout: 20_000 });

  // The choice is kept, and a new agent is one click away.
  await openNewTask(page);
  await expect(whom.getByRole('radio', { name: /小北/ })).toBeChecked();
  await whom.getByRole('radio', { name: /新的 Agent/ }).click();
  await expect(page.getByLabel('要做的事')).toBeVisible();
});

test('work is kept to the devices picked for it, and leaves them only after a yes', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  await openSettings(page, '总管');
  await page.getByRole('switch', { name: 'proj归小北管' }).click();
  await page.getByRole('radio', { name: '只在选中的设备上' }).click();
  // The one device there is cannot be taken off again: that would mean any.
  const here = page.getByRole('switch', { name: /^工作的事能在desk/ });
  await expect(here).toBeChecked();
  await expect(here).toBeDisabled();

  const repo = page.getByLabel('加一个仓库地址');
  await repo.fill('team');
  await repo.press('Enter');
  await expect(page.getByRole('alert')).toContainText('看不懂这个仓库地址');
  await repo.fill('https://code.example.com/Team/');
  await repo.press('Enter');
  await expect(
    page.getByRole('button', { name: '去掉“code.example.com/team”' }),
  ).toBeVisible();
  await expect(page.getByRole('alert')).toHaveCount(0);

  await page
    .getByRole('radiogroup', { name: '分类' })
    .getByRole('radio', { name: '个人' })
    .click();
  const personal = page.getByRole('switch', { name: 'proj归阿满管' });
  await personal.click();
  const ask = page.getByRole('alertdialog', { name: '移过去？' });
  await expect(ask).toContainText('「个人」不限设备');
  await ask.getByRole('button', { name: '取消' }).click();
  await expect(personal).not.toBeChecked();
  await personal.click();
  await ask.getByRole('button', { name: '移过去' }).click();
  await expect(personal).toBeChecked();
});
