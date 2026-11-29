# pingboard

[English](README.md)

**轻量的 HTTP 可用性与延迟监控工具。** 用一个 YAML 文件描述要监控的接口，可以单次检查（适合 CI 或 cron），也可以持续运行；结果保存为普通的 JSONL 文件，并能导出单文件 HTML 状态页、JSON 或 Markdown 表格。

## 功能

- 一个 YAML 文件配置所有目标，支持全局 `defaults` 和逐个覆盖，未知字段会直接报错
- 断言：允许的状态码、响应体必须包含的字符串、延迟上限（超出标记为 slow）
- 有并发上限的并行检查，每个目标独立的检查间隔
- 状态：`up` / `degraded` / `down` / `unknown`
- 统计：可用率、最小 / 平均 / p50 / p95 / p99 延迟、连续失败次数
- 输出：终端表格、JSON、Markdown、自带暗色模式的 HTML 状态页
- `check` 有目标宕机时退出码为 1，方便在 CI 中使用

## 安装

```bash
go install github.com/ziyiyang2000/pingboard/cmd/pingboard@latest
```

也可以从 [Releases](https://github.com/ziyiyang2000/pingboard/releases) 下载 Linux / macOS / Windows 预编译二进制。

## 使用

```bash
pingboard validate -c examples/pingboard.yaml
pingboard check -c examples/pingboard.yaml
pingboard run -c examples/pingboard.yaml --history history.jsonl --html status.html
pingboard report --history history.jsonl --format markdown
pingboard compact --history history.jsonl --keep 168h
```

完整的配置说明、示例输出和架构图见 [英文 README](README.md)。

## 许可证

MIT
