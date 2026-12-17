(function () {
  var el = document.querySelector('aside.snav');
  if (!el) return;
  var on = el.getAttribute('data-on') || 'devices';
  var items = [
    { id: 'general', icon: 'sliders-horizontal', label: '通用' },
    { id: 'projects', icon: 'folder', label: '项目' },
    { id: 'devices', icon: 'monitor', label: '设备', meta: '2 台在线' },
    { id: 'profiles', icon: 'bot', label: 'Agent 配置' },
    { id: 'providers', icon: 'plug', label: '模型供应商' },
    { sep: true },
    { id: 'account', icon: 'circle-user', label: '账号' },
    { id: 'users', icon: 'users', label: '用户' },
    { sep: true },
    { id: 'about', icon: 'info', label: '关于' }
  ];
  var list = items.map(function (it) {
    if (it.sep) return '<div class="snav-sep"></div>';
    return '<div class="snav-i' + (it.id === on ? ' on' : '') + '">'
      + '<ryugi-icon name="' + it.icon + '" size="15"></ryugi-icon>'
      + '<span>' + it.label + '</span>'
      + (it.meta ? '<span class="m">' + it.meta + '</span>' : '')
      + '</div>';
  }).join('');
  el.innerHTML = ''
    + '<div class="lights"><i></i><i></i><i></i></div>'
    + '<div class="snav-back"><ryugi-icon name="arrow-left" size="14"></ryugi-icon><span>返回任务</span></div>'
    + '<div class="snav-h">设置</div>'
    + '<div class="snav-find"><ryugi-icon name="search" size="13"></ryugi-icon><span>搜索设置</span></div>'
    + '<nav class="snav-list">' + list + '</nav>'
    + '<div class="snav-foot">⌘, 打开设置 · Esc 返回</div>';
})();
