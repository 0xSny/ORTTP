#!/usr/bin/env python3
"""Generate or update ESign / AltStore / Scarlet compatible source JSON."""

import argparse
import json
from datetime import datetime, timezone
from pathlib import Path


def main() -> None:
    parser = argparse.ArgumentParser(description="Update esign-source.json")
    parser.add_argument("--source", default="esign-source.json")
    parser.add_argument("--version", required=True)
    parser.add_argument("--ipa-url", required=True)
    parser.add_argument("--ipa-size", type=int, required=True)
    parser.add_argument("--date", default="")
    parser.add_argument("--notes", default="")
    parser.add_argument("--icon-url", required=True)
    parser.add_argument("--source-url", default="https://raw.githubusercontent.com/0xSny/ORTTP/main/esign-source.json")
    args = parser.parse_args()

    version_date = args.date.strip() or datetime.now(timezone.utc).strftime("%Y-%m-%d")
    notes = args.notes.strip() or f"ORTTP v{args.version}：局域网 N1 图文极速互传客户端"

    source_path = Path(args.source)
    existing_versions = []
    if source_path.exists():
        try:
            old = json.loads(source_path.read_text(encoding="utf-8"))
            apps = old.get("apps") or []
            if apps and isinstance(apps[0], dict):
                existing_versions = [
                    v for v in (apps[0].get("versions") or [])
                    if isinstance(v, dict) and v.get("version") != args.version
                ]
        except Exception:
            existing_versions = []

    new_version_entry = {
        "version": args.version,
        "date": version_date,
        "localizedDescription": notes,
        "downloadURL": args.ipa_url,
        "size": args.ipa_size,
    }

    app_entry = {
        "name": "ORTTP",
        "bundleIdentifier": "com.sny.orttp",
        "developerName": "0xSny",
        "subtitle": "N1 局域网极速图文剪贴板",
        "localizedDescription": (
            "配合 N1 盒子与 Windows 客户端使用的局域网图文互传工具。"
            "支持 iOS 原生免弹窗 PasteButton 一键粘贴发送、原图发送与缩略图预览、"
            "一键复制文字与图片到系统剪贴板、WebSocket 实时同步。"
        ),
        "iconURL": args.icon_url,
        "tintColor": "#2563EB",
        "category": "UTILITIES",
        "version": args.version,
        "versionDate": version_date,
        "versionDescription": notes,
        "downloadURL": args.ipa_url,
        "size": args.ipa_size,
        "versions": [new_version_entry] + existing_versions[:19],
    }

    payload = {
        "name": "ORTTP 官方源",
        "identifier": "com.sny.orttp.source",
        "subtitle": "Windows & iOS 局域网图文互传",
        "description": "ORTTP 自签订阅源，由 GitHub Actions 自动构建并同步最新版本。",
        "iconURL": args.icon_url,
        "sourceURL": args.source_url,
        "apps": [app_entry],
    }

    source_path.write_text(json.dumps(payload, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")


if __name__ == "__main__":
    main()
