// Draws the settings sidebar every provider board shares, with 模型供应商 selected.
document.querySelectorAll('aside.snav[data-nav]').forEach((el) => {
  const items = [
    ['sliders-horizontal', '通用', ''],
    ['folder', '项目', ''],
    ['monitor-smartphone', '设备', '3 台在线'],
    ['cpu', '模型供应商', '3 个'],
    null,
    ['circle-user-round', '账号', ''],
    ['users', '用户', '管理员'],
    null,
    ['info', '关于', ''],
  ];
  el.innerHTML =
    '<div class="lights"><i></i><i></i><i></i></div>' +
    '<div class="back"><ryugi-icon name="arrow-left" size="15"></ryugi-icon><span>返回任务</span></div>' +
    '<div class="nh">设置</div><nav class="nlist">' +
    items
      .map((it) =>
        it
          ? `<div class="ni${it[1] === '模型供应商' ? ' on' : ''}"><ryugi-icon name="${it[0]}" size="16"></ryugi-icon><span>${it[1]}</span>${it[2] ? `<span class="m">${it[2]}</span>` : ''}</div>`
          : '<div class="nsep"></div>',
      )
      .join('') +
    '</nav><div class="nfoot">⌘, 打开设置 · Esc 返回</div>';
});
