set -e
cp "$(git rev-parse --git-path index)" /tmp/zzci/index
export GIT_INDEX_FILE=/tmp/zzci/index
git add -A
B=$(git hash-object -w /tmp/zzci/ci2.yml)
git update-index --cacheinfo 100644,$B,.github/workflows/ci.yml
git rm -q --cached --ignore-unmatch internal/tasks/zz_measure_test.go
C=$(git commit-tree $(git write-tree) -p HEAD -m "tmp: 清理提速的对比测试")
git push -q -f origin $C:refs/heads/tmp/cleanup-speed
echo $C
