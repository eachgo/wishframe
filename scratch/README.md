# scratch/ — 本地试验产物（不进版本控制）

这里放临时试用、试验、导出的原型与截图，例如：

```
scratch/ticket-desk.wfp          随手 `wf new` 出来的原型
scratch/ticket-desk.json         导出的单文件 JSON
scratch/2026-01-02-tour.wfp      某次演示用的稿子
```

`.gitignore` 只放行本文件（`!/scratch/README.md`），其余内容一律忽略，
因此这里怎么折腾都不会污染 `git status`。

需要长期保存的示例请放进 `testdata/`（会被提交，并用于测试），
设计结论写进 `doc/`。
