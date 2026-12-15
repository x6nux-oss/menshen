# 性能与成本测量

在仓库根目录运行[基线脚本](../scripts/perf-baseline.sh)。它使用合成 SQLite 数据和本地模拟上游，图片预处理需要 [Python 依赖](../internal/localvision/requirements.txt)。

```bash
./scripts/perf-baseline.sh
MENSHEN_PERF_ROWS=50000 MENSHEN_PERF_ITERS=10 ./scripts/perf-baseline.sh
```

在同一机器和相近负载下比较结果，优先看同一进程前后的耗时比例。次管流水、模糊搜索与深分页对数据量敏感，应选择接近实际规模的样本。

2026-11-24 的合成实验中，把采信线从 95 降到 90，模拟成本降低约 22%，漏判率从 0 升至 10.7%。该结果取决于人为设置的初判误差。调整阈值前，结合真实回放、误判与漏判样本评估。上游延迟、限额和实际账单需在部署环境观察，见[运维](operations.md)。

在备有[本地模型](local-models.md)的机器上可单独测真实推理耗时。识别质量还需用代表性图片复核。

```bash
MENSHEN_PERF=1 MENSHEN_LOCAL_MODELS_TEST_DIR=/path/to/models \
  go test ./internal/localvision -run TestPerfRealOfflineModels -v -count=1
```
