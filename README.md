# 决策 0295（总管先看要紧的）用的测试脚本，临时

没有工作流，推这个分支不会跑检查。都在要测的工作区根目录用。

- `mutate.py`：逐条改坏规则，看测试抓不抓得到。拷到仓库根，用 `pushyml.sh <名字> new.yml` 推到 `tmp/less-<名字>`，推完删掉拷过去的那份。
- `zz_measure_test.go`、`zz_gist_test.go`：量大小，拷到 `internal/tasks/`；`zzreport.md` 拷到 `internal/tasks/testdata/`。`base.sh` 在旧代码（3178a390）上量同一份。
- `mix/`：0.1.7 至 0.1.10 的混用，`mix_less_test.go.txt` 是这一件的，其余和 0.1.11 第一批的一样；`ci.yml` 只列有关的组。
