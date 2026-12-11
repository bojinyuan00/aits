#!/usr/bin/env python3
"""检查仓库文档：断链、失效锚点，以及文档地图是否漏列文档。

用法：在仓库任意位置执行 `python3 scripts/check-docs.py`。发现问题时逐条列出并以状态码 1 退出。
只依赖 Python 标准库。锚点按 GitHub 的标题锚点规则生成，只识别 `#` 开头的标题。
"""

import os
import re
import sys
import unicodedata
from pathlib import Path
from urllib.parse import unquote

REPO_ROOT = Path(__file__).resolve().parent.parent
DOC_MAP = REPO_ROOT / "docs" / "README.md"
SKIP_DIRS = {".git", "node_modules", "vendor", ".idea", ".vscode"}

FENCE_RE = re.compile(r"^ {0,3}(`{3,}|~{3,})")
HEADING_RE = re.compile(r"^ {0,3}#{1,6}(?:\s+(.*?))?\s*$")
INLINE_CODE_RE = re.compile(r"(`+)(.+?)\1")
LINK_RE = re.compile(r"!?\[[^\]]*\]\(\s*(<[^>]*>|[^)\s]+)(?:\s+\"[^\"]*\")?\s*\)")
HTML_ID_RE = re.compile(r"<a\s+[^>]*(?:id|name)=\"([^\"]+)\"", re.IGNORECASE)
SCHEME_RE = re.compile(r"^[a-zA-Z][a-zA-Z0-9+.-]*:|^//")


def find_markdown_files():
    """返回仓库内所有 Markdown 文件，跳过 .git 和依赖目录。"""
    files = []
    for dirpath, dirnames, filenames in os.walk(REPO_ROOT):
        dirnames[:] = sorted(d for d in dirnames if d not in SKIP_DIRS)
        files.extend(Path(dirpath) / name for name in sorted(filenames) if name.endswith(".md"))
    return files


def content_lines(path):
    """逐行返回 (行号, 原文, 去掉行内代码的文本)，跳过围栏代码块。"""
    fence = None
    for number, line in enumerate(path.read_text(encoding="utf-8").splitlines(), start=1):
        match = FENCE_RE.match(line)
        if fence is None and match:
            fence = match.group(1)
            continue
        if fence is not None:
            if match and match.group(1)[0] == fence[0] and len(match.group(1)) >= len(fence):
                fence = None
            continue
        yield number, line, INLINE_CODE_RE.sub(lambda m: " " * len(m.group(0)), line)


def heading_slug(text):
    """按 GitHub 规则把标题文字转换成锚点。"""
    text = re.sub(r"\[([^\]]*)\]\([^)]*\)", r"\1", text)
    text = re.sub(r"\s+#+$", "", text.replace("`", "")).strip().lower()
    kept = (ch for ch in text if ch in " -_" or unicodedata.category(ch)[0] in "LMN")
    return "".join(kept).replace(" ", "-")


_anchor_cache = {}


def anchors_of(path):
    """返回文件内全部可跳转的锚点，同名标题依次加 -1、-2 后缀。"""
    if path not in _anchor_cache:
        anchors, seen = set(), {}
        for _, raw, line in content_lines(path):
            anchors.update(HTML_ID_RE.findall(line))
            match = HEADING_RE.match(raw)
            if not match:
                continue
            slug = heading_slug(match.group(1) or "")
            count = seen.get(slug, 0)
            anchors.add(slug if count == 0 else f"{slug}-{count}")
            seen[slug] = count + 1
        _anchor_cache[path] = anchors
    return _anchor_cache[path]


def local_links(path):
    """返回文件中指向仓库内的链接：(行号, 原始链接, 目标路径, 锚点)。"""
    for number, _, line in content_lines(path):
        for raw in LINK_RE.findall(line):
            link = raw[1:-1] if raw.startswith("<") else raw
            if SCHEME_RE.match(link):
                continue
            target, _, anchor = link.partition("#")
            target = unquote(target)
            if not target:
                resolved = path
            elif target.startswith("/"):
                resolved = REPO_ROOT / target.lstrip("/")
            else:
                resolved = path.parent / target
            yield number, link, Path(os.path.normpath(resolved)), unquote(anchor)


def relative(path):
    """返回相对仓库根目录的路径，用于输出。"""
    return path.relative_to(REPO_ROOT).as_posix()


def check_links(files):
    """检查所有文档的相对链接和锚点，返回问题列表。"""
    problems = []
    for path in files:
        for number, link, target, anchor in local_links(path):
            where = f"{relative(path)}:{number}"
            if not target.exists():
                problems.append(f"{where} 链接的文件不存在：{link}")
            elif anchor and target.suffix == ".md" and anchor not in anchors_of(target):
                problems.append(f"{where} 链接的锚点不存在：{link}")
    return problems


def check_doc_map(files):
    """检查文档地图是否列出了全部 Markdown 文件，返回问题列表。"""
    if not DOC_MAP.exists():
        return [f"缺少文档地图：{relative(DOC_MAP)}"]
    listed = {target for _, _, target, _ in local_links(DOC_MAP)}
    return [
        f"{relative(path)} 没有列入文档地图 {relative(DOC_MAP)}"
        for path in files
        if path not in listed
    ]


def main():
    files = find_markdown_files()
    problems = check_links(files) + check_doc_map(files)
    for problem in problems:
        print(problem)
    if problems:
        print(f"文档检查未通过：{len(problems)} 个问题，共检查 {len(files)} 份文档。")
        return 1
    print(f"文档检查通过：{len(files)} 份文档，链接和文档地图均无问题。")
    return 0


if __name__ == "__main__":
    sys.exit(main())
