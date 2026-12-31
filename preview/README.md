# 看“总管少汇报”界面的工具

按剧本回话的假 Claude Code，加一套用完就删的后台，照画板把一段总管的对话真的走一遍，再截图。里面的人名、项目、密码都是假的。不联网，不用登录 Claude。

## 放哪

解到要看的那份 Rift 源码的 `bin/` 下（`bin/` 不进 git）：

    git fetch origin tmp/preview-0.1.10
    mkdir -p bin && git archive FETCH_HEAD preview | tar x -C bin
    make setup-desktop

需要 go、node、python3、curl。截图用 Playwright 的 Chromium：`cd desktop && npx playwright install chromium`。脚本在 macOS 上用过；Linux 上按同样的命令写，没有试过。

## 起后台，走一遍

    bin/preview/build.sh            # 编网页版、rift-server、riftd、假 Claude Code，放进 out/
    bin/preview/backend.sh          # 起后台，打印地址和登录名、密码
    python3 bin/preview/play.py     # 照画板走一遍，每一轮打印它怎么告诉用户
    node bin/preview/web.cjs        # 电脑截图，进 out/shots；LOOKS="light dark" 只截几种
    bin/preview/backend.sh down     # 停掉并删数据

`play.py` 正常时依次打印：`-`、五个 `progress`、`ready`、`-`、`progress`、`decide`、`stuck`、`failed`、`progress`。

看“最近 5 条”“更早的”“还有 4 件”，换一段：

    bin/preview/backend.sh && python3 bin/preview/many.py && bin/preview/yesterday.sh
    node bin/preview/many.cjs       # 进 out/shots-many

`yesterday.sh` 把前几条改成昨天的，只动这套临时数据。两段对话不能在同一套后台里先后走，先重跑 `backend.sh`。

端口默认 18991，数据在 `/tmp/rift-preview`，用 `PREVIEW_PORT`、`PREVIEW_DATA` 改。`backend.sh` 每次都会删掉整个 `PREVIEW_DATA`，别指到有用的文件夹。

## 安卓

自己起一台模拟器，装测试包（`wang.jinglu.rift.test`）：

    export SERIAL=emulator-5690 APK=/路径/测试包.apk
    adb -s $SERIAL install -r $APK
    . bin/preview/a.sh && mine && signin     # mine 核对装着的就是这个包
    LOOKS="light dark big huge tiny fold folddarkbig" bin/preview/tour.sh      # play.py 之后
    bin/preview/tour-many.sh                                                  # many.py 之后

- `tour.sh` 会改模拟器的窗口大小、字号和深浅色，最后改回来。截图进 `out/shots-phone`。
- `tiny` 里滑动会碰到输入框、弹出键盘，点不到那几行，要手动滑。`land` 没用：手机版不跟着横过来。
- 看通知：在应用里打开“任务通知”和“后台保持连接”，退到桌面，依次跑 `PART=1`、`PART=2`、`PART=3` 的 `python3 bin/preview/notes.py`（在 `play.py` 之后）。1 是回你的话，会响；2 是进展，不响；3 是要你定，会响。

## 剧本怎么写

`play.py` 里 `on(认哪几个字, 说什么, 用哪些工具, 等哪个开关)`：开头加 `^` 是整句以它开头。`work` 是派出去的任务，等 `result` 放行才做完，所以每一轮的先后是定的。
