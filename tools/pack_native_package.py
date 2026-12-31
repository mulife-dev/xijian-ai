#!/usr/bin/env python3
"""Deterministic packager for the xijian-ai magic.deployment-package/v1 native bundle.

Generates release/release.json, package.json (without runtimeType), checksums.json,
package/xijian-ai-<version>-bundle.zip (0600 regular files, fixed timestamps),
package/SHA256SUMS, and package/README.md.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import re
import zipfile
from pathlib import Path
from typing import Any

ROOT = Path(__file__).resolve().parent.parent
PKG_SRC_DIR = ROOT / "deploy" / "native-package"
FIXED_DT = (2026, 1, 1, 0, 0, 0)
SEMVER_RE = re.compile(r"^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$")
BUNDLE_VER_RE = re.compile(r"^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})(?:-[0-9A-Za-z.-]+)?$")
DIGEST_RE = re.compile(r"^sha256:[0-9a-f]{64}$")

FORBIDDEN_PATHS = {
    "deployment/cas.json",
    "deployment/ingress.json",
    "deployment/service.json",
}
REQUIRED_STATIC_FILES = (
    "release/image.json",
    "release/authorization-catalog.json",
    "deployment/app.json",
    "deployment/native-runtime.json",
    "orchestration.json",
)


def sha256_hex(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def sha256_prefixed(data: bytes) -> str:
    return f"sha256:{sha256_hex(data)}"


def dump_pretty(obj: Any) -> bytes:
    return (json.dumps(obj, ensure_ascii=False, indent=2) + "\n").encode("utf-8")


def read_json(path: Path) -> Any:
    return json.loads(path.read_text(encoding="utf-8"))


def write_zip_deterministic(src_dir: Path, zip_path: Path, rel_paths: list[str]) -> bytes:
    zip_path.parent.mkdir(parents=True, exist_ok=True)
    with zipfile.ZipFile(zip_path, "w", compression=zipfile.ZIP_DEFLATED, compresslevel=9) as zf:
        for rel in sorted(rel_paths):
            data = (src_dir / rel).read_bytes()
            zi = zipfile.ZipInfo(filename=rel, date_time=FIXED_DT)
            zi.compress_type = zipfile.ZIP_DEFLATED
            zi.create_system = 3  # Unix
            zi.external_attr = 0o100600 << 16  # Regular file, mode 0600
            zf.writestr(zi, data)
    return zip_path.read_bytes()


def collect_bundle_files(src_dir: Path) -> list[str]:
    rels: list[str] = []
    for p in sorted(src_dir.rglob("*")):
        if not p.is_file():
            continue
        rel = p.relative_to(src_dir).as_posix()
        if rel in FORBIDDEN_PATHS or rel.startswith("image/oci-layout/"):
            raise ValueError(f"Forbidden environment-bound file in portable package: {rel}")
        rels.append(rel)
    return sorted(rels)


def pack(
    src_dir: Path,
    out_dir: Path,
    version: str | None = None,
    bundle_version: str | None = None,
    image_ref: str | None = None,
    image_tag: str | None = None,
    image_digest: str | None = None,
) -> Path:
    for req in REQUIRED_STATIC_FILES:
        if not (src_dir / req).is_file():
            raise FileNotFoundError(f"Missing required native package file: {req}")

    image_doc = read_json(src_dir / "release/image.json")
    app_doc = read_json(src_dir / "deployment/app.json")
    rt_doc = read_json(src_dir / "deployment/native-runtime.json")

    app_ref = app_doc["applicationRef"]
    final_version = version or app_doc["releaseRef"]["version"]
    if not SEMVER_RE.fullmatch(final_version):
        raise ValueError(f"Invalid 3-part release version (must omit 'v' prefix): {final_version!r}")
    final_bundle_version = bundle_version or final_version
    if not BUNDLE_VER_RE.fullmatch(final_bundle_version):
        raise ValueError(f"Invalid bundle version (must omit 'v' prefix): {final_bundle_version!r}")

    if image_ref is not None:
        image_doc["reference"] = image_ref
    if image_tag is not None:
        image_doc["tag"] = image_tag
    if image_digest is not None:
        if not DIGEST_RE.fullmatch(image_digest):
            raise ValueError(f"Invalid image digest (expected sha256:<64-lowercase-hex>): {image_digest!r}")
        image_doc["digest"] = image_digest

    # Keep component image & releaseRef synchronized with release/image.json
    app_doc["releaseRef"]["application"] = app_ref["name"]
    app_doc["releaseRef"]["version"] = final_version
    for comp in rt_doc["components"]:
        comp["image"] = {
            "apiVersion": "magic.image/v1",
            "reference": image_doc["reference"],
            **({"tag": image_doc["tag"]} if image_doc.get("tag") else {}),
            "digest": image_doc["digest"],
            **({"manifestDigest": image_doc["manifestDigest"]} if image_doc.get("manifestDigest") else {}),
        }

    (src_dir / "release/image.json").write_bytes(dump_pretty(image_doc))
    (src_dir / "deployment/app.json").write_bytes(dump_pretty(app_doc))
    (src_dir / "deployment/native-runtime.json").write_bytes(dump_pretty(rt_doc))

    # NOTE: imageDigest MUST include "sha256:" prefix (71 chars);
    # authorizationCatalogDigest MUST be raw 64-lowercase-hex WITHOUT prefix.
    cat_bytes = (src_dir / "release/authorization-catalog.json").read_bytes()
    cat_hex = sha256_hex(cat_bytes)
    release_doc = {
        "apiVersion": "magic.release/v1",
        "applicationRef": app_ref,
        "version": final_version,
        "imageDigest": image_doc["digest"],
        "authorizationCatalogDigest": cat_hex,
    }
    (src_dir / "release/release.json").write_bytes(dump_pretty(release_doc))

    # package.json MUST NOT contain runtimeType
    pkg_doc: dict[str, Any] = {
        "apiVersion": "magic.deployment-package/v1",
        "applicationRef": app_ref,
        "releaseVersion": final_version,
    }
    icon_rel = None
    for candidate, media_type in (("assets/icon.png", "image/png"), ("assets/icon.jpeg", "image/jpeg")):
        p = src_dir / candidate
        if p.is_file():
            icon_rel = candidate
            pkg_doc["icon"] = {
                "path": candidate,
                "mediaType": media_type,
                "digest": sha256_prefixed(p.read_bytes()),
            }
            break
    (src_dir / "package.json").write_bytes(dump_pretty(pkg_doc))

    # checksums.json covers every file except checksums.json itself
    all_files = [r for r in collect_bundle_files(src_dir) if r != "checksums.json"]
    checksum_entries = []
    for rel in sorted(all_files):
        raw = (src_dir / rel).read_bytes()
        checksum_entries.append(
            {
                "path": rel,
                "digest": sha256_prefixed(raw),
                "size": len(raw),
            }
        )
    checksums_doc = {
        "apiVersion": "magic.checksums/v1",
        "files": checksum_entries,
    }
    (src_dir / "checksums.json").write_bytes(dump_pretty(checksums_doc))

    out_dir.mkdir(parents=True, exist_ok=True)
    for stale in out_dir.glob(f"{app_ref['name']}-*-bundle.zip*"):
        if stale.is_file():
            stale.unlink()

    zip_name = f"{app_ref['name']}-{final_bundle_version}-bundle.zip"
    sum_name = f"{zip_name}.sha256"
    zip_path = out_dir / zip_name
    zip_bytes = write_zip_deterministic(src_dir, zip_path, sorted(all_files + ["checksums.json"]))
    zip_hex = sha256_hex(zip_bytes)

    sum_line = f"{zip_hex}  {zip_name}\n"
    (out_dir / sum_name).write_text(sum_line, encoding="utf-8")
    (out_dir / "SHA256SUMS").write_text(sum_line, encoding="utf-8")

    readme = (
        f"# 细简AI（`{app_ref['name']}`）原生应用部署包\n\n"
        f"- 规范版本：`magic.deployment-package/v1`（`runtimeType`: `packaged-runtime`）\n"
        f"- 包文件：`{zip_name}`（`{len(zip_bytes)}` bytes）\n"
        f"- 校验文件：`{sum_name}`、`SHA256SUMS`\n"
        f"- 包 SHA-256：`{zip_hex}`\n"
        f"- `applicationRef`：`{app_ref['name']}`（UUID: `{app_ref['uuid']}`）\n"
        f"- 清单 `releaseVersion`：`{final_version}`（Schema 强制严格三段数字版本）\n"
        f"- 分发包版本：`{final_bundle_version}`\n"
        f"- 主镜像：`{image_doc['reference']}{(':' + image_doc['tag']) if image_doc.get('tag') else ''}`\n"
        f"- `imageDigest`：`{image_doc['digest']}`\n"
        f"- `authorizationCatalogDigest`：`{cat_hex}`（原始 64 位小写 hex，无前缀）\n"
        f"- 包内图标：`{icon_rel or 'none'}`\n\n"
        "### 导入前校验\n\n"
        "```bash\n"
        f"sha256sum -c {sum_name}\n"
        "```\n\n"
        "> **推送镜像后锁定真实摘要**：若上述 `imageDigest` 为占位摘要，请在推送 OCI 镜像至仓库后执行：\n"
        "> ```bash\n"
        f"> python3 tools/pack_native_package.py --version {final_version} --bundle-version {final_bundle_version} --image-digest sha256:<PUSHED_MANIFEST_DIGEST>\n"
        "> python3 tools/validate_native_package.py\n"
        "> ```\n"
    )
    (out_dir / "README.md").write_text(readme, encoding="utf-8")
    print(f"PACKED: {zip_path} ({len(zip_bytes)} bytes, sha256={zip_hex})")
    return zip_path


def main() -> None:
    parser = argparse.ArgumentParser(description="Pack xijian-ai native deployment bundle deterministically")
    parser.add_argument("--src-dir", type=Path, default=PKG_SRC_DIR)
    parser.add_argument("--output-dir", type=Path, default=ROOT / "package")
    parser.add_argument("--version", default=None)
    parser.add_argument("--bundle-version", default=None, help="Distribution ZIP filename version (may include prerelease, e.g. 0.1.0-rc.1)")
    parser.add_argument("--image-ref", default=None)
    parser.add_argument("--image-tag", default=None)
    parser.add_argument("--image-digest", default=None)
    args = parser.parse_args()
    pack(
        src_dir=args.src_dir,
        out_dir=args.output_dir,
        version=args.version,
        bundle_version=args.bundle_version,
        image_ref=args.image_ref,
        image_tag=args.image_tag,
        image_digest=args.image_digest,
    )


if __name__ == "__main__":
    main()
