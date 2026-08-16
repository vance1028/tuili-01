# tuili - 大模型推理服务调度台账

`tuili` 是一个大模型推理服务的调度台账后端与命令行工具。注册表里放模型和它们发布的
版本;推理节点提供以显存为单位的槽位;租户按版本发请求,并按请求搬动的 token 计费。
服务为每个请求挑节点、计量真正产出的 token、给租户记账、把一天切成计费窗口,并把账本
导出成报表。

命令行打印的账本与 HTTP API 提供的是同一份数据。

## 构建与运行

```sh
go build ./...
go vet ./...
go test ./...

go run ./cmd/tuili overview
go run ./cmd/tuili serve -addr 127.0.0.1:8810
```

## 子命令

| 子命令 | 作用 |
| --- | --- |
| `overview` | 一屏看完整个服务 |
| `models` | 模型注册表 |
| `versions` | 已发布版本(`-model` 可限定模型) |
| `nodes` | 推理节点 |
| `zones` | 按机房汇总 |
| `tenants` | 租户与额度用量 |
| `requests` | 请求台账(`-tenant` / `-version` 可限定) |
| `queue` | 仍在途的请求 |
| `windows` | 一天切成的计费窗口 |
| `day` | 当天合计 |
| `codes` | 各失败码出现次数 |
| `pages` | 分页翻请求台账(`-page` / `-size`) |
| `run` | 跑一条排队的请求(`-request` / `-budget`) |
| `export` | 把报表写到标准输出(`-report`) |
| `serve` | 启动 HTTP API(`-addr`) |
| `version` / `help` | 版本与帮助 |

## HTTP 路由

只读:

| 方法 | 路径 |
| --- | --- |
| GET | `/healthz` |
| GET | `/api/models`、`/api/models/{id}` |
| GET | `/api/versions`(`?model_id=` `?state=` `?precision=` `?serving=1`)、`/api/versions/{id}` |
| GET | `/api/nodes`(`?zone=` `?state=` `?ready=1`)、`/api/nodes/{id}` |
| GET | `/api/tenants`、`/api/tenants/{id}` |
| GET | `/api/requests`(`?tenant_id=` `?version_id=` `?node_id=` `?state=` `?open=1` `?page=` `?size=`)、`/api/requests/{id}` |
| GET | `/api/windows`、`/api/windows/{stamp}` |
| GET | `/api/report/overview` `versions` `nodes` `zones` `tenants` `codes` `day` |
| GET | `/api/report/export/{report}` |

写入(需要 `X-Operator` 头):

| 方法 | 路径 | 作用 |
| --- | --- | --- |
| POST | `/api/versions/{id}/state` | 上线、灰度或下线一个版本 |
| POST | `/api/nodes/{id}/state` | 改变节点状态 |
| POST | `/api/requests` | 受理一条推理请求 |
| POST | `/api/requests/{id}/run` | 在给定预算内跑一条请求 |
| POST | `/api/requests/{id}/refuse` | 拒绝一条请求 |

缺少 `X-Operator` 头时返回 400 与 `BAD_REQUEST`。请求跑到一半被预算掐断时返回
207,响应体里带 `code` 与 `detail`。

```sh
curl -s localhost:8810/api/report/overview
curl -s 'localhost:8810/api/requests?page=3&size=4'
curl -s localhost:8810/api/report/export/requests
curl -s -X POST localhost:8810/api/requests -H 'X-Operator: ops-1' \
  -H 'Content-Type: application/json' \
  -d '{"tenant_id":"T-001","version_id":"V-0001","prompt_tokens":300,"new_tokens":120}'
curl -s -X POST localhost:8810/api/requests/Q-00009/run -H 'X-Operator: ops-1' \
  -H 'Content-Type: application/json' -d '{"budget_ms":50}'
```

## 包结构

| 包 | 职责 |
| --- | --- |
| `internal/errs` | 错误码、哨兵与 `Wrap`,以及按码归类的辅助函数 |
| `internal/model` | 模型、版本、节点、租户、请求等领域类型与时刻工具 |
| `internal/store` | 内存仓储,按标识符排序返回,读写都是拷贝 |
| `internal/window` | 把一天切成计费窗口,并把请求归入窗口 |
| `internal/page` | 把长列表切成控制台要的页 |
| `internal/quota` | 租户 token 额度与记账 |
| `internal/serve` | 逐 token 应答请求,每次运行有自己的时间预算 |
| `internal/export` | 经带缓冲的写入器把报表写进 sink |
| `internal/report` | 汇总成总览与各类报表 |
| `internal/api` | HTTP 路由与视图 |
| `internal/seed` | 演示数据集 |
| `cmd/tuili` | 命令行与 `serve` 入口 |

## 演示数据集

`internal/seed` 载入 2026-08-16 14:30 这一刻的账本:4 个模型、6 个版本(5 个在线含 1 个
灰度、1 个已下线;精度从 BF16 到 INT4 量化,上下文 512 到 65536)、6 个节点(4 个就绪,
其中 N-04 已满、N-03 腾空中、N-05 离线;共 400 GiB 显存已用 154 GiB、空闲 35 槽)、
4 个租户(额度合计 334000 token,试用租户只有 4000)、10 条请求(7 条已完成、1 条排队、
1 条推理中、1 条因额度耗尽被拒),提示词 17264 token、产出 2904 token。

请求 Q-00001、Q-00004、Q-00007 的时刻**正好落在计费窗口开启的那一瞬**,而且它们的时刻
是从带 `+08:00` 偏移的文本解析出来的,不是就地构造的。

## 容器

```sh
docker build --platform linux/amd64 --target verify -t tuili-verify .
docker build --platform linux/amd64 --target runtime -t tuili .
docker run --rm tuili overview
docker run --rm -p 8810:8810 tuili serve -addr 0.0.0.0:8810
```

`verify` 阶段跑 `gofmt` 检查、`go vet ./...` 与 `go test ./...`;`runtime` 阶段是一个
`scratch` 镜像,只有静态链接的二进制,以非 root 身份运行。
