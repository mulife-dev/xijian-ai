# 细简AI（xijian-ai）

面向服装零售与批发门店的多模态智能交互与业务协同终端（`magicPlatform` **ClearLedger（清账）** 的前置伴生 Go BFF + React 19 极简手机 H5）。

## 核心架构与已落地范围（M0 + M1）

- **前端（`web/`）**：React 19 + TypeScript 5 + Vite 6 + Tailwind CSS（`npm`），构建产物通过 `go:embed` 内嵌为单 Go 二进制。
  - 极简单行顶栏（角色圆点 + 角色名 | 门店切换，长按 600ms 导出脱敏排障报告）、按需异常细条（练习账/断网/额度预警/熔断）、轻量分段页签。
  - 7 角色 CAS 同构工作台（`store-owner` / `buyer` / `retail-sales` / `warehouse-keeper` / `finance-auditor` / `readonly-auditor` / `observation-ops`），严禁 `terminal-ingestor` 用于过账。
  - 桌面端（`>= 860px`）左侧呈现 390×844 竖屏手机视口，右侧提供演示/边界控制台与可折叠工程监视器；移动端（`< 860px`）全屏 `100dvh`。
  - 双层草稿仓（BFF SQLite 权威 + Dexie IndexedDB 弱网缓存）、`useVoiceSession`（AudioWorklet/MediaRecorder/键盘降级 + WebSocket + `visibilitychange` 停麦保护）、`usePhotoCapture`（原生相机兜底 + EXIF/≤1024px/≤250KB 压缩 + SHA-256）、M0 四端探针页。
- **后端（`internal/` + `cmd/xijian-ai/`）**：Go 1.23+ 零 CGO（`modernc.org/sqlite`）。
  - `internal/auth`：7 角色 CAS 矩阵、账号登录（5 次失败锁 15 分钟 + 会话即时吊销）、BFF 出口角色级进价/批发价裁剪与隐私脱敏、云端 AI 出站占位符脱敏/还原。
  - `internal/store`：物理分离的双 SQLite 文件（`prod_bff.db` / `demo_bff.db`）仅存 AI 辅助数据（权威草稿、Outbox、媒体缓存、配额台账、款图向量、脱敏轨迹）；`ResetDemo()` 仅重置练习库。
  - `internal/nlu`：整数分（`int64`）解析/格式化、本地确定性规则引擎（`size_system` 6 枚举、`42 ≠ EU 42`、覆盖/累加/纠偏/颜色继承/待分码/歧义必追问）、`DraftPatch` 乐观版本栅栏与 10 步轻量 Undo/Redo 栈。
  - `internal/ai`：可插拔 Provider 接口与零成本保底实现、热词过滤同步、向量余弦粗筛与冷启动降级、分 Provider 多维配额预扣（Reserve）+ 90%/429 硬熔断。
  - `internal/ledger`：`LedgerAdapter` 接口、`clearledger` 真实契约错误码与 Contract Mock 适配器（正式/练习双实例隔离），以及远程 `MagicPlatformLedgerAdapter` 骨架。
  - `internal/service`：零远端写入预检 + `confirm_token` 作用域锁（`ERR_SCOPE_STALE`）、Outbox 幂等与半程失败续跑、临时图与 `magicFile` 受管 `bound_` 桥接 + 7 天 GC。
  - `internal/api`：`/api/xijian/v1/*` REST API + `/api/xijian/v1/voice/ws` WebSocket 双工语音网关。

## 本地开发与构建

```bash
# 1. 前端依赖、类型检查、单测与打包（产出至 internal/webembed/dist/）
cd web
npm install
npm run typecheck
npm run test
npm run build

# 2. 后端全量测试（带竞态检测）与单二进制编译
cd ..
go mod tidy
go test -race -v ./...
go build -o bin/xijian-ai ./cmd/xijian-ai

# 3. 启动（默认使用 Contract Mock 双实例 + 本地 ./data/{prod,demo}_bff.db）
./bin/xijian-ai -addr :8080 -data-dir ./data -quota-config ./config/quota_policies.example.yaml
```

## 原型测试账号（密码统一 `123456`，仅限本地/演示，生产请接入平台账号认证）

| 账号 | 对应 `clearledger` CAS 模板 |
| :--- | :--- |
| `owner` | `store-owner` |
| `buyer` | `buyer` |
| `sales` | `retail-sales` |
| `warehouse` | `warehouse-keeper` |
| `finance` | `finance-auditor` |
| `auditor` | `readonly-auditor` |
| `ops` | `observation-ops` |

## 对接真实 ClearLedger（`magicPlatform`）

设置以下环境变量即可将 `LedgerAdapter` 从 Contract Mock 切换至远程 `MagicPlatformLedgerAdapter`：

- `CLEARLEDGER_PROD_URL` / `CLEARLEDGER_DEMO_URL`
- `XIJIAN_COOKIE_SECURE=true`（HTTPS 生产环境开启）
- `XIJIAN_ASR_KEY` / `XIJIAN_EMBED_KEY` / `XIJIAN_VLM_KEY` / `XIJIAN_LLM_KEY`（绝不写入仓库）
