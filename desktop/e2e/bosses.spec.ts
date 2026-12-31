import * as fs from 'node:fs';
import * as path from 'node:path';
import { expect, type Page, test } from '@playwright/test';
import {
  launch,
  launchWeb,
  loginWeb,
  openNewTask,
  openSettings,
  reloadToTasks,
  riftdCall,
  taskGroup,
  turnTo,
} from './launch';
import type { Event, Task, TodoList } from '../../shared/types';

let close: (() => Promise<void>) | undefined;
test.afterEach(async () => {
  await close?.();
  close = undefined;
});

const say = async (page: Page, text: string) => {
  // Not 排队的消息, which is there while the boss is busy.
  const box = page.getByLabel('消息', { exact: true });
  await box.fill(text);
  await box.press('Enter');
};

// give has 小北 look after the project.
async function give(page: Page) {
  await page.getByRole('button', { name: '展开没有总管的项目' }).click();
  await page.getByRole('button', { name: 'proj归小北' }).click();
  await expect(
    page.getByRole('button', { name: '把proj移出小北' }),
  ).toBeVisible();
}

// begin gives 小北 the project and has it start.
async function begin(page: Page) {
  await openSettings(page, '总管');
  await give(page);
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
  await expect(page.locator('.head')).toContainText('工作');
  await expect(page.getByText(/^还没有任务/)).toHaveCount(0);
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
  const report = page.getByRole('button', { name: '「修好登录」这一轮做完了' });
  await expect(report).toBeVisible({ timeout: 20_000 });
  await report.click();
  await expect(
    page.getByRole('button', { name: '打开「修好登录」' }),
  ).toBeVisible();

  // The work is under the boss, and in its project behind a line on the other page.
  const bosses = taskGroup(page, '总管');
  await expect(bosses.locator('.boss-under .item')).toHaveText(
    /修好登录proj · 等你看/,
  );
  await turnTo(page, '任务');
  const project = taskGroup(page, 'proj');
  await expect(project.locator('.item')).toHaveCount(0);
  await project.getByRole('button', { name: /^总管派的 1 件/ }).click();
  await expect(project.locator('.item')).toContainText('修好登录');
  await turnTo(page, '总管');
  await bosses.getByRole('button', { name: '收起小北派出去的' }).click();
  await expect(bosses.locator('.boss-under')).toHaveCount(0);

  // What it gave away is one line, which says how it stands and leads there.
  await handed.getByRole('button').click();
  await expect(handed).toContainText('等你看');
  await handed.getByRole('button', { name: /^修好登录/ }).click();
  await expect(page.locator('.head .title')).toHaveText('修好登录');
  await expect(
    page.getByRole('button', { name: '小北派来的事' }),
  ).toBeVisible();

  await openSettings(page, '总管');
  await page.getByRole('button', { name: '展开：更多', exact: true }).click();
  await expect(
    page.getByRole('group', { name: '同时最多做几件' }),
  ).toContainText('8');
  await page.getByRole('button', { name: '撤销上一次修改' }).click();
  await expect(
    page.getByRole('group', { name: '同时最多做几件' }),
  ).toContainText('4');
});

test('any agent makes a boss when asked to, once the user agreed', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  await openNewTask(page);
  await page
    .getByLabel('要做的事')
    .fill('[[rift create_boss {"name":"小南","duty":"热点系列"}]]');
  await page.getByLabel('要做的事').press('Enter');
  const card = page.getByRole('region', { name: '权限确认' });
  await expect(card).toContainText('要新建这个总管吗？');
  await expect(card).toContainText('名字：小南');
  await expect(card).toContainText('负责：热点系列');
  await expect(taskGroup(page, '总管')).toHaveCount(0);
  await card.getByRole('button', { name: /^建好它/ }).click();
  await turnTo(page, '总管');
  await expect(taskGroup(page, '总管')).toContainText('小南', {
    timeout: 20_000,
  });
});

test('a boss makes a project with one click and has work done in it at once', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  await begin(page);
  const made = path.join(
    path.dirname(rig.workdir),
    'Rift/projects/reading-notes',
  );
  const ask = (folder: string) =>
    say(
      page,
      `[[rifts [["create_project",{"name":"读书笔记","folder":"${folder}"}],["start_task",{"text":"做网页","title":"记书名的网页","project":"读书笔记","branch":"rift/page"}]]]]`,
    );

  // A no with a word on it changes nothing on the disk.
  await ask('book-notes');
  const card = page.getByRole('region', { name: '权限确认' });
  await expect(card).toContainText('要新建这个项目吗？');
  await expect(card).toContainText('~/Rift/projects/book-notes');
  await page.getByLabel('消息', { exact: true }).fill('叫 reading-notes');
  await card.getByRole('button', { name: '再改改' }).click();
  await expect(card).toHaveCount(0);
  expect(fs.existsSync(path.dirname(made))).toBe(false);

  await ask('reading-notes');
  await expect(card).toContainText('~/Rift/projects/reading-notes');
  await expect(card).toContainText('归谁管小北');
  await expect(card).toContainText('GitHub不传');
  await card.getByRole('button', { name: /^建好它/ }).click();
  await expect(
    page.getByText('已新建项目「读书笔记」，归小北管'),
  ).toBeVisible();
  expect(fs.existsSync(path.join(made, 'README.md'))).toBe(true);
  // The list knows the project by its name, although it was not there when the list was read.
  await turnTo(page, '任务');
  await taskGroup(page, '读书笔记')
    .getByRole('button', { name: /^总管派的 1 件/ })
    .click({ timeout: 20_000 });
  await expect(
    taskGroup(page, '读书笔记').locator('.item').first(),
  ).toContainText('做网页', { timeout: 20_000 });

  // There already: it says so instead of asking for a yes.
  fs.mkdirSync(path.join(path.dirname(made), 'taken'));
  await say(page, '[[rift create_project {"name":"taken"}]]');
  await expect(page.getByText('已被拒绝').first()).toBeVisible({
    timeout: 20_000,
  });
  await expect(card).toHaveCount(0);
});

test('what is pasted for a boss reaches it as it does a new agent', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  await begin(page);
  await openNewTask(page);
  const whom = page.getByRole('radiogroup', { name: '和谁聊' });
  await whom.getByRole('radio', { name: /新的 Agent/ }).click();

  const paste = (what: { text?: string; image?: string }) =>
    page.locator('.big textarea').evaluate((el, w) => {
      const dt = new DataTransfer();
      if (w.text) dt.setData('text/plain', w.text);
      if (w.image) {
        const bytes = Uint8Array.from(atob(w.image), (c) => c.charCodeAt(0));
        dt.items.add(new File([bytes], 'shot.png', { type: 'image/png' }));
      }
      el.dispatchEvent(
        new ClipboardEvent('paste', {
          bubbles: true,
          cancelable: true,
          clipboardData: dt,
        }),
      );
    }, what);
  const lines = (n: number) =>
    Array.from({ length: n }, (_, i) => `日志 ${i + 1}`).join('\n');
  const cards = page.getByRole('list', { name: '复制的文本' });

  // A long text stays when the user turns to the boss, and another one joins it.
  await paste({ text: lines(20) });
  await expect(cards.getByRole('listitem')).toHaveCount(1);
  await whom.getByRole('radio', { name: /小北/ }).click();
  await expect(cards).toContainText('20 行');
  const box = page.getByLabel('告诉小北的事');
  await box.fill('看下这段日志');
  await paste({ text: lines(30) });
  await expect(cards).toContainText('30 行');
  await expect(box).toHaveValue('看下这段日志');

  await paste({
    image:
      'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==',
  });
  const files = page.getByRole('list', { name: '待发送附件' });
  await expect(files).toContainText('shot.png');
  await expect(files.getByLabel('上传中')).toHaveCount(0);
  await box.press('Enter');

  await expect(page.locator('.head .title')).toHaveText('小北');
  const said = page.locator('.me').last();
  await expect(said).toContainText('看下这段日志');
  await expect(said).not.toContainText('日志 30');
  await expect(
    page.getByRole('button', { name: '查看复制的文本，30 行' }),
  ).toBeVisible();
  await expect(
    page.getByRole('button', { name: '预览 shot.png' }),
  ).toBeVisible();
  // The fake agent says back what it was told.
  await expect(page.locator('.say').last()).toContainText('日志 30');

  // Nothing of it waits for the next one.
  await openNewTask(page);
  await expect(page.locator('.big textarea')).toHaveValue('');
  await expect(cards).toHaveCount(0);
});

test('in the web app work given away in a talk comes back to that talk', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page } = rig;
  await loginWeb(page);
  await begin(page);

  // What is new is said to it where it was left off.
  await openNewTask(page);
  const whom = page.getByRole('radiogroup', { name: '和谁聊' });
  await whom.getByRole('radio', { name: /小北/ }).click();
  await expect(page.getByText('要小北做什么？')).toBeVisible();
  await page.getByLabel('告诉小北的事').fill('先看看登录');
  await page.getByLabel('告诉小北的事').press('Enter');
  await expect(page.locator('.head .title')).toHaveText('小北');
  await expect(page.getByText('先看看登录').first()).toBeVisible();

  await page.getByRole('button', { name: '右侧栏' }).click();
  await page.getByRole('button', { name: '另开一段' }).click();
  await expect(page.locator('.head')).toContainText('工作');
  await expect(page.getByRole('button', { name: '回主对话' })).toBeVisible();
  await say(
    page,
    '[[rift start_task {"text":"改手机号登录","project":"proj"}]]',
  );
  await expect(
    page.getByRole('button', { name: '「改手机号登录」这一轮做完了' }),
  ).toBeVisible({ timeout: 20_000 });
  // Below the boss there is the work, not the talk.
  const under = taskGroup(page, '总管').locator('.boss-under .item');
  await expect(under).toHaveCount(1);
  await expect(under).toContainText('改手机号登录');

  // Its own conversation has one line of it, which leads there.
  await page.getByRole('button', { name: '回主对话' }).click();
  await expect(page.locator('.head .title')).toHaveText('小北');
  await expect(
    page.getByRole('button', { name: '「改手机号登录」这一轮做完了' }),
  ).toHaveCount(0);
  const line = page.locator('.aside');
  await expect(line).toContainText('「改手机号登录」这一轮做完了，在单独聊的');
  await line.getByRole('button', { name: '过去看' }).click();
  await expect(page.getByRole('button', { name: '回主对话' })).toBeVisible();
  await page.getByRole('button', { name: '回主对话' }).click();
  // The page beside it stayed open all the way, with the work of the talk and the talk itself.
  const work = page.getByRole('region', { name: '任务', exact: true });
  await expect(
    work.getByRole('button', { name: /^改手机号登录/ }),
  ).toContainText('做好了，你看一下');
  await page
    .getByRole('region', { name: '单独聊' })
    .locator('.rp-talk')
    .click();
  await expect(page.getByRole('button', { name: '回主对话' })).toBeVisible();

  // The choice is kept, and a new agent is one click away.
  await openNewTask(page);
  await expect(whom.getByRole('radio', { name: /小北/ })).toBeChecked();
  await whom.getByRole('radio', { name: /新的 Agent/ }).click();
  await expect(page.getByLabel('要做的事')).toBeVisible();
});

test('in the web app a talk hears of what it asked of work given away before', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page, box } = rig;
  const shot = async (name: string) => {
    if (process.env.RIFT_SHOTS)
      await page.screenshot({
        path: path.join(process.env.RIFT_SHOTS, `${name}.png`),
      });
  };
  await loginWeb(page);
  await begin(page);
  await say(
    page,
    '[[rift start_task {"text":"写一份方向建议","project":"proj","title":"方向建议"}]]',
  );
  const report = page.getByRole('button', { name: '「方向建议」这一轮做完了' });
  await expect(report).toHaveCount(1, { timeout: 20_000 });
  const all = await riftdCall(box.socket, 'GET', '/v1/tasks');
  const job = (all.data as Task[]).find((t) => t.parent_task_id)!;
  await shot('1-own');

  // In a talk beside it the same task is asked for more: that comes back here, with what the user said here.
  await page.getByRole('button', { name: '右侧栏' }).click();
  await page.getByRole('button', { name: '另开一段' }).click();
  await expect(page.getByRole('button', { name: '回主对话' })).toBeVisible();
  const words = `[[rift message_task {"task_id":"${job.id}","text":"补上和别家的对比"}]]`;
  await say(page, words);
  await expect(report).toHaveCount(1, { timeout: 20_000 });
  await shot('2-talk');
  await say(
    page,
    `补好了。\n\n## [补上了对比](rift-task:${job.id})\n和别家各有长短。`,
  );
  const asked = page
    .getByRole('region', { name: '补上了对比' })
    .or(page.locator('.say', { hasText: '和别家各有长短' }))
    .getByTitle('看原来的消息')
    .first();
  await expect(asked).toContainText('rift message_task');
  await asked.click();
  await expect(page.locator('.me.msg-flash')).toContainText('补上和别家的对比');
  await page.getByRole('button', { name: '回到刚才的位置' }).click();
  await shot('3-talk-words');

  // Its own conversation has one line on that, which leads there, and no second report.
  await page.getByRole('button', { name: '回主对话' }).click();
  await expect(page.locator('.head .title')).toHaveText('小北');
  const line = page.locator('.aside');
  await expect(line).toContainText('「方向建议」这一轮做完了，在单独聊的');
  await expect(report).toHaveCount(1);
  await shot('4-own-after');
  await line.getByRole('button', { name: '过去看' }).click();
  await expect(page.getByRole('button', { name: '回主对话' })).toBeVisible();
});

test('the page beside a boss says what waits, and does what the user clicks', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page, box } = rig;
  await loginWeb(page);
  await begin(page);
  const beside = page.getByRole('complementary', { name: '右侧栏' });
  const note = page.locator('.boss-row .s');
  const call = (method: string, path: string, body?: unknown) =>
    riftdCall(box.socket, method, path, body);

  // There is room for both only in a wide window, where it is open until the user closes it.
  await expect(beside).toHaveCount(0);
  await page.setViewportSize({ width: 1440, height: 800 });
  await expect(beside).toContainText('没有派出去的事');

  await say(
    page,
    '[[rift start_task {"text":"[[edit login.go package x]]","title":"修好登录","project":"proj"}]]',
  );
  await expect(page.getByRole('button', { name: /^进展/ })).toBeVisible({
    timeout: 20_000,
  });
  // It changed code, which the boss has yet to check: that is nothing for the user, and nothing goes on.
  await expect(note).toHaveText('1 件已完成，等检查');
  const end = beside.getByRole('button', { name: '结束：修好登录' });
  await expect(end).toBeVisible();

  // The user need not wait for that: it ends where it is, and is back with another click.
  await end.click();
  await expect(beside).toContainText('已结束，没检查过，未必能用');
  await expect(note).toHaveText('没有在做的事');
  await beside.getByRole('button', { name: '撤回：修好登录' }).click();
  await expect(note).toHaveText('1 件已完成，等检查');
  await expect(end).toBeVisible();
  // Two clicks in a row are one: the second does not take it back.
  await end.dblclick();
  await expect(note).toHaveText('没有在做的事');
  await expect(
    beside.getByRole('button', { name: '撤回：修好登录' }),
  ).toBeVisible();

  // Below the boss as well, by a right click.
  const below = taskGroup(page, '总管').locator('.item', {
    hasText: 'login.go',
  });
  await below.click({ button: 'right' });
  await page.getByRole('menuitem').first().click();
  await expect(note).toHaveText('1 件已完成，等检查');
  await below.click({ button: 'right' });
  await expect(page.getByRole('menuitem').first()).toHaveText(
    '结束不等检查了，不代表能用',
  );
  await page.keyboard.press('Escape');
  const { todos } = (await call('GET', '/v1/todos')).data as TodoList;
  const { id, task_id } = todos.find((t) => t.title.includes('修好登录'))!;
  const tell = (text: string) =>
    call('POST', `/v1/tasks/${task_id}/messages`, {
      text,
      client_msg_id: text,
    });

  // It failed: the user has it go on from here.
  await tell('[[crash]]');
  await expect(note).toHaveText('1 件等你');
  await expect(beside).toContainText('出错停下了');
  await beside.getByRole('button', { name: /^继续：/ }).click();
  await expect(note).toHaveText('1 件已完成，等检查');

  // It is there to be looked at: saying that it is fine moves it on the board as well.
  await say(
    page,
    `[[rift change_todo {"todo_id":"${id}","ready":"登录一次"}]]`,
  );
  await expect(beside).toContainText('做好了，要你亲手试');
  await expect(note).toHaveText('1 件等你');
  await beside.getByRole('button', { name: /^没问题：/ }).click();
  await expect(note).toHaveText('没有在做的事');
  await expect(beside).toContainText('刚结束 1 件');
  await expect
    .poll(async () => {
      const r = (await call('GET', '/v1/todos')).data as TodoList;
      return r.todos.find((t) => t.id === id)?.column;
    })
    .toBe('done');

  // What it asks is answered in its own conversation.
  await tell('[[bash rm -rf dist]]');
  await page.getByRole('button', { name: '右侧栏' }).click();
  const closed = page.getByRole('button', { name: '右侧栏，1 件等你' });
  await expect(closed).toBeVisible();
  await reloadToTasks(page);
  await taskGroup(page, '总管')
    .getByRole('button', { name: /^小北/ })
    .click();
  await expect(beside).toHaveCount(0);
  await closed.click();
  await beside.getByRole('button', { name: /^去看看：/ }).click();
  await expect(page.getByRole('region', { name: '权限确认' })).toBeVisible();

  // Too narrow for both, it lies over the conversation for as long as it is needed.
  await taskGroup(page, '总管')
    .getByRole('button', { name: /^小北/ })
    .click();
  await page.setViewportSize({ width: 900, height: 800 });
  await expect(beside).toHaveCount(0);
  await closed.click();
  await page
    .getByRole('button', { name: '收起右侧栏' })
    .click({ position: { x: 20, y: 300 } });
  await expect(beside).toHaveCount(0);

  // The smallest window of the app with the sidebar in it still has the name and all of the number.
  await page.setViewportSize({ width: 720, height: 800 });
  await expect(page.getByRole('button', { name: '全部停下' })).toBeVisible();
  await expect(closed).toContainText('1');
  const head = () =>
    page.evaluate(() => {
      const last = document.querySelector('.head > .calls')!;
      const title = document.querySelector('.head > .title')!;
      return {
        past: last.getBoundingClientRect().right > window.innerWidth,
        scrolls: document.documentElement.scrollWidth > window.innerWidth,
        cut: title.scrollWidth > title.clientWidth,
      };
    });
  await expect.poll(head).toEqual({ past: false, scrolls: false, cut: false });
});

test('what a boss is told that asks nothing of the user is one line, and neither counts nor tells', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page, box } = rig;
  await loginWeb(page);
  await begin(page);
  const bosses = taskGroup(page, '总管');
  const number = bosses.locator('.face-at .unread');
  const { data } = await riftdCall(box.socket, 'GET', '/v1/tasks');
  const { id } = (data as Task[]).find((t) => t.role === 'boss')!;
  const tell = (text: string, n: string) =>
    riftdCall(box.socket, 'POST', `/v1/tasks/${id}/messages`, {
      text,
      client_msg_id: n,
    });
  const line = page.getByRole('button', { name: /^进展/ });
  await say(
    page,
    '[[rift start_task {"text":"[[edit a.go package a]]","title":"合并甲","project":"proj","off_board":true}]]',
  );
  await expect(line).toBeVisible({ timeout: 20_000 });
  await openNewTask(page);
  await expect(number).toHaveCount(0);
  // It is told of another while nobody looks at it.
  await tell(
    '[[rift start_task {"text":"[[edit b.go package b]]","title":"合并乙","project":"proj","off_board":true}]]',
    'm1',
  );
  const words = async () =>
    (
      (await riftdCall(box.socket, 'GET', `/v1/tasks/${id}/events`))
        .data as Event[]
    )
      .filter((e) => e.type === 'turn_done')
      .map((e) => e.word ?? '');
  await expect
    .poll(words, { timeout: 20_000 })
    .toEqual(['', 'progress', '', 'progress']);
  // Only the answer to what the user wrote counts.
  await expect(number).toHaveText('1');
  await bosses.locator('.boss-row .item').click();
  await expect(line).toHaveCount(2);
  await line.last().click();
  const turn = page.getByRole('region', { name: '进展' }).last();
  await expect(turn.getByRole('button', { name: /^打开任务/ })).toBeVisible();
  await turn.getByTitle('看这一轮的原文').click();
  await expect(
    turn.getByRole('button', { name: '「合并乙」这一轮做完了' }),
  ).toBeVisible();

  // What they had asked to know shows as well, though it is nothing on the board.
  await say(
    page,
    '[[rift start_task {"text":"看看首页为什么慢","project":"proj","off_board":true}]]',
  );
  await expect(page.locator('.reply-mark')).toHaveText('可以看了', {
    timeout: 20_000,
  });

  // One that breaks down shows by itself, and says so.
  await say(
    page,
    '[[rift start_task {"text":"[[broken 连不上模型]]","title":"合并丙","project":"proj"}]]',
  );
  await expect(page.locator('.reply-mark').last()).toHaveText('出了问题', {
    timeout: 20_000,
  });
  await expect(line).toHaveCount(2);
});

test('what is only there to be read goes once it was, and stays once it was taken back', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page, box } = rig;
  await loginWeb(page);
  // Room for all of it: nothing here has to be scrolled to.
  await page.setViewportSize({ width: 1440, height: 1800 });
  await begin(page);
  const beside = page.getByRole('complementary', { name: '右侧栏' });
  const note = page.locator('.boss-row .s');
  await say(
    page,
    '[[rift start_task {"text":"看看首页的图片","title":"查清首页为什么慢","project":"proj"}]]',
  );
  await expect(note).toHaveText('1 件等你', { timeout: 20_000 });
  // Read as it is, but its boss has not said that there is nothing to decide.
  await expect(beside).toContainText('做好了，你看一下');
  await page.waitForTimeout(5_000);
  await expect(note).toHaveText('1 件等你');

  const { data } = await riftdCall(box.socket, 'GET', '/v1/todos');
  const { id } = (data as TodoList).todos[0];
  await say(page, `[[rift change_todo {"todo_id":"${id}","decide":""}]]`);
  await expect(beside).toContainText('刚结束 1 件', { timeout: 20_000 });
  await expect(note).toHaveText('没有在做的事');
  await beside.getByRole('button', { name: /^刚结束/ }).click();
  await expect(beside).toContainText('你看过，自动收走');
  await beside
    .getByRole('button', { name: '拿回来：查清首页为什么慢' })
    .click();
  await expect(note).toHaveText('1 件等你');
  await page.waitForTimeout(6_000);
  await expect(note).toHaveText('1 件等你');
});

test('the line between the work and the talks of a boss moves, stays there, and goes back', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page, box } = rig;
  await loginWeb(page);
  await begin(page);
  for (let i = 0; i < 9; i++) {
    const { data } = await riftdCall(
      box.socket,
      'POST',
      '/v1/categories/work/chats',
    );
    await riftdCall(
      box.socket,
      'POST',
      `/v1/tasks/${(data as Task).id}/messages`,
      { text: `聊第 ${i} 件`, client_msg_id: `talk ${i}` },
    );
  }
  await page.setViewportSize({ width: 1440, height: 800 });
  const beside = page.getByRole('complementary', { name: '右侧栏' });
  const work = beside.getByRole('region', { name: '任务', exact: true });
  const talks = beside.locator('.rp-talk');
  const line = beside.getByRole('separator', {
    name: '调整任务和单独聊的高度',
  });
  const high = async () => Math.round((await work.boundingBox())!.height);
  // There is little work: all of the talks are right below it.
  await expect(talks).toHaveCount(9, { timeout: 20_000 });
  // One with a new answer is never put behind a line: the user has read them all.
  await expect(beside.locator('.rp-talk.look-new')).toHaveCount(9, {
    timeout: 20_000,
  });
  const { data } = await riftdCall(box.socket, 'GET', '/v1/tasks');
  for (const t of data as Task[])
    if (t.role === 'boss_chat')
      await riftdCall(box.socket, 'PUT', `/v1/tasks/${t.id}/seen`, {
        seen_at: t.updated_at,
      });
  await expect(beside.locator('.rp-talk.look-new')).toHaveCount(0);
  const usual = await high();

  const drag = async (by: number) => {
    const at = (await line.boundingBox())!;
    const x = at.x + at.width / 2;
    await page.mouse.move(x, at.y);
    await page.mouse.down();
    await page.mouse.move(x, at.y + by / 2);
    await page.mouse.move(x, at.y + by);
    await page.mouse.up();
  };
  await drag(200);
  await expect.poll(high).toBe(usual + 200);
  // As far down as it goes, two talks stay in sight and the others are behind a line.
  await drag(700);
  await expect(talks).toHaveCount(2);
  await expect(beside.getByRole('button', { name: '更早的 7 段' })).toHaveCount(
    1,
  );
  const low = await high();

  await reloadToTasks(page);
  await taskGroup(page, '总管')
    .getByRole('button', { name: /^小北/ })
    .click();
  await expect.poll(high).toBe(low);
  await line.focus();
  await page.keyboard.press('ArrowUp');
  await expect.poll(high).toBe(low - 24);
  await line.dblclick();
  await expect.poll(high).toBe(usual);
  await expect(talks).toHaveCount(9);
});

test('in a browser as narrow as a phone the head has the name and every button', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page, box, workdir } = rig;
  await loginWeb(page);
  await begin(page);
  // As much as there can be: work to stop, something that waits, and a number at the button of the sidebar.
  await say(
    page,
    '[[rift start_task {"text":"看一下首页","title":"看一下首页","project":"proj"}]]',
  );
  await expect(
    page.getByRole('button', { name: '「看一下首页」这一轮做完了' }),
  ).toBeVisible({ timeout: 20_000 });
  await say(
    page,
    '[[rift start_task {"text":"[[slow 60000]]","title":"换图片","project":"proj"}]]',
  );
  const buttons = page.locator('.head button:visible');
  const named = (name: string | RegExp) =>
    page.locator('.head').getByRole('button', { name });
  await expect(named('全部停下')).toBeVisible({ timeout: 20_000 });
  await expect(named(/^右侧栏，\d+ 件等你$/)).toBeVisible({ timeout: 20_000 });
  const { data } = await riftdCall(
    box.socket,
    'POST',
    '/v1/categories/work/chats',
  );
  const { id } = data as Task;
  await riftdCall(box.socket, 'POST', `/v1/tasks/${id}/messages`, {
    text: '先聊聊首页',
    client_msg_id: 'talk',
  });
  await page.getByLabel('消息', { exact: true }).fill('没写完的话');
  await page.getByRole('button', { name: '收起左侧栏', exact: true }).click();
  await expect(named(/^展开左侧栏，.*条没看过$/)).toBeVisible({
    timeout: 20_000,
  });
  await expect(named('后退')).toBeVisible();

  const title = page.locator('.head .title');
  // fits checks that all of the head can be read and clicked.
  const fits = async (width: number) => {
    await page.setViewportSize({ width, height: 740 });
    await expect(named('后退')).toBeHidden();
    await expect(named('前进')).toBeHidden();
    for (const b of await buttons.all()) {
      await expect(b).toBeInViewport({ ratio: 1 });
      // Nothing lies over it.
      await b.click({ trial: true });
    }
    await expect
      .poll(() =>
        page.evaluate(
          () => document.documentElement.scrollWidth <= window.innerWidth,
        ),
      )
      .toBe(true);
  };
  for (const width of [390, 360]) {
    await fits(width);
    await expect(buttons).toHaveCount(7);
    await expect(title).toBeInViewport({ ratio: 1 });
    expect(await title.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(
      true,
    );
  }

  // The page of a task has room as well, and the keys still lead back to what was being written.
  const { data: made } = await riftdCall(box.socket, 'POST', '/v1/tasks', {
    agent: 'claude-code',
    workdir,
    permission_mode: 'ask',
    prompt: '会员按年收多少',
    client_msg_id: 'plain',
  });
  expect((made as Task).id).toBeTruthy();
  await page.setViewportSize({ width: 1280, height: 800 });
  await named(/^展开左侧栏/).click();
  await turnTo(page, '任务');
  await taskGroup(page, 'proj').getByText('会员按年收多少').click();
  await expect(title).toHaveText('会员按年收多少');
  await page.getByRole('button', { name: '收起左侧栏', exact: true }).click();
  await fits(390);
  await fits(360);
  await page.keyboard.press('Meta+[');
  await expect(title).toHaveText('小北');
  await expect(page.getByLabel('消息', { exact: true })).toHaveValue(
    '没写完的话',
  );
  await page.setViewportSize({ width: 1280, height: 800 });
  await expect(named('后退')).toBeVisible();
});

test('what was cut off can be tried again from beside the boss as often as it fails to go on', async () => {
  test.setTimeout(120_000);
  const rig = await launchWeb();
  close = rig.close;
  const { page, box, workdir } = rig;
  await loginWeb(page);
  await begin(page);
  await page.setViewportSize({ width: 1440, height: 800 });
  const beside = page.getByRole('complementary', { name: '右侧栏' });
  await say(
    page,
    '[[rift start_task {"text":"[[slow 60000]]","title":"修好登录","project":"proj"}]]',
  );
  // Only the work is to be cut off, not the boss at its turn.
  await expect
    .poll(
      async () =>
        ((await riftdCall(box.socket, 'GET', '/v1/tasks')).data as Task[])
          .map((t) => t.status)
          .sort(),
      { timeout: 20_000 },
    )
    .toEqual(['idle', 'running']);
  await box.restart();
  const goOn = beside.getByRole('button', { name: /^继续：/ });
  await expect(goOn).toBeEnabled({ timeout: 30_000 });

  // Its agent cannot start in a folder that is not there.
  fs.renameSync(workdir, `${workdir}-away`);
  await goOn.click();
  await expect(beside).toContainText('没能继续');
  const again = beside.getByRole('button', { name: /^再试一次：/ });
  await expect(again).toBeEnabled();
  // It fails in the very same way: nothing about the task is any different.
  const answered = page.waitForResponse((r) => r.url().endsWith('/continue'));
  await again.click();
  await answered;
  await expect(again).toBeEnabled();

  fs.renameSync(`${workdir}-away`, workdir);
  await again.click();
  await expect(again).toHaveCount(0);
  await expect(beside).not.toContainText('没能继续');
});

test('there is one boss for all devices, and it can move', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  const box = await rig.network!.addDevice('box');
  type There = {
    id: string;
    boss_task_id?: string;
    bosses: { task_id: string; device_id: string }[];
    ways: { style: string };
  };
  const there = async () => {
    const r = await riftdCall(box.socket, 'GET', '/v1/categories');
    return (r.data as There[]).find((c) => c.id === 'work')!;
  };

  await openSettings(page, '总管');
  await expect(
    page.getByRole('group', { name: 'box', exact: true }),
  ).toBeVisible({ timeout: 20_000 });
  await give(page);
  await page
    .getByLabel('小北住在哪台设备')
    .selectOption({ label: 'desk（本机）' });
  await page.getByRole('button', { name: '让小北开始工作' }).click();
  await expect(page.locator('.head .title')).toHaveText('小北');

  // How it works is the same there, and so is who it is.
  await openSettings(page, '总管');
  await expect(page.getByText(/它住在“desk”/)).toBeVisible();
  await page.getByRole('radio', { name: /^紧跟/ }).click();
  await expect
    .poll(async () => (await there()).ways.style, { timeout: 20_000 })
    .toBe('close');
  const old = (await there()).boss_task_id;
  expect(old).toBeTruthy();
  // The device it lives on cannot be left out.
  await expect(
    page.getByRole('switch', { name: 'desk（本机）能干小北的活' }),
  ).toBeDisabled();

  await page.getByRole('button', { name: '换一个或换设备…' }).click();
  const ask = page.getByRole('alertdialog', { name: '让小北住到哪台设备？' });
  await ask.getByRole('radio', { name: /^box/ }).click();
  await ask.getByRole('button', { name: '换过去' }).click();
  await expect(page.locator('.head .title')).toHaveText('小北');
  await expect
    .poll(
      async () => {
        const c = await there();
        return c.bosses.length === 1 && c.boss_task_id !== old;
      },
      { timeout: 20_000 },
    )
    .toBe(true);
  // The one before has gone to the archive.
  await expect(taskGroup(page, '总管').locator('.boss-row')).toHaveCount(1, {
    timeout: 20_000,
  });
  await openSettings(page, '总管');
  await expect(page.getByText(/它住在“box”/)).toBeVisible({
    timeout: 20_000,
  });
  await expect(page.getByRole('radio', { name: /^紧跟/ })).toBeChecked();
});

test('the user picks which of two bosses to keep', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  // Each was started while the devices knew nothing of one another, as before there was one for all.
  const alone = await rig.network!.addDevice('box', undefined, async (d) => {
    const r = await riftdCall(d.socket, 'POST', '/v1/categories/work/boss', {});
    expect(r.status).toBe(200);
  });
  await riftdCall(rig.socket, 'POST', '/v1/categories/work/boss', {});

  await openSettings(page, '总管');
  await expect(page.getByText('有 2 个小北在工作，留哪一个？')).toBeVisible({
    timeout: 30_000,
  });
  await page.getByRole('radio', { name: /^box 上的小北/ }).click();
  await page.getByRole('button', { name: '就用 box 上的' }).click();
  await expect(page.getByText(/它住在“box”/)).toBeVisible({
    timeout: 20_000,
  });
  await expect
    .poll(
      async () => {
        const r = await riftdCall(alone.socket, 'GET', '/v1/categories');
        return (r.data as { id: string; bosses: unknown[] }[]).find(
          (c) => c.id === 'work',
        )!.bosses.length;
      },
      { timeout: 20_000 },
    )
    .toBe(1);
});

test('work is kept to the devices picked for it, and leaves them only after a yes', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  await openSettings(page, '总管');
  await give(page);
  await page
    .getByRole('switch', { name: '以后新加的设备能干小北的活' })
    .click();
  // The one device there is cannot be taken off again: that would mean any.
  const here = page.getByRole('switch', { name: 'desk（本机）能干小北的活' });
  await expect(here).toBeChecked();
  await expect(here).toBeDisabled();

  await page.getByRole('button', { name: '加一个地址' }).click();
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
    .getByRole('radiogroup', { name: '总管' })
    .getByRole('radio', { name: '阿满' })
    .click();
  await page.getByRole('button', { name: '添加项目…' }).click();
  const add = page.getByRole('alertdialog', { name: '给阿满添加项目' });
  await expect(add).toContainText('现在归小北');
  await add.getByRole('button', { name: 'proj归阿满' }).click();
  const ask = page.getByRole('alertdialog', { name: '移过去？' });
  await expect(ask).toContainText('阿满不限设备');
  await ask.getByRole('button', { name: '取消' }).click();
  const mine = page.getByRole('button', { name: '把proj移出阿满' });
  await expect(mine).toHaveCount(0);
  await page.getByRole('button', { name: '添加项目…' }).click();
  await add.getByRole('button', { name: 'proj归阿满' }).click();
  await ask.getByRole('button', { name: '移过去' }).click();
  await expect(mine).toBeVisible();
});

test('a new folder becomes a project of the boss at once', async () => {
  const rig = await launch({
    setup: (workdir) => fs.mkdirSync(path.join(path.dirname(workdir), 'site')),
  });
  close = rig.close;
  const { page } = rig;
  await openSettings(page, '总管');
  await page.getByRole('button', { name: '添加项目…' }).click();
  await page
    .getByRole('alertdialog', { name: '给小北添加项目' })
    .getByRole('button', { name: '选文件夹…' })
    .click();
  const pick = page.getByRole('dialog', { name: /上添加项目/ });
  await pick.getByRole('button', { name: 'site' }).click();
  await expect(pick.getByText('这里没有子文件夹')).toBeVisible();
  await pick.getByRole('button', { name: '添加这个文件夹' }).click();
  await expect(
    page.getByRole('button', { name: '把site移出小北' }),
  ).toBeVisible();
});

test('a boss has a face and a line on what it is for, the same on all devices', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  const box = await rig.network!.addDevice('box');
  type There = {
    name: string;
    ways: { name: string };
    avatar: { text?: string; color?: string; image?: string };
  };
  const there = async (name: string) => {
    const r = await riftdCall(box.socket, 'GET', '/v1/categories');
    return (r.data as There[]).find((c) => c.ways.name === name);
  };
  await openSettings(page, '总管');
  await page.getByRole('button', { name: '新总管' }).click();
  const form = page.getByRole('form', { name: '新总管' });
  await form.getByLabel('新总管的名字').fill('小北');
  await form.getByRole('button', { name: '建好' }).click();
  await expect(form.getByRole('alert')).toContainText('已经有叫“小北”的总管了');
  await form.getByLabel('新总管的名字').fill('小满');
  await form.getByRole('button', { name: '建好' }).click();
  await expect(page.getByRole('radio', { name: '小满' })).toBeChecked();

  await page.getByRole('button', { name: '换头像…' }).click();
  const ask = page.getByRole('alertdialog', { name: '给小满换头像' });
  await ask.getByRole('radio', { name: '表情' }).click();
  await ask.getByRole('radio', { name: '🐳' }).click();
  await ask.getByRole('radio', { name: '蓝色' }).click();
  await ask.getByRole('button', { name: '用这个' }).click();
  await expect(ask).toHaveCount(0);
  await page.getByLabel('负责什么').fill('家里的事');
  await page.getByLabel('负责什么').press('Enter');
  await expect
    .poll(() => there('小满'), { timeout: 20_000 })
    .toMatchObject({ name: '家里的事', avatar: { text: '🐳', color: 'blue' } });

  // A picture is cut to a small square, whatever its size.
  await page.getByRole('button', { name: '换头像…' }).click();
  await ask.getByRole('radio', { name: '图片' }).click();
  await ask
    .getByLabel('头像图片')
    .setInputFiles(path.join(__dirname, '../assets/icon.png'));
  await expect(ask.getByLabel('放大图片')).toBeVisible();
  await ask.getByRole('button', { name: '用这个' }).click();
  await expect(ask).toHaveCount(0);
  await expect(
    page.getByRole('group', { name: '名字和头像' }).locator('img'),
  ).toBeVisible();
  await expect
    .poll(async () => (await there('小满'))?.avatar.image?.length ?? 0, {
      timeout: 20_000,
    })
    .toBeGreaterThan(500);
});

test('the user does without a boss, and has it back as it was', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  await begin(page);
  await openSettings(page, '总管');
  await page.getByRole('radio', { name: /^紧跟/ }).click();
  await page.getByRole('button', { name: '不用它了…' }).click();
  const ask = page.getByRole('alertdialog', { name: '不用小北了？' });
  await expect(ask).toContainText('1 个项目变成没有总管');
  await ask.getByRole('button', { name: '不用它了' }).click();
  await expect(ask).toHaveCount(0);
  await expect(page.getByRole('radio', { name: '小北' })).toHaveCount(0);
  await openNewTask(page);
  await expect(taskGroup(page, '总管')).toHaveCount(0);
  await expect(page.getByRole('radiogroup', { name: '和谁聊' })).toHaveCount(0);

  await openSettings(page, '总管');
  await page.getByRole('button', { name: '再请小北回来' }).click();
  await expect(page.getByText('小北还没开始工作')).toBeVisible();
  await expect(page.getByRole('radio', { name: /^紧跟/ })).toBeChecked();
  await expect(
    page.getByRole('button', { name: '把proj移出小北' }),
  ).toBeVisible();
});

test('two bosses look after one project, and work goes back to the one that gave it', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  await begin(page);
  await openSettings(page, '总管');
  await page.getByRole('button', { name: '新总管' }).click();
  const form = page.getByRole('form', { name: '新总管' });
  await form.getByLabel('新总管的名字').fill('小答');
  await form.getByLabel('新总管负责什么').fill('答疑');
  await form.getByRole('button', { name: '建好' }).click();
  await page.getByRole('button', { name: '添加项目…' }).click();
  await page.getByRole('button', { name: '小答也负责proj' }).click();
  await expect(page.getByRole('group', { name: 'proj' })).toContainText(
    '主要归小北，一起负责',
  );
  await page.getByRole('button', { name: '让小答开始工作' }).click();
  await expect(page.locator('.head .title')).toHaveText('小答');
  await say(
    page,
    '[[rift start_task {"text":"登录是怎么做的","project":"proj"}]]',
  );
  await expect(
    page.getByRole('button', { name: '「登录是怎么做的」这一轮做完了' }),
  ).toBeVisible({ timeout: 20_000 });
  const bosses = taskGroup(page, '总管');
  await expect(bosses.locator('.boss-under .item')).toHaveCount(1);
  await bosses.locator('.boss-row .item').filter({ hasText: '小北' }).click();
  await expect(page.locator('.head .title')).toHaveText('小北');
  await expect(
    page.getByRole('button', { name: '「登录是怎么做的」这一轮做完了' }),
  ).toHaveCount(0);
});

test('a boss asks another for help, and the user reads both ways before anything is sent', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  await begin(page);
  await openSettings(page, '总管');
  // Kept to one device, so what it writes would get to others.
  await page
    .getByRole('switch', { name: '以后新加的设备能干小北的活' })
    .click();
  // The choice is there before the user ever made one.
  const mode = page.getByRole('radiogroup', { name: '小北发给阿满' });
  await expect(mode.getByRole('radio', { name: '每次问我' })).toBeChecked();
  await page.getByRole('radio', { name: '阿满' }).click();
  await page.getByRole('button', { name: '让阿满开始工作' }).click();
  await expect(page.locator('.head .title')).toHaveText('阿满');
  const bosses = taskGroup(page, '总管');
  const go = (name: string) =>
    bosses.locator('.boss-row .item').filter({ hasText: name }).click();
  await go('小北');
  await say(
    page,
    '[[rift ask_boss {"to":"阿满","text":"blog 里怎么做拖动？"}]]',
  );
  const card = page.getByRole('region', { name: '权限确认' });
  await expect(card).toContainText('想请阿满帮忙');
  await expect(card).toContainText('blog 里怎么做拖动？');
  await expect(card).toContainText('阿满不限设备，小北只在 desk 上做');
  await card.getByLabel('以后小北找阿满都不用问我').check();
  await card.getByRole('button', { name: /^发给它/ }).click();
  await expect(card).toHaveCount(0);

  await go('阿满');
  const asked = page.getByRole('button', { name: '小北请它帮忙' });
  await expect(asked).toBeVisible({ timeout: 20_000 });
  await asked.click();
  await expect(page.getByText('blog 里怎么做拖动？').first()).toBeVisible();

  await openSettings(page, '总管');
  await page.getByRole('radio', { name: '小北' }).click();
  await expect(
    page
      .getByRole('radiogroup', { name: '小北发给阿满' })
      .getByRole('radio', { name: '不用问' }),
  ).toBeChecked();
});

test('something major is asked in the conversation, the same as on the board, and begins once', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page } = rig;
  await loginWeb(page);
  await begin(page);
  // The board as another device of the user's sees it.
  const thing = async (title: string) => {
    const { data } = await riftdCall(rig.box.socket, 'GET', '/v1/todos');
    return (data as TodoList).todos.find((t) => t.title === title)!;
  };
  await say(
    page,
    '[[rift add_todo {"title":"删掉旧的登录方式","text":"老用户要重新登录一次","major":"删掉的收不回来","project":"proj"}]]',
  );
  const card = page.getByRole('article', { name: '删掉旧的登录方式' });
  await expect(card).toContainText('删掉的收不回来', { timeout: 20_000 });

  // What the boss wrote for whoever does it is there to read.
  const { id } = await thing('删掉旧的登录方式');
  await say(
    page,
    `[[rift start_task {"text":"先备份再删","todo_id":"${id}"}]]`,
  );
  await expect(card).toContainText('你批准后马上开工', { timeout: 20_000 });
  await card.getByRole('button', { name: '看交给 Agent 的完整要求' }).click();
  await expect(card).toContainText('先备份再删');

  // Going on talking folds it; it is still there when the page is opened anew.
  const yes = card.getByRole('button', { name: '批准', exact: true });
  await say(page, '先说说别的');
  await expect(yes).toHaveCount(0);
  await page.reload();
  await taskGroup(page, '总管')
    .locator('.boss-row .item')
    .filter({ hasText: '小北' })
    .click({ timeout: 30_000 });
  await expect(card).toBeVisible({ timeout: 20_000 });
  await card.getByRole('button', { name: /^删掉旧的登录方式/ }).click();
  await yes.click();
  await expect(page.getByText('你批准了，已经开始做')).toBeVisible({
    timeout: 20_000,
  });
  await expect(card).toHaveCount(0);
  await expect(
    taskGroup(page, '总管').locator('.boss-under .item'),
  ).toHaveCount(1);

  // One said no to on the board is settled here.
  await say(
    page,
    '[[rift add_todo {"title":"把数据库搬到新机器","text":"以后更快","major":"搬的时候网站会停","project":"proj"}]]',
  );
  const move = page.getByRole('article', { name: '把数据库搬到新机器' });
  await expect(move).toBeVisible({ timeout: 20_000 });
  const m = await thing('把数据库搬到新机器');
  await riftdCall(rig.box.socket, 'PATCH', `/v1/todos/${m.id}`, {
    version: m.version,
    state: 'later',
    note: '下个月再搬',
  });
  await expect(page.getByText('你没有批准，先放着：下个月再搬')).toBeVisible({
    timeout: 20_000,
  });
  await expect(move).toHaveCount(0);
});

test('the work below a boss begins with three, and one button folds the whole list', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page } = rig;
  await loginWeb(page);
  await begin(page);
  const bosses = taskGroup(page, '总管');
  const under = bosses.locator('.boss-under .item');
  for (const n of [1, 2, 3, 4]) {
    // Off the board, or each would wait for the user and none could be put behind the line.
    await say(
      page,
      `[[rift start_task {"text":"第${n}件","project":"proj","off_board":true}]]`,
    );
    await expect(
      page.getByRole('button', { name: `「第${n}件」这一轮做完了` }),
    ).toBeVisible({ timeout: 20_000 });
  }
  // The last one first, whatever they are at.
  await expect(under).toHaveText([/第4件/, /第3件/, /第2件/]);
  await say(
    page,
    '[[rift start_task {"text":"[[bash rm -rf .cache]]","project":"proj","off_board":true}]]',
  );
  await expect(under.first()).toContainText('等你批准', { timeout: 20_000 });
  for (const n of [5, 6, 7]) {
    await say(
      page,
      `[[rift start_task {"text":"第${n}件","project":"proj","off_board":true}]]`,
    );
    await expect(
      page.getByRole('button', { name: `「第${n}件」这一轮做完了` }),
    ).toBeVisible({ timeout: 20_000 });
  }
  await expect(under).toHaveText([/第7件/, /第6件/, /第5件/], {
    timeout: 20_000,
  });
  // What waits for the user is behind the line by now, which says so.
  const more = bosses.getByRole('button', { name: /查看更多，还有 5 件/ });
  await expect(more.getByLabel('有等你的')).toBeVisible();
  await more.click();
  await expect(under).toHaveCount(8);
  await expect(under.nth(3)).toContainText('等你批准');

  await page.getByRole('button', { name: '全部收起' }).click();
  await expect(under).toHaveCount(0);

  // In its project all of it is behind one line, from which it is opened without turning the page.
  await turnTo(page, '任务');
  const rows = taskGroup(page, 'proj').locator('.item');
  const line = page.getByRole('button', { name: /^总管派的 8 件/ });
  await expect(line.getByLabel('有等你的')).toBeVisible();
  await expect(rows).toHaveCount(0);
  await line.click();
  await expect(rows).toHaveCount(5);
  await page.getByRole('button', { name: '查看更多，还有 3 件' }).click();
  await expect(rows).toHaveCount(8);
  await rows.first().click();
  await expect(page.getByRole('tab', { name: /^任务/ })).toHaveAttribute(
    'aria-selected',
    'true',
  );

  // The task on screen folds away as well; its project tells where it is.
  await page.getByRole('button', { name: '全部收起' }).click();
  await expect(page.locator('.side-list .item')).toHaveCount(0);
  await expect(taskGroup(page, 'proj').locator('.sec-row.here')).toBeVisible();
  await page.reload();
  await page.getByRole('button', { name: '全部展开' }).click();
  await expect(rows).toHaveCount(5);
  await turnTo(page, '总管');
  await page.getByRole('button', { name: '全部展开' }).click();
  await expect(under).toHaveCount(3);
});

test('what a boss said that was not read is a number at its face, which goes once it is read', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page } = rig;
  await loginWeb(page);
  await begin(page);
  const bosses = taskGroup(page, '总管');
  const number = bosses.locator('.face-at .unread');
  await expect(number).toHaveCount(0);
  const { data } = await riftdCall(rig.box.socket, 'GET', '/v1/tasks');
  const { id } = (data as Task[]).find((t) => t.role === 'boss')!;
  await openNewTask(page);
  // The user writes to it from somewhere else.
  for (const n of [1, 2]) {
    await riftdCall(rig.box.socket, 'POST', `/v1/tasks/${id}/messages`, {
      text: `第${n}句`,
      client_msg_id: `m${n}`,
    });
    await expect(number).toHaveText(`${n}`);
  }
  await bosses.locator('.boss-row .item').click();
  await expect(number).toHaveCount(0);
  // Its device knows as well, and so do the other clients.
  await expect
    .poll(async () => {
      const r = await riftdCall(rig.box.socket, 'GET', '/v1/tasks');
      return (r.data as Task[]).find((t) => t.id === id)?.unread ?? 0;
    })
    .toBe(0);
});

test('each thing a boss reports has a bubble of its own, to quote alone and to go on from', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page } = rig;
  await loginWeb(page);
  await begin(page);
  const name = '排查 login SSR 白屏';
  await say(
    page,
    `[[rift start_task {"text":"${name}","project":"proj","title":"登录页白屏"}]]`,
  );
  // The line goes by the name on the board.
  await expect(
    page.getByRole('button', { name: '「登录页白屏」这一轮做完了' }),
  ).toBeVisible({ timeout: 20_000 });
  const tasks = await riftdCall(rig.box.socket, 'GET', '/v1/tasks');
  const { id } = (tasks.data as { id: string; title: string }[]).find(
    (t) => t.title === name,
  )!;

  await say(
    page,
    `两件都有结果了。\n\n## [白屏修好了](rift-task:${id})\n每次更新会清掉旧缓存。\n\n## 短信可以换（rift-task:t_0）\n便宜一半。`,
  );
  const first = page.getByRole('region', { name: '白屏修好了' });
  const second = page.getByRole('region', { name: '短信可以换' });
  // Above it stands what the user had said that led to it, and leads there; of the other nobody knows any.
  const asked = first.getByTitle('看原来的消息');
  await expect(asked).toContainText('rift start_task');
  await expect(second.getByTitle('看原来的消息')).toHaveCount(0);
  await asked.click();
  await expect(page.locator('.me.msg-flash')).toContainText('rift start_task');
  await page.getByRole('button', { name: '回到刚才的位置' }).click();
  await expect(first).toContainText('每次更新会清掉旧缓存。');
  await expect(first).not.toContainText('rift-task');
  // There is no such task.
  await expect(second.getByRole('button', { name: /^打开任务/ })).toHaveCount(
    0,
  );
  await expect(
    page.getByRole('button', { name: '引用全部' }).last(),
  ).toBeVisible();

  await second.getByRole('button', { name: '引用这一件' }).click();
  const strip = page.locator('.composer').getByRole('list', { name: '引用' });
  await expect(strip.getByRole('listitem')).toHaveCount(1);
  await expect(strip).toContainText('短信可以换');
  await expect(strip).not.toContainText('白屏修好了');
  // Nor does a quote show the number of a task, folded or in full.
  await expect(strip).not.toContainText('rift-task');
  await strip.getByRole('button', { name: /短信可以换/ }).click();
  const whole = page.getByRole('dialog', { name: '引用的内容' });
  await expect(whole).toContainText('便宜一半。');
  await expect(whole).not.toContainText('rift-task');
  await page.keyboard.press('Escape');
  await expect(whole).toHaveCount(0);

  await first.getByRole('button', { name: `打开任务「${name}」` }).click();
  await expect(page.locator('.head .title')).toHaveText(name);
});

test('a boss keeps to the models the user picked for it, and only the user lets it have more', async () => {
  const rig = await launch();
  close = rig.close;
  const { page, socket } = rig;
  for (const [name, model] of [
    ['海棠云', '海棠 Large'],
    ['青松', '青松 3'],
  ]) {
    const made = await riftdCall(socket, 'POST', '/v1/providers', {
      kind: 'api_anthropic',
      name,
      base_url: 'https://gw.example.invalid',
      models: [{ id: `${name}-1`, name: model }],
      api_key: 'sk-e2e-only',
    });
    expect(made.status).toBe(200);
  }
  await begin(page);
  await openSettings(page, '总管');
  const models = page.getByRole('region', { name: '能用哪些模型' });
  const mode = models.getByRole('radiogroup', { name: '能用的模型' });
  await expect(mode.getByRole('radio', { name: '不限制' })).toBeChecked();
  await mode.getByRole('radio', { name: '只用选中的' }).click();
  // It begins with what the boss uses itself, which cannot go.
  const login = models.getByRole('switch', {
    name: '小北能用Claude Code 登录的账号',
  });
  await expect(login).toBeChecked();
  await expect(login).toBeDisabled();
  await expect(models).toContainText('内容发给 Anthropic');
  const pine = models.getByRole('switch', { name: '小北能用青松' });
  await expect(pine).not.toBeChecked();

  // What is outside is not begun, and the user reads why.
  const shut = () => page.getByRole('button', { name: '关闭设置' }).click();
  await shut();
  await taskGroup(page, '总管')
    .locator('.boss-row .item')
    .filter({ hasText: '小北' })
    .click();
  await say(
    page,
    '[[rift start_task {"text":"写一版说明","project":"proj","model":"青松 3","off_board":true}]]',
  );
  const line = page.getByRole('alert', { name: /没派出去/ });
  await expect(line).toContainText('没派出去：青松不在小北的名单里', {
    timeout: 20_000,
  });
  await expect(line).toContainText('什么都没发给它');
  const tasks = async () =>
    ((await riftdCall(socket, 'GET', '/v1/tasks')).data as Task[]).filter(
      (t) => t.parent_task_id,
    );
  expect(await tasks()).toHaveLength(0);

  // Letting it have more takes a yes that says where things go.
  await line.getByRole('button', { name: '去改名单' }).click();
  await pine.click();
  const ask = page.getByRole('alertdialog', { name: '让小北也能用青松？' });
  await expect(ask).toContainText('对话、代码和图片发给青松');
  await expect(ask).toContainText('proj');
  await ask.getByRole('button', { name: '先不开' }).click();
  await expect(pine).not.toBeChecked();
  const haitang = models.getByRole('switch', { name: '小北能用海棠云' });
  await haitang.click();
  await page
    .getByRole('alertdialog')
    .getByRole('button', { name: '打开海棠云' })
    .click();
  await expect(haitang).toBeChecked();

  // In what it gives away the others are there, with the reason they cannot be had.
  await page
    .getByLabel('派出去默认用哪个模型')
    .selectOption({ label: '海棠 Large' });
  await shut();
  await taskGroup(page, '总管')
    .locator('.boss-row .item')
    .filter({ hasText: '小北' })
    .click();
  await say(
    page,
    '[[rift start_task {"text":"写好说明","project":"proj","off_board":true}]]',
  );
  await expect.poll(async () => (await tasks()).length).toBe(1);
  const [work] = await tasks();
  expect(work.model).toBe('海棠云-1');
  await page
    .getByRole('button', { name: /写好说明/ })
    .first()
    .click();
  await expect(page.locator('.head .title')).toContainText('写好说明');
  await page.getByRole('button', { name: 'Agent 和模型' }).click();
  const menu = page.getByRole('menu', { name: 'Agent 和模型' });
  await expect(menu.getByRole('group', { name: '青松' })).toContainText(
    '不在小北的名单里',
  );
  await menu
    .getByRole('menuitemradio', { name: '青松 3' })
    .click({ force: true });
  await expect(menu).toContainText('可以自己新开一个，不受名单限制');
  await expect(menu.getByRole('button', { name: '去改名单' })).toBeVisible();
  await page.keyboard.press('Escape');

  // Taken away again, what is on it stops there.
  await openSettings(page, '总管');
  await haitang.click();
  await expect(haitang).not.toBeChecked();
  await shut();
  await page
    .getByRole('button', { name: /写好说明/ })
    .first()
    .click();
  await expect(
    page.getByRole('alert', { name: '停下了：海棠云不在小北的名单里' }),
  ).toBeVisible();
});

test('what a boss gives away while there is no room waits in line, begins by itself, and stands still when it cannot', async () => {
  const rig = await launch();
  close = rig.close;
  const { page, socket } = rig;
  await begin(page);
  const ways = await riftdCall(socket, 'PUT', '/v1/categories/work', {
    ways: { hands: 1 },
  });
  expect(ways.status).toBe(200);
  const jobs = [
    ['写导出', '[[slow 600000]]'],
    ['会员年付', '[[slow 600000]]'],
    ['换短信', "[[broken You've hit your limit · resets 3pm (UTC)]]"],
    ['客服入口', '[[slow 600000]]'],
  ].map(([title, text]) => ['start_task', { title, text, project: 'proj' }]);
  await say(page, `[[rifts ${JSON.stringify(jobs)}]]`);
  await expect(page.getByRole('region', { name: '派出去的' })).toContainText(
    '派出去 1 件，3 件在排队：写导出、会员年付、换短信、客服入口',
    { timeout: 20_000 },
  );

  await page.getByRole('button', { name: /^任务板/ }).click();
  const board = page.getByRole('main', { name: '任务板' });
  await board.getByRole('radio', { name: '卡片' }).click();
  await expect(board).toContainText('同时 1 / 1 件在做，3 件在排队');
  const now = board.getByRole('region', { name: '正在做' });
  const line = board.getByRole('region', { name: '排队中' });
  await expect(now.getByRole('heading')).toContainText('1 / 1');
  const waiting = line.locator('article b');
  await expect(waiting).toHaveText(['会员年付', '换短信', '客服入口']);
  await expect(line.locator('article').first()).toContainText('下一个开始');
  const move = async (title: string, act: string) => {
    await line.getByRole('button', { name: `更多：${title}` }).click();
    await page.getByRole('menuitem', { name: act }).click();
  };
  await move('换短信', '排到最前');
  await expect(waiting).toHaveText(['换短信', '会员年付', '客服入口']);
  await move('会员年付', '往后挪一个');
  await expect(waiting).toHaveText(['换短信', '客服入口', '会员年付']);
  await move('会员年付', '取消排队');
  await expect(waiting).toHaveText(['换短信', '客服入口']);
  await expect(board.getByRole('region', { name: '接下来' })).toContainText(
    '取消了排队，要求还留着',
  );

  // There is room: the next one begins, finds its account empty, and what is behind it is spared.
  const list = (await riftdCall(socket, 'GET', '/v1/todos')).data as TodoList;
  const { task_id } = list.todos.find((t) => t.title === '写导出')!;
  await riftdCall(socket, 'POST', `/v1/tasks/${task_id}/interrupt`, {});
  const card = board.getByRole('region', { name: /^排队先停下了/ });
  await expect(card).toContainText('Claude 的额度用完', { timeout: 20_000 });
  await expect(card).toContainText('1 件还排着，要求都在');
  await expect(waiting).toHaveText(['客服入口']);
  await expect(line).toContainText('等你点「接着开始」');
  await expect
    .poll(() => rig.notes().map((n) => `${n.title}：${n.body}`))
    .toContain('排队先停下了：Claude 的额度用完。打开 Rift 可以接着开始');
  await card.getByRole('button', { name: '接着开始' }).click();
  await expect(card).toHaveCount(0);
  await expect(now).toContainText('客服入口', { timeout: 20_000 });
  await expect(line).toHaveCount(0);
});
