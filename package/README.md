# 细简AI（`xijian-ai`）原生应用部署包

- 规范版本：`magic.deployment-package/v1`（`runtimeType`: `packaged-runtime`）
- 包文件：`xijian-ai-0.1.0-bundle.zip`（`9427` bytes）
- 包 SHA-256：`f9c53523a2365cd50e90af82e5062a7712f5c0f96b922152da63b49ef8a4d979`
- `applicationRef`：`xijian-ai`（UUID: `7c9e4a2b8f1d4c60a5e3b9d2c1f8a407`）
- `releaseVersion`：`0.1.0`
- 主镜像：`ghcr.io/mulife-dev/xijian-ai:v0.1.0`
- `imageDigest`：`sha256:1111111111111111111111111111111111111111111111111111111111111111`
- `authorizationCatalogDigest`：`c0ff1e411354f7e7b3bbd0866e5eee859c062bc933097678bb64ad2c5ce9f8ce`（原始 64 位小写 hex，无前缀）
- 包内图标：`assets/icon.png`

> **推送镜像后锁定真实摘要**：若上述 `imageDigest` 为占位摘要，请在推送 OCI 镜像至仓库后执行：
> ```bash
> python3 tools/pack_native_package.py --image-digest sha256:<PUSHED_MANIFEST_DIGEST>
> python3 tools/validate_native_package.py
> ```
