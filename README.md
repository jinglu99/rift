# 0.1.10 最后一整套要用的脚本

只有测试脚本，没有密钥和真实数据。这个分支没有工作流，推上来不会跑检查；用完可以删。先把它取到仓库外面的目录里：

    git fetch origin tmp/handover-0.1.10
    mkdir -p <目录> && git archive FETCH_HEAD | tar -x -C <目录>

## 新旧版本混用（0.1.6 至 0.1.9）

在要测的提交的工作区里（没有别的改动）运行 `bash <目录>/mix/push.sh nine-mix`。它把工作区加上这些测试推到 `tmp/nine-mix`，由 GitHub 跑，本机不编译。它会打印提交号，再用 `bash <目录>/waitsha.sh tmp/nine-mix <提交号>` 等结果。

- `ci.yml` 的清单由各件的清单合并而成，合并后的这份还没有整套跑过。只想跑几组，改 `run:` 那一行。
- `mix_waits_test.go.txt` 必须用这里的。它按 0291 改过（总管的话约 10 秒送到），旧的那份断言“至少等 100 秒”，在 0.1.10 上一定不过，那不是产品问题。
- 任务板和“看过就收走”的几组（TestMixSettled、TestMixRead）没有列 0.1.9。

## 只跑几条后台单测

`bash <目录>/push-unit.sh <名字> '<测试的正则>'`，推到 `tmp/<名字>`，跑 `internal/tasks` 里对得上的，每条 3 遍。

## 出包核对、安装和退回

测试包由 dev-build 工作流在推送 dev 后生成，放在 `dev-build` 页面。

1. `bash release/dl.sh release/pkg` 下载，并按 GitHub 的校验和核对。注意它会先清空那个目录。
2. 写 `release/digests.txt`：第一行是 40 位提交号，下面每行是 `校验和`、两个空格、`文件名`，取自 `gh release view dev-build --json assets`，不要取自下载到的文件。
3. `python3 -I release/verify16.py <40 位提交号>` 核对校验和，以及程序里带的提交号。
4. `python3 -I release/apksig.py <apk>...` 核对安卓签名；和上一个测试包的证书比，要一样。
5. 把提交号和 macOS 包的校验和填进 `release/install.sh` 开头。`DB=27` 是数据库版本，有升级时要改。
6. 安装退回演练（只能在 Apple 芯片的 Mac 上）：`bash release/rehearse16.sh <0.1.9 测试版 zip> <放假 claude 的目录>`。它在自己的临时主目录里装、退回、连数据退回，再试一个坏包，不碰装着的 Rift。假 claude 用 `go build -o <目录>/claude ./test/fake-agents/fakeclaude` 编。
7. 安卓盖装后登录还在：`bash release/安卓登录演练.sh <0.1.9 测试 apk> <新 apk>`。要有 Android 模拟器，里面写的模拟器名字是 `riftlab`，换成自己的；它起一个临时服务端和一次性账号，最后会关掉它自己开的模拟器。

0.1.9 的测试包在 dev-build 页面上已经被新的盖掉，要从提交 270c22de 重新打（`RIFT_APP_VARIANT=test`）。安卓的旧包必须用同一把测试密钥签，否则盖装不上。
