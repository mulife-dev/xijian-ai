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

## 原生应用部署包（`magic.deployment-package/v1`）

仓库同步定义了符合织新平台 `magic.deployment-package/v1`（`runtimeType: packaged-runtime`）规范的标准 9 文件原生应用包与生产级多阶段容器镜像：

- **定义源目录**：`deploy/native-package/`（含 `assets/icon.png`、`release/{release,image,authorization-catalog}.json`、`deployment/{app,native-runtime}.json`、`orchestration.json`、`package.json`、`checksums.json`；不含任何密钥、`.env` 或环境绑定文件）。
- **已构建候选包**：`package/xijian-ai-0.1.0-rc.1-bundle.zip`、`package/xijian-ai-0.1.0-rc.1-bundle.zip.sha256`、`package/SHA256SUMS`、`package/README.md`（统一命名：`xijian-ai-<version>-bundle.zip` 与同名 `.sha256`，清单内部 `releaseVersion` 维持严格三段数字 `0.1.0`）。
- **容器镜像基线**：`Dockerfile`（`node:22-alpine` → `golang:1.23-alpine` `CGO_ENABLED=0` → `alpine:3.22.0`，非 root `65532:65532`、只读根文件系统、`capDrop: ALL`、`127.0.0.1:8080/health/ready` `HEALTHCHECK`、`/xijian` 子路径与 OAuth2 PKCE SSO 桥接）。
- **角色与依赖**：映射 7 业务角色 + `xijian-admin` + `identity-xijian-bff-service`、7 个账号模板（`profiles`）、`browser` Public Client + `service` M2M 客户端、`service-file`（`magic.file/v1`）与 `ai-provider-keys`（支持粘贴 `{}` 降级零成本本地规则模式）。

```bash
# 1. 构建 OCI 容器镜像
docker build -t ghcr.io/mulife-dev/xijian-ai:v0.1.0-rc.1 .

# 2. 推送镜像后锁定真实 OCI manifest digest 并重新确定性打包（可选 --bundle-version 保留预发布后缀）
python3 -B tools/pack_native_package.py --version 0.1.0 --bundle-version 0.1.0-rc.1 --image-tag v0.1.0-rc.1 --image-digest sha256:<PUSHED_MANIFEST_DIGEST>

# 3. 离线严格校验（默认使用仓内 deploy/schemas/deployment-package/v1/ 自包含 Schema）
python3 -B tools/validate_native_package.py
(cd package && sha256sum -c xijian-ai-0.1.0-rc.1-bundle.zip.sha256 && sha256sum -c SHA256SUMS)

# 4. 自动化发布（推荐）：推送 v* 标签（如 v0.1.0-rc.1）触发 GitHub Actions
# 自动完成前端/Go 验证、推送 ghcr.io/mulife-dev/xijian-ai:<tag>、锁定真实 digest 重打包并发布 GitHub Release
git tag -a v0.1.0-rc.1 -m "xijian-ai v0.1.0-rc.1"
git push origin v0.1.0-rc.1

# 5. 如本机已安装官方 CLI，可再用 package-check 复核
package-check validate --format json package/xijian-ai-0.1.0-rc.1-bundle.zip
```

> 注：仓库当前 `release/image.json` 预置占位摘要 `sha256:1111...`（标签 `v0.1.0-rc.1`）；推送 `v*` 标签后 GitHub Actions 会自动回填推送后的真实 OCI manifest digest 并作为 Release 附件输出。若手动部署，请先推送镜像并使用 `--image-digest` 替换。

## 对接真实 ClearLedger（`magicPlatform`）

设置以下环境变量即可将 `LedgerAdapter` 从 Contract Mock 切换至远程 `MagicPlatformLedgerAdapter`：

- `XIJIAN_LEDGER_MODE=remote`（或 `mock` 强制离线演示双账套）
- `CLEARLEDGER_PROD_URL` / `CLEARLEDGER_DEMO_URL`
- `XIJIAN_COOKIE_SECURE=true`（HTTPS 生产环境开启）
- `XIJIAN_BASE_PATH=/xijian`（子路径 Ingress 入口，默认 `/xijian`）
- `XIJIAN_AI_SECRETS_FILE`（可选 JSON 文件：`{"asrKey","embedKey","vlmKey","llmKey"}`，缺失或 `{}` 自动降级零成本保底模式）
- `OAUTH_ISSUER` / `OAUTH_CLIENT_ID` / `TARGET_NAMESPACE` / `CAS_SERVICE_ENDPOINT`（平台 PKCE SSO 与 CAS 参数，经 `/api/xijian/v1/auth/sso-config` 暴露非敏感配置）
- `XIJIAN_ASR_KEY` / `XIJIAN_EMBED_KEY` / `XIJIAN_VLM_KEY` / `XIJIAN_LLM_KEY`（绝不写入仓库）
