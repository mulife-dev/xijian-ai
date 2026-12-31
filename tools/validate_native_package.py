#!/usr/bin/env python3
"""Strict offline validator for xijian-ai magic.deployment-package/v1 native package.

Checks Draft 2020-12 JSON Schemas, duplicate JSON keys, exact 9-file layout,
forbidden files/secrets/internal repo names, PNG bounds, cross-file invariants,
digest prefix rules, ZIP security redlines, SHA256SUMS, and deterministic round-trip.
"""

from __future__ import annotations

import argparse
import hashlib
import io
import json
import re
import stat
import sys
import tempfile
import zipfile
from pathlib import Path
from typing import Any

from jsonschema import Draft202012Validator
from PIL import Image

ROOT = Path(__file__).resolve().parent.parent
PKG_SRC_DIR = ROOT / "deploy" / "native-package"
OUT_DIR = ROOT / "package"
DEFAULT_SCHEMA_DIR = ROOT / "deploy" / "schemas" / "deployment-package" / "v1"

EXPECTED_FILES = {
    "package.json",
    "checksums.json",
    "assets/icon.png",
    "release/release.json",
    "release/image.json",
    "release/authorization-catalog.json",
    "deployment/app.json",
    "deployment/native-runtime.json",
    "orchestration.json",
}
SCHEMA_MAP = {
    "package.json": "package.schema.json",
    "checksums.json": "checksums.schema.json",
    "release/release.json": "release.schema.json",
    "release/image.json": "image.schema.json",
    "release/authorization-catalog.json": "authorization-catalog.schema.json",
    "deployment/app.json": "app.schema.json",
    "deployment/native-runtime.json": "native-runtime.schema.json",
    "orchestration.json": "orchestration.schema.json",
}
FORBIDDEN_PATTERNS = [
    ("local.vpc", re.compile(r"local\.vpc", re.I)),
    ("/home/ path", re.compile(r"/home/[a-z0-9_-]+", re.I)),
    ("/Users/ path", re.compile(r"/Users/[a-z0-9_-]+", re.I)),
    ("WS-2026 id", re.compile(r"WS-2026")),
    ("TSK- id", re.compile(r"\bTSK-[A-Z0-9]+\b")),
    ("private key", re.compile(r"-----BEGIN (?:RSA |EC |OPENSSH |DSA |ENCRYPTED )?PRIVATE KEY-----")),
    (
        "internal repo name",
        re.compile(
            r"\b(?:magicPlatform|magicRunner|magicBase|magicCas|magicFile|magicWebPortal|"
            r"magicOrm|magicCommon|magicEngine|magicModulesRepo|magicTest|magicDataHub|"
            r"magicLicense|magic-license-go)\b"
        ),
    ),
]
FORBIDDEN_EXT_RE = re.compile(r"\.(pem|key|p12|pfx|jks|crt|der)$", re.I)
DEPENDENCY_ALLOWED_OUTPUTS = {
    "database": {"host", "port", "database", "schema", "username", "password-file"},
    "service": {"endpoint"},
    "secret": {"path"},
    "internalMtls": {"ca-cert", "server-cert", "server-key", "client-cert", "client-key"},
}
RESERVED_TCP_PORTS = {6379, 8080, 8443, 9090}
MAX_ICON_BYTES = 512 * 1024
MAX_ICON_DIM = 2048
MAX_COMPRESSION_RATIO = 200.0


def sha256_hex(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def load_json_strict(raw: bytes, label: str, errors: list[str]) -> Any:
    def reject_dups(pairs: list[tuple[str, Any]]) -> dict[str, Any]:
        obj: dict[str, Any] = {}
        for k, v in pairs:
            if k in obj:
                raise ValueError(f"duplicate JSON key: {k!r}")
            obj[k] = v
        return obj

    try:
        text = raw.decode("utf-8")
        return json.loads(text, object_pairs_hook=reject_dups)
    except Exception as exc:
        errors.append(f"{label}: invalid strict JSON ({exc})")
        return None


def validate_tree(src_dir: Path, schema_dir: Path, errors: list[str]) -> dict[str, Any]:
    if not src_dir.is_dir():
        errors.append(f"source directory missing: {src_dir}")
        return {}

    actual_files: set[str] = set()
    for p in sorted(src_dir.rglob("*")):
        if p.is_symlink():
            errors.append(f"symlink forbidden in package: {p}")
            continue
        if p.is_file():
            rel = p.relative_to(src_dir).as_posix()
            actual_files.add(rel)
            base = p.name
            if base == ".env" or base.startswith(".env.") or FORBIDDEN_EXT_RE.search(base):
                errors.append(f"forbidden secret/env/cert file: {rel}")

    if actual_files != EXPECTED_FILES:
        missing = sorted(EXPECTED_FILES - actual_files)
        extra = sorted(actual_files - EXPECTED_FILES)
        errors.append(f"expected exact 9-file layout; missing={missing}, extra={extra}")

    # Load schemas
    validators: dict[str, Draft202012Validator] = {}
    for rel, sname in SCHEMA_MAP.items():
        sp = schema_dir / sname
        if not sp.is_file():
            errors.append(f"missing schema file: {sp}")
            continue
        sdoc = json.loads(sp.read_text(encoding="utf-8"))
        Draft202012Validator.check_schema(sdoc)
        validators[rel] = Draft202012Validator(sdoc)

    # Parse JSON files strictly + scan forbidden patterns + validate against Draft 2020-12 schemas
    docs: dict[str, Any] = {}
    for rel in sorted(SCHEMA_MAP):
        fp = src_dir / rel
        if not fp.is_file():
            continue
        raw = fp.read_bytes()
        text = raw.decode("utf-8", errors="replace")
        for label, pat in FORBIDDEN_PATTERNS:
            m = pat.search(text)
            if m:
                errors.append(f"{rel}: forbidden pattern [{label}] matched {m.group(0)!r}")
        doc = load_json_strict(raw, rel, errors)
        if doc is None:
            continue
        docs[rel] = doc
        if rel in validators:
            for ve in validators[rel].iter_errors(doc):
                loc = ".".join(str(x) for x in ve.absolute_path) or "$"
                errors.append(f"{rel} schema violation at {loc}: {ve.message}")

    # Validate PNG icon
    icon_path = src_dir / "assets/icon.png"
    icon_bytes = b""
    if icon_path.is_file():
        icon_bytes = icon_path.read_bytes()
        if len(icon_bytes) > MAX_ICON_BYTES:
            errors.append(f"assets/icon.png exceeds 512 KiB ({len(icon_bytes)} bytes)")
        try:
            with Image.open(io.BytesIO(icon_bytes)) as im:
                if im.format != "PNG":
                    errors.append(f"assets/icon.png format is {im.format}, expected PNG")
                if im.width > MAX_ICON_DIM or im.height > MAX_ICON_DIM:
                    errors.append(f"assets/icon.png dimensions {im.width}x{im.height} exceed {MAX_ICON_DIM}")
        except Exception as exc:
            errors.append(f"assets/icon.png invalid image: {exc}")

    if len(docs) != len(SCHEMA_MAP):
        return docs

    pkg = docs["package.json"]
    cs = docs["checksums.json"]
    rel_doc = docs["release/release.json"]
    img_doc = docs["release/image.json"]
    cat_doc = docs["release/authorization-catalog.json"]
    app_doc = docs["deployment/app.json"]
    rt_doc = docs["deployment/native-runtime.json"]
    orch = docs["orchestration.json"]

    # 1. Explicit prohibition checks
    if "runtimeType" in pkg:
        errors.append("package.json must NOT contain runtimeType")
    if isinstance(rt_doc.get("dependencies"), list):
        errors.append("deployment/native-runtime.json dependencies must be an object map, not an array")

    # 2. applicationRef and version consistency
    app_ref = pkg["applicationRef"]
    for label, d in (
        ("release/release.json", rel_doc),
        ("deployment/app.json", app_doc),
        ("deployment/native-runtime.json", rt_doc),
        ("orchestration.json", orch),
    ):
        if d["applicationRef"] != app_ref:
            errors.append(f"{label} applicationRef != package.json applicationRef")
    version = pkg["releaseVersion"]
    if rel_doc["version"] != version:
        errors.append(f"release/release.json version {rel_doc['version']!r} != {version!r}")
    if app_doc["releaseRef"]["application"] != app_ref["name"] or app_doc["releaseRef"]["version"] != version:
        errors.append("deployment/app.json releaseRef mismatch")

    # 3. Digests (imageDigest WITH prefix, authorizationCatalogDigest WITHOUT prefix)
    if rel_doc["imageDigest"] != img_doc["digest"]:
        errors.append("release/release.json imageDigest != release/image.json digest")
    actual_cat_hex = sha256_hex((src_dir / "release/authorization-catalog.json").read_bytes())
    if rel_doc["authorizationCatalogDigest"] != actual_cat_hex:
        errors.append(
            f"release/release.json authorizationCatalogDigest mismatch: {rel_doc['authorizationCatalogDigest']} != {actual_cat_hex}"
        )
    if pkg.get("icon"):
        expected_icon_digest = f"sha256:{sha256_hex(icon_bytes)}"
        if pkg["icon"].get("digest") != expected_icon_digest:
            errors.append("package.json icon.digest != assets/icon.png sha256")
        if app_doc["runtime"]["application"].get("icon") != pkg["icon"].get("path"):
            errors.append("deployment/app.json runtime.application.icon != package.json icon.path")

    # 4. Catalog scopes & fixed version 0.0.1
    catalog_scopes: set[str] = set()
    for entry in cat_doc["entries"]:
        if entry["version"] != "0.0.1":
            errors.append(f"authorization-catalog entry version must be '0.0.1', got {entry['version']!r}")
        for b in entry["bindings"]:
            catalog_scopes.add(b["scope"])

    # 5. Listeners / directories / components / volumes / dependencies / parameters
    listeners = {l["key"]: l for l in app_doc["runtime"].get("listeners", [])}
    dirs = app_doc["runtime"]["directories"]
    dir_vals = list(dirs.values())
    for d in dir_vals:
        if d in ("/dev", "/proc", "/run", "/sys") or any(d.startswith(p + "/") for p in ("/dev", "/proc", "/run", "/sys")):
            errors.append(f"runtime.directories path forbidden: {d}")
    for i, a in enumerate(dir_vals):
        for b in dir_vals[i + 1 :]:
            if a == b or a.startswith(b + "/") or b.startswith(a + "/"):
                errors.append(f"runtime.directories overlap: {a} vs {b}")

    params = rt_doc.get("parameters", {})
    for pk, pv in params.items():
        if pv.get("valueFrom") and pv.get("defaultFrom"):
            errors.append(f"parameter {pk}: valueFrom and defaultFrom are mutually exclusive")
    for sec in rt_doc.get("install", {}).get("sections", []):
        for fn in sec["fields"]:
            if fn not in params:
                errors.append(f"install section {sec['id']} references unknown parameter {fn}")

    vols = {v["key"]: v for v in rt_doc.get("volumes", [])}
    deps = rt_doc.get("dependencies", {})
    comps = {c["key"]: c for c in rt_doc["components"]}

    for ckey, comp in comps.items():
        ports = {p["key"]: p for p in comp.get("ports", [])}
        for p in ports.values():
            if p["protocol"] == "tcp" and p.get("hostPort") in RESERVED_TCP_PORTS:
                errors.append(f"component {ckey} port {p['key']} uses reserved hostPort {p['hostPort']}")
        rd = comp.get("readiness")
        if rd:
            if comp.get("networkScope") == "appInternal" and rd["type"] != "containerHealth":
                errors.append(f"appInternal component {ckey} must use containerHealth readiness")
            if rd["type"] in ("http", "tcp") and rd.get("portRef") not in ports:
                errors.append(f"component {ckey} readiness portRef {rd.get('portRef')!r} not found")
        for t in comp.get("tmpfs", []):
            tpath = t.split(":", 1)[0]
            if any(tpath == bad or tpath.startswith(bad + "/") for bad in ("/var/app/secret", "/etc", "/proc", "/sys", "/dev")):
                errors.append(f"component {ckey} tmpfs overlaps forbidden path: {tpath}")
            for dpath in dir_vals:
                if tpath == dpath or tpath.startswith(dpath + "/") or dpath.startswith(tpath + "/"):
                    errors.append(f"component {ckey} tmpfs {tpath} overlaps runtime.directories path {dpath}")
        for m in comp.get("mounts", []):
            vref = m["volumeRef"]
            if vref not in vols:
                errors.append(f"component {ckey} mounts unknown volume {vref}")
            elif ckey not in vols[vref]["consumers"]:
                errors.append(f"component {ckey} not listed in volume {vref}.consumers")
            for t in comp.get("tmpfs", []):
                tpath = t.split(":", 1)[0]
                if m["target"] == tpath or m["target"].startswith(tpath + "/") or tpath.startswith(m["target"] + "/"):
                    errors.append(f"component {ckey} tmpfs {tpath} overlaps mount {m['target']}")
        for ek, ev in comp.get("environment", {}).items():
            if "parameterRef" in ev and ev["parameterRef"] not in params:
                errors.append(f"component {ckey} env {ek} references unknown parameter {ev['parameterRef']}")
            if "componentEndpointRef" in ev:
                ref = ev["componentEndpointRef"]
                if ref["component"] not in comps or ref["port"] not in {p["key"] for p in comps[ref["component"]].get("ports", [])}:
                    errors.append(f"component {ckey} env {ek} invalid componentEndpointRef {ref}")
            if "dependencyOutputRef" in ev:
                ref = ev["dependencyOutputRef"]
                binding = ref["binding"]
                output = ref["output"]
                if binding not in deps:
                    errors.append(f"component {ckey} env {ek} references unknown dependency {binding}")
                else:
                    dkind = deps[binding]["kind"]
                    if ckey not in deps[binding]["consumers"]:
                        errors.append(f"component {ckey} not listed in dependency {binding}.consumers")
                    if output not in DEPENDENCY_ALLOWED_OUTPUTS.get(dkind, set()):
                        errors.append(f"component {ckey} env {ek} invalid output {output!r} for dependency kind {dkind}")

    for it in rt_doc.get("ingressTargets", []):
        if it["listenerKey"] not in listeners:
            errors.append(f"ingressTarget listenerKey {it['listenerKey']!r} not in app.json listeners")
        ck = it["componentRef"]
        if ck not in comps:
            errors.append(f"ingressTarget componentRef {ck!r} not found")
        elif comps[ck].get("networkScope") == "appInternal":
            errors.append(f"appInternal component {ck!r} cannot be exposed via ingressTargets")
        elif it["portRef"] not in {p["key"] for p in comps[ck].get("ports", [])}:
            errors.append(f"ingressTarget portRef {it['portRef']!r} not found on {ck}")

    # 6. Orchestration roles / profiles / identities / ingresses
    auth = orch.get("authorization", {})
    roles = {r["key"]: r for r in auth.get("roles", [])}
    id_bindings = {ib["credentialRef"]: ib for ib in rt_doc.get("identityBindings", [])}

    for ing in orch.get("ingresses", []):
        lref = ing["target"]["listenerRef"]
        if lref not in listeners:
            errors.append(f"ingress {ing['key']} target.listenerRef {lref!r} not in app.json listeners")
        if ing.get("hostnamePolicy") == "allTenants":
            if rt_doc.get("installationScope") != "platform" or ing.get("transportSecurity") != "required":
                errors.append(f"ingress {ing['key']} allTenants requires installationScope=platform & transportSecurity=required")
    portal_enabled = [i for i in orch.get("ingresses", []) if (i.get("portal") or {}).get("enabled")]
    if len(portal_enabled) > 1:
        errors.append("at most one external ingress may enable portal")

    for rk in auth.get("initialAdminRoleRefs", []):
        role = roles.get(rk)
        if not role or role["scene"] != "management" or not role["humanAssignable"]:
            errors.append(f"initialAdminRoleRefs {rk!r} must be scene=management & humanAssignable=true")

    tier = auth.get("tierRoleBindings") or {}
    if tier and not portal_enabled:
        errors.append("tierRoleBindings is only allowed when portal is enabled")
    for tk, rk in tier.items():
        role = roles.get(rk)
        if (
            not role
            or role["scene"] != "usage"
            or role["namespaceMode"] != "namespace"
            or not role["humanAssignable"]
            or "human" not in role["subjectKinds"]
        ):
            errors.append(f"tierRoleBindings.{tk}={rk!r} must be usage/namespace/humanAssignable/human")

    for prof in auth.get("profiles", []):
        if prof.get("upgradePolicy") == "trackLatest":
            errors.append(
                f"profile {prof['key']} upgradePolicy='trackLatest' rejected by live cas.json preflight; leave profiles empty or pin"
            )
        for rk in prof["roleRefs"]:
            role = roles.get(rk)
            if not role:
                errors.append(f"profile {prof['key']} references unknown role {rk}")
            elif role["scene"] != prof["scene"]:
                errors.append(f"profile {prof['key']} scene {prof['scene']} != role {rk} scene {role['scene']}")

    for ident in auth.get("identities", []):
        if ident["kind"] == "browser":
            if ident.get("credentialRef") or ident.get("roleRefs") or ident.get("endpointRoleRefs"):
                errors.append(f"browser identity {ident['key']} must not set credentialRef/roleRefs/endpointRoleRefs")
            if not ident.get("redirectPaths"):
                errors.append(f"browser identity {ident['key']} requires non-empty redirectPaths")
        elif ident["kind"] == "service":
            if not ident.get("credentialRef"):
                errors.append(f"service identity {ident['key']} requires credentialRef")
            if ident.get("redirectPaths"):
                errors.append(f"service identity {ident['key']} must not set redirectPaths")
            if not set(ident.get("endpointRoleRefs", [])).issubset(set(ident.get("roleRefs", []))):
                errors.append(f"service identity {ident['key']} endpointRoleRefs must be subset of roleRefs")
            if ident["credentialRef"] not in id_bindings:
                errors.append(f"service identity {ident['key']} credentialRef missing in native-runtime.identityBindings")

    # Confirm all app-owned scopes in browser identity exist in authorization catalog
    for ident in auth.get("identities", []):
        if ident["kind"] == "browser":
            for sc in ident.get("scopeRefs", []):
                if sc in ("openid", "profile", "email", "offline_access"):
                    continue
                if sc not in catalog_scopes:
                    errors.append(f"browser identity {ident['key']} scope {sc!r} missing from authorization-catalog")

    # 7. checksums.json covers exact remaining 8 files
    expected_cs_paths = sorted(EXPECTED_FILES - {"checksums.json"})
    cs_entries = cs["files"]
    actual_cs_paths = sorted(e["path"] for e in cs_entries)
    if actual_cs_paths != expected_cs_paths:
        errors.append(f"checksums.json paths mismatch: {actual_cs_paths} != {expected_cs_paths}")
    for entry in cs_entries:
        fp = src_dir / entry["path"]
        if not fp.is_file():
            continue
        raw = fp.read_bytes()
        if len(raw) != entry["size"] or f"sha256:{sha256_hex(raw)}" != entry["digest"]:
            errors.append(f"checksums.json mismatch for {entry['path']}")

    return docs


def validate_zip(zip_path: Path, src_dir: Path, sums_path: Path, errors: list[str], app_name: str) -> None:
    name_pat = re.compile(
        rf"^{re.escape(app_name)}-(0|[1-9][0-9]{{0,8}})\.(0|[1-9][0-9]{{0,8}})\.(0|[1-9][0-9]{{0,8}})(?:-[0-9A-Za-z.-]+)?-bundle\.zip$"
    )
    if not name_pat.fullmatch(zip_path.name):
        errors.append(f"bundle ZIP name does not match standard pattern: {zip_path.name!r}")
    if not zip_path.is_file():
        errors.append(f"bundle ZIP missing: {zip_path}")
        return
    extra_zips = sorted(p.name for p in zip_path.parent.glob("*.zip") if p.name != zip_path.name)
    if extra_zips:
        errors.append(f"stale extra ZIP files found in {zip_path.parent}: {extra_zips}")

    zip_bytes = zip_path.read_bytes()
    actual_zip_hex = sha256_hex(zip_bytes)
    expected_line = f"{actual_zip_hex}  {zip_path.name}"

    if not sums_path.is_file():
        errors.append(f"SHA256SUMS missing: {sums_path}")
    else:
        actual_line = sums_path.read_text(encoding="utf-8").strip()
        if actual_line != expected_line:
            errors.append(f"SHA256SUMS mismatch: {actual_line!r} != {expected_line!r}")

    sidecar_sum = zip_path.parent / f"{zip_path.name}.sha256"
    if not sidecar_sum.is_file():
        errors.append(f"sidecar sha256 file missing: {sidecar_sum}")
    else:
        actual_sidecar = sidecar_sum.read_text(encoding="utf-8").strip()
        if actual_sidecar != expected_line:
            errors.append(f"{sidecar_sum.name} mismatch: {actual_sidecar!r} != {expected_line!r}")

    total_uncomp = 0
    total_comp = 0
    seen: set[str] = set()
    with zipfile.ZipFile(io.BytesIO(zip_bytes), "r") as zf:
        infos = zf.infolist()
        if len(infos) > 4096:
            errors.append(f"ZIP exceeds 4096 entries: {len(infos)}")
        for zi in infos:
            name = zi.filename
            if name in seen:
                errors.append(f"ZIP duplicate entry: {name}")
            seen.add(name)
            if name.startswith("/") or "\\" in name or ".." in name.split("/") or "\x00" in name:
                errors.append(f"ZIP illegal path: {name!r}")
            mode = (zi.external_attr >> 16) & 0o177777
            ftype = stat.S_IFMT(mode)
            if ftype not in (0, stat.S_IFREG):
                errors.append(f"ZIP non-regular entry {name}: mode={oct(mode)}")
            if mode & (stat.S_ISUID | stat.S_ISGID | stat.S_ISVTX | 0o111):
                errors.append(f"ZIP forbidden permission bits on {name}: mode={oct(mode)}")
            if zi.file_size > 256 * 1024 * 1024:
                errors.append(f"ZIP entry exceeds 256 MiB: {name}")
            total_uncomp += zi.file_size
            total_comp += zi.compress_size
            data = zf.read(name)
            src_fp = src_dir / name
            if not src_fp.is_file() or data != src_fp.read_bytes():
                errors.append(f"ZIP content mismatch vs source dir: {name}")
    if seen != EXPECTED_FILES:
        errors.append(f"ZIP member set mismatch: {sorted(seen ^ EXPECTED_FILES)}")
    if total_uncomp > 1024 * 1024 * 1024:
        errors.append(f"ZIP total uncompressed exceeds 1 GiB: {total_uncomp}")
    if total_comp > 0 and (total_uncomp / total_comp) > MAX_COMPRESSION_RATIO:
        errors.append(f"ZIP compression ratio exceeds 200:1 ({total_uncomp / total_comp:.1f})")

    # Deterministic round-trip repack check
    sys.path.insert(0, str(Path(__file__).resolve().parent))
    import pack_native_package as packer

    with tempfile.TemporaryDirectory() as td:
        tmp_zip = Path(td) / zip_path.name
        rebuilt = packer.write_zip_deterministic(src_dir, tmp_zip, sorted(EXPECTED_FILES))
        if rebuilt != zip_bytes:
            errors.append("bundle ZIP is not byte-for-byte deterministic on repack")


def main() -> None:
    parser = argparse.ArgumentParser(description="Validate xijian-ai native deployment package strictly")
    parser.add_argument("--src-dir", type=Path, default=PKG_SRC_DIR)
    parser.add_argument("--out-dir", type=Path, default=OUT_DIR)
    parser.add_argument("--schema-dir", type=Path, default=DEFAULT_SCHEMA_DIR)
    args = parser.parse_args()

    errors: list[str] = []
    docs = validate_tree(args.src_dir, args.schema_dir, errors)
    zip_name = ""
    if "package.json" in docs:
        pkg = docs["package.json"]
        app_name = pkg["applicationRef"]["name"]
        sums_path = args.out_dir / "SHA256SUMS"
        if sums_path.is_file():
            first_line = sums_path.read_text(encoding="utf-8").strip().splitlines()
            if first_line and "  " in first_line[0]:
                zip_name = first_line[0].split("  ", 1)[1].strip()
        if not zip_name:
            zip_name = f"{app_name}-{pkg['releaseVersion']}-bundle.zip"
        validate_zip(args.out_dir / zip_name, args.src_dir, sums_path, errors, app_name)

    if errors:
        print(f"VALIDATION FAILED ({len(errors)} issues):", file=sys.stderr)
        for e in errors:
            print(f"  - {e}", file=sys.stderr)
        sys.exit(1)

    pkg = docs["package.json"]
    rel_doc = docs["release/release.json"]
    orch = docs["orchestration.json"]
    print(
        f"VALIDATION PASSED: app={pkg['applicationRef']['name']} version={pkg['releaseVersion']} "
        f"bundle={zip_name} files={len(EXPECTED_FILES)} schemas={len(SCHEMA_MAP)} "
        f"roles={len(orch['authorization']['roles'])} profiles={len(orch['authorization']['profiles'])} "
        f"identities={len(orch['authorization']['identities'])} "
        f"catalogDigest={rel_doc['authorizationCatalogDigest'][:12]}...; ZIP & SHA256SUMS deterministic."
    )


if __name__ == "__main__":
    main()
