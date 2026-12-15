(function () {
  var a = (window.ryugiProps || {}).appearance;
  if (a) document.documentElement.setAttribute('data-appearance', a);
  var side = document.querySelector('aside.side');
  if (!side) return;
  var active = side.getAttribute('data-active') || '';
  var empty = side.hasAttribute('data-empty');
  function item(id, ic, t, s, time, cls) {
    return '<div class="item ' + (cls || '') + (id === active ? ' on' : '') + '"><span class="ic ' + (ic.c || '') + '">' + ic.h + '</span><div style="min-width:0"><div class="t">' + t + '</div>' + (s ? '<div class="s">' + s + '</div>' : '') + '</div><span class="time">' + time + '</span></div>';
  }
  function foot(id, ic, t) {
    return '<div class="foot-row"' + (active === id ? ' style="background:var(--color-fill);border-radius:8px;color:var(--color-text)"' : '') + '><ryugi-icon name="' + ic + '" size="15"></ryugi-icon>' + t + '</div>';
  }
  var aw = { h: '<i class="aw"></i>' }, sp = { h: '<span class="spin"></span>' };
  var ok = { c: 'done', h: '<ryugi-icon name="check" size="14"></ryugi-icon>' }, er = { c: 'err', h: '<ryugi-icon name="circle-alert" size="14"></ryugi-icon>' };
  // Two levels as in Cindy: device, then working directory; a folded group shows how many tasks wait for you.
  function dev(name, open, wait) {
    return '<div class="sec" style="color:var(--color-text-secondary)"><ryugi-icon name="chevron-' + (open ? 'down' : 'right') + '" size="12"></ryugi-icon>' + name + (!open && wait ? '<span class="tnum" style="margin-left:auto;padding:0 5px;border-radius:8px;background:var(--color-awaiting);color:#fff">' + wait + '</span>' : '') + '</div>';
  }
  function dir(name, path, open, wait) {
    return '<div class="sec" title="' + path + '" style="padding-top:8px;padding-left:18px;font-weight:500"><ryugi-icon name="chevron-' + (open ? 'down' : 'right') + '" size="12"></ryugi-icon>' + name + (!open && wait ? '<span class="tnum" style="margin-left:auto;padding:0 5px;border-radius:8px;background:var(--color-awaiting);color:#fff">' + wait + '</span>' : '') + '</div>';
  }
  var list = empty
    ? '<div class="sec">还没有任务</div><div style="padding:4px 8px;font:400 12px/18px var(--font-body);color:var(--color-text-tertiary)">新建的任务会按设备和工作目录排在这里</div>'
    : dev('本机', true) +
      dir('rift', '/Users/jinglu/code/rift', true) +
      item('replay', aw, '修复断线重连后事件重复推送', '等你批准命令', '刚刚') +
      item('systemd', ok, '给 riftd 加 systemd 服务文件', '', '11:40', 'muted') +
      item('seq', ok, 'SQLite 事件表加递增序号', '', '08:31', 'muted') +
      dir('rift-flutter', '/Users/jinglu/code/rift-flutter', true) +
      item('tsnet', sp, 'Flutter 端接入 tsnet 登录', 'agy', '6 分钟') +
      dev('gpu-box', true) +
      dir('rift', '/home/jinglu/rift', true) +
      item('nightly', sp, '排查 nightly 构建失败', '额度 mbp', '23 分钟') +
      item('events', ok, '整理 stream-json 事件类型', '', '10:05', 'muted') +
      dev('dev-sg', false, 1);
  var mini = empty
    ? '<span><i class="nd"></i>mom-pc</span><span><i class="nd"></i>gpu-box</span><span><i class="nd"></i>mbp</span>'
    : '<span><i class="nd"></i>mbp</span><span><i class="nd"></i>gpu-box</span><span><i class="nd"></i>dev-sg</span><span><i class="nd off"></i>home-nas</span><span><i class="nd"></i>lin-mbp</span>';
  side.innerHTML =
    '<div class="lights"><i></i><i></i><i></i></div>' +
    '<div class="side-top">' +
      '<div class="new-btn"><ryugi-icon name="plus" size="16"></ryugi-icon>新建任务<kbd>⌘N</kbd></div>' +
      '<div class="search"><ryugi-icon name="search" size="14"></ryugi-icon>搜索任务<span style="margin-left:auto" class="kbd">⌘K</span></div>' +
    '</div>' +
    '<div class="side-list">' + list + '</div>' +
    '<div class="side-foot">' +
      '<div class="nodes-mini">' + mini + '</div>' +
      foot('settings', 'settings', '设置') +
    '</div>';
})();
