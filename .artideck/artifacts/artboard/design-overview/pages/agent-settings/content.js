(function () {
  var a = (window.ryugiProps || {}).appearance;
  if (a) document.documentElement.setAttribute('data-appearance', a);
  var I = function (n, s) { return '<ryugi-icon name="' + n + '" size="' + (s || 16) + '"></ryugi-icon>'; };
  var tg = function (on) { return '<span class="tg' + (on ? ' on' : '') + '" role="switch" aria-checked="' + on + '"></span>'; };
  var cb = function (on, t) { return '<div class="cbx ' + (on ? 'on' : 'off') + '"><i>' + (on ? I('check', 10) : '') + '</i>' + t + '</div>'; };
  var item = function (ic, t, d, r, off) { return '<div class="gr' + (off ? ' off' : '') + '"><span class="ki">' + I(ic, 15) + '</span><div class="grow"><div class="t">' + t + '</div><div class="d">' + d + '</div></div><div class="r">' + r + '</div></div>'; };
  window.deviceSel = '<span class="dsel"><span class="k">设备</span>' + I('laptop', 14) + '这台电脑' + I('chevron-down', 13) + '</span>';

  var h = '';
  h += '<div class="gh">模型<span class="sc">跟着账号走，你所有的设备都一样</span></div>';
  h += '<div class="grp">';
  h += '<div class="gr"><span class="lab">默认模型</span><span class="sel"><span>Sonnet 4.6 <span class="k">· 设备上登录的账号</span></span>' + I('chevron-down', 14) + '</span><span class="d" style="margin-left:auto">新建任务没选过时用它</span></div>';
  h += '<div class="gr"><span class="lab">默认推理强度</span><span class="seg"><span class="on">默认</span><span>低</span><span>中</span><span>高</span><span>很高</span><span>最高</span></span></div>';
  h += '<div class="gr stack"><div style="display:flex;align-items:center"><span class="lab">菜单里显示</span><span class="d" style="margin-left:auto">取消勾选的模型不出现在输入框的模型菜单里</span></div><div class="vis">'
    + '<div><div class="vg">设备上登录的账号</div>' + cb(true, 'Opus 4.7') + cb(true, 'Sonnet 4.6') + cb(false, 'Haiku 4.5') + '</div>'
    + '<div><div class="vg">公司 API</div>' + cb(true, 'glm-5') + cb(false, 'kimi-k2') + '</div>'
    + '<div><div class="vg">本地 Ollama</div>' + cb(true, 'qwen3-coder') + '</div>'
    + '</div></div>';
  h += '</div>';

  h += '<div class="gh">启动环境<span class="sc">只在这台电脑上生效</span></div>';
  h += '<div class="grp"><div class="gr stack"><div class="d">每次启动 Claude Code 前先运行这段脚本，比如设置网络代理。被分享的用户在这台设备上跑任务也会用它，但看不到内容。</div>'
    + '<div class="ta">export HTTPS_PROXY=http://127.0.0.1:7890\nexport NO_PROXY=localhost,127.0.0.1</div>'
    + '<div class="row"><span class="sbtn">' + I('play', 12) + '测试</span><span class="ok">' + I('check', 12) + '通过 · 新增 2 个环境变量</span><span class="lnk push">3 个项目单独设置了启动环境' + I('chevron-right', 12) + '</span></div></div></div>';

  h += '<div class="gh">技能<span class="sc">这台电脑上的库，Claude Code 和 Antigravity 共用；开关只管 Claude Code</span><span class="acts"><span class="sbtn">' + I('scan-search', 12) + '扫描本机</span><span class="sbtn">' + I('download', 12) + '从其他设备导入…</span></span></div>';
  h += '<div class="grp">'
    + item('layers', '也加载 Claude Code 自己装的技能和 MCP', '关闭时只加载下面启用的和项目里自带的。本机 Claude Code 装了 13 个插件', tg(false))
    + item('sparkles', 'bytedance-feishu', '飞书文档、日历、消息 · 链接 <span class="mono2">~/.claude/skills/bytedance-feishu</span>', '<span class="tag">Antigravity 也启用</span>' + tg(true))
    + item('sparkles', 'brainstorming', '动手前先把需求问清楚 · 链接 Claude Code 插件 superpowers', tg(true))
    + item('sparkles', 'meego', '查询和更新 Meego 工作项 · 复制自 Astra', '<span class="tag">Antigravity 启用</span>' + tg(false), true)
    + '</div>';

  h += '<div class="gh">MCP<span class="sc">同一个库</span><span class="acts"><span class="sbtn">' + I('plus', 12) + '添加…</span></span></div>';
  h += '<div class="grp">'
    + item('plug', 'context7', 'stdio · <span class="mono2">npx @upstash/context7-mcp</span> · 链接 <span class="mono2">~/.claude.json</span>', tg(true))
    + item('plug', 'feishu-mcp', 'http · 2 个请求头 · 复制自 Astra', '<span class="tag">Antigravity 也启用</span>' + tg(true))
    + '</div>';

  var el = document.getElementById('agent-body');
  if (el) el.innerHTML = h;
  document.querySelectorAll('.devslot').forEach(function (n) { n.outerHTML = window.deviceSel; });
})();
