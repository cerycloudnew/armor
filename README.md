# cerycloud.armor（破甲控制台插件）

[CeryRouter](https://github.com/cerycloudnew/CeryRouter) 的破甲管理插件（插件 ID `cerycloud.armor`）。宿主仓库本体不包含任何破甲代码；本插件负责破甲相关资产的独立管理与验证：

- **破甲正文的版本管理**：内置正文兜底、上传新版、按版本回退、历史版本列表。
- **判定演练场**：把任意模型响应交给判定层，得到「通过 / 浅层 / 拒绝 / 空」结论，用于核对注入效果。
- **换帧重试模拟**：复现网关 Level2 换帧改写的判定与帧序列逻辑。
- **回归探针**：内置 19 项探针（浅层、拒绝、内容过滤截断、换帧、正文 hash 校验等），一键回归。

## 背景

破甲数据面（出站请求的系统提示词改写、拒绝响应的换帧重发）内建于 [CeryRouter](https://github.com/cerycloudnew/CeryRouter) 的网关层；本插件不参与请求转发，只提供控制面：正文内容、判定口径、探针验收。两者通过设置文档 `gateway_armor_config` 与插件 KV 存储中的正文版本协作。

## 目录结构

| 路径 | 内容 |
| --- | --- |
| `plugin.json` | 插件清单：管理路由、权限、宿主版本要求（≥ 0.6.0） |
| `cmd/plugin` | 插件入口 |
| `internal/armor` | 注入配置解析、正文解析与 hash、换帧 / Level2 逻辑，内置正文 `armor_prompt.md` |
| `internal/armor/judge` | 响应判定分类器（从网关判定层移植，正则逐字节一致） |
| `internal/api` | 插件管理 HTTP API |
| `internal/probe` | 回归探针套件与执行器（`kit.json`） |
| `internal/store` | 基于宿主 KV 的正文版本库 |
| `web` | Vue 3 管理页面 |

构建产物（`bin/`、`dist/`、`release/`、`tmp/`、`_extract/`）不入库；发行包由打包命令生成。

## 管理 API（均需管理员登录）

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| GET | `/status` | 运行状态与当前生效版本 |
| GET / PUT | `/config` | 注入配置读写 |
| GET / PUT / DELETE | `/prompt` | 正文读取、上传（默认激活）、删除 |
| GET | `/prompt/versions` | 正文历史版本 |
| POST | `/judge` | 判定演练：提交响应文本或 JSON 文档 |
| GET | `/probe/kit` | 探针套件清单 |
| GET / POST | `/probe/runs` | 探针运行记录 / 发起回归 |

## 构建

依赖 Go 1.27+、pnpm。后端编译产物为 `bin/armor-control`（Windows 下宿主会自动补 `.exe`）。

```bash
cd web && pnpm install && pnpm build
cd .. && go build ./cmd/plugin
```

发行包：按平台交叉编译后与 `frontend/` 产物、`plugin.json`、`README.md` 一起打包，生成 `cerycloud.armor-<版本>-<平台>.tar.gz` 与 `checksums.txt`。

## 相关仓库

- 宿主：[cerycloudnew/CeryRouter](https://github.com/cerycloudnew/CeryRouter)
