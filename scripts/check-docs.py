#!/usr/bin/env python3
"""检查仓库文档：断链、失效锚点，以及文档地图是否漏列文档。

用法：
    python3 scripts/check-docs.py              检查当前仓库的工作区
    python3 scripts/check-docs.py --root DIR   检查指定目录，提交钩子用它检查暂存区快照

发现问题时逐条列出并以状态码 1 退出。只依赖 Python 标准库，测试见 scripts/test_check_docs.py。

支持的 Markdown 写法（本仓库文档只使用这些写法，超出部分可能漏报或误报）：
- 标题：`#` 开头的标题和下划线式（`===`、`---`）标题。锚点按 GitHub 规则生成：取渲染后的文字，
  去掉行内代码的反引号、链接和强调标记，转小写，只保留字母、数字、空格、`-` 和 `_`，空格换成 `-`；
  同名锚点依次加 `-1`、`-2`，并避开已经存在的锚点。另识别 `<a id="...">` 和 `<a name="...">`。
- 链接：行内链接 `[文字](目标)`、尖括号目标、目标中一层成对的括号、引用式链接的定义 `[标签]: 目标`。
  忽略围栏代码块和行内代码中的内容，忽略带协议的外部链接，去掉目标中的查询串，
  不检查 GitHub 行号锚点（如 `#L10`）。
- 文档地图：只统计 docs/README.md 中“目录”一节里的链接。
"""

import argparse
import os
import re
import sys
import unicodedata
from pathlib import Path
from urllib.parse import unquote

DEFAULT_ROOT = Path(__file__).resolve().parent.parent
DOC_MAP = Path("docs") / "README.md"
DOC_MAP_SECTION = "目录"
SKIP_DIRS = {".git", "node_modules", "vendor", ".idea", ".vscode",
             ".venv", ".pytest_cache", ".ruff_cache"}

FENCE_RE = re.compile(r"^ {0,3}(`{3,}|~{3,})(.*)$")
ATX_HEADING_RE = re.compile(r"^ {0,3}(#{1,6})(?:[ \t]+(.*?))?[ \t]*$")
SETEXT_UNDERLINE_RE = re.compile(r"^ {0,3}(=+|-+)[ \t]*$")
INLINE_CODE_RE = re.compile(r"(`+)(.+?)\1")
LINK_TARGET = r"(<[^>\n]*>|(?:[^\s()]|\([^\s()]*\))+)"
LINK_TAIL = r"\]\(\s*" + LINK_TARGET + r"(?:\s+(?:\"[^\"]*\"|'[^']*'))?\s*\)"
INLINE_LINK_RE = re.compile(LINK_TAIL)
RENDERED_LINK_RE = re.compile(r"!?\[([^\]]*)" + LINK_TAIL)
REFERENCE_DEF_RE = re.compile(r"^ {0,3}\[[^\]]+\]:\s*" + LINK_TARGET)
HTML_ID_RE = re.compile(r"<a\s[^>]*?\b(?:id|name)\s*=\s*(?:\"([^\"]+)\"|'([^']+)')", re.IGNORECASE)
SCHEME_RE = re.compile(r"^[a-zA-Z][a-zA-Z0-9+.-]*:|^//")
LINE_ANCHOR_RE = re.compile(r"^L\d+(?:C\d+)?(?:-L\d+(?:C\d+)?)?$")


def find_markdown_files(root):
    """返回 root 下所有 Markdown 文件，跳过 .git 和依赖目录。"""
    files = []
    for dirpath, dirnames, filenames in os.walk(root):
        dirnames[:] = sorted(d for d in dirnames if d not in SKIP_DIRS)
        files.extend(Path(dirpath) / name for name in sorted(filenames) if name.endswith(".md"))
    return files


def blank_inline_code(line):
    """把行内代码整段替换成空格，保持列位置不变。"""
    return INLINE_CODE_RE.sub(lambda m: " " * len(m.group(0)), line)


def content_lines(path):
    """逐行返回 (行号, 原文, 去掉行内代码的文本)，跳过围栏代码块。"""
    fence = None
    for number, line in enumerate(path.read_text(encoding="utf-8").splitlines(), start=1):
        match = FENCE_RE.match(line)
        if fence is None:
            if match and not (match.group(1)[0] == "`" and "`" in match.group(2)):
                fence = match.group(1)
                continue
            yield number, line, blank_inline_code(line)
        elif (
            match
            and match.group(1)[0] == fence[0]
            and len(match.group(1)) >= len(fence)
            and not match.group(2).strip()
        ):
            fence = None


def strip_inline_markup(text):
    """返回标题渲染后的文字：去掉链接、图片、强调和删除线标记，行内代码只保留内容。"""
    parts = re.split(r"(`+)(.+?)\1", text)
    rendered = []
    for index in range(0, len(parts), 3):
        plain = parts[index]
        plain = RENDERED_LINK_RE.sub(r"\1", plain)
        plain = re.sub(r"<[^>]+>", "", plain)
        plain = plain.replace("~~", "").replace("*", "")
        plain = re.sub(r"(?<!\w)_+|_+(?!\w)", "", plain)
        rendered.append(plain)
        if index + 2 < len(parts):
            rendered.append(parts[index + 2])
    return "".join(rendered)


def heading_slug(text):
    """按 GitHub 规则把标题文字转换成锚点，不处理重名。"""
    text = re.sub(r"[ \t]+#+[ \t]*$", "", text)
    text = strip_inline_markup(text).strip().lower()
    kept = (ch for ch in text if ch in " -_" or unicodedata.category(ch)[0] in "LMN")
    return "".join(kept).replace(" ", "-")


class Slugger:
    """为同一文件内的标题分配唯一锚点，规则与 GitHub 使用的 github-slugger 一致。"""

    def __init__(self):
        self.occurrences = {}

    def slug(self, text):
        original = heading_slug(text)
        result = original
        while result in self.occurrences:
            self.occurrences[original] += 1
            result = f"{original}-{self.occurrences[original]}"
        self.occurrences[result] = 0
        return result


def headings_of(path):
    """返回文件中的标题：[(行号, 标题文字)]，包括 `#` 标题和下划线式标题。

    下划线式标题可以跨多行，文字是下划线之前整段的各行，用换行连接，生成锚点时换行被去掉。
    """
    headings = []
    paragraph = []
    last_number = None
    for number, raw, _ in content_lines(path):
        atx = ATX_HEADING_RE.match(raw)
        if atx:
            headings.append((number, atx.group(2) or ""))
            paragraph = []
            continue
        is_continuation = paragraph and last_number == number - 1
        if is_continuation and SETEXT_UNDERLINE_RE.match(raw):
            headings.append((number - len(paragraph), "\n".join(paragraph)))
            paragraph = []
            continue
        is_paragraph_text = raw.strip() and not re.match(r"^ {0,3}([-*+>|]|\d+[.)])", raw)
        if not is_paragraph_text:
            paragraph = []
        elif is_continuation:
            paragraph.append(raw.strip())
        else:
            paragraph = [raw.strip()]
        last_number = number
    return headings


_anchor_cache = {}


def anchors_of(path):
    """返回文件内全部可跳转的锚点。"""
    if path not in _anchor_cache:
        slugger = Slugger()
        anchors = {slugger.slug(text) for _, text in headings_of(path)}
        for _, _, line in content_lines(path):
            for double_quoted, single_quoted in HTML_ID_RE.findall(line):
                anchors.add(double_quoted or single_quoted)
        _anchor_cache[path] = anchors
    return _anchor_cache[path]


def link_targets(line):
    """返回一行正文中的链接目标，包括行内链接和引用式链接的定义。"""
    targets = [m.group(1) for m in INLINE_LINK_RE.finditer(line)]
    definition = REFERENCE_DEF_RE.match(line)
    if definition:
        targets.append(definition.group(1))
    return targets


def local_links(path, root, lines=None):
    """返回文件中指向仓库内的链接：(行号, 原始链接, 目标路径, 锚点)。"""
    for number, _, line in lines if lines is not None else content_lines(path):
        for raw in link_targets(line):
            link = raw[1:-1] if raw.startswith("<") else raw
            if SCHEME_RE.match(link):
                continue
            target, _, anchor = link.partition("#")
            target = unquote(target.split("?", 1)[0])
            if not target:
                resolved = path
            elif target.startswith("/"):
                resolved = root / target.lstrip("/")
            else:
                resolved = path.parent / target
            yield number, link, Path(os.path.normpath(resolved)), unquote(anchor)


def check_links(files, root):
    """检查所有文档的相对链接和锚点，返回问题列表。"""
    problems = []
    for path in files:
        for number, link, target, anchor in local_links(path, root):
            where = f"{path.relative_to(root).as_posix()}:{number}"
            if not target.exists():
                problems.append(f"{where} 链接的文件不存在：{link}")
            elif (
                anchor
                and target.suffix == ".md"
                and not LINE_ANCHOR_RE.match(anchor)
                and anchor not in anchors_of(target)
            ):
                problems.append(f"{where} 链接的锚点不存在：{link}")
    return problems


def doc_map_section_lines(doc_map):
    """返回文档地图中“目录”一节的正文行。"""
    inside = False
    for number, raw, line in content_lines(doc_map):
        heading = ATX_HEADING_RE.match(raw)
        if heading and len(heading.group(1)) <= 2:
            inside = heading_slug(heading.group(2) or "") == heading_slug(DOC_MAP_SECTION)
            continue
        if inside:
            yield number, raw, line


def check_doc_map(files, root):
    """检查文档地图的“目录”一节是否恰好列出每份 Markdown 文件一次，返回问题列表。"""
    doc_map = root / DOC_MAP
    if not doc_map.exists():
        return [f"缺少文档地图：{DOC_MAP.as_posix()}"]
    section = list(doc_map_section_lines(doc_map))
    if not section:
        return [f"文档地图 {DOC_MAP.as_posix()} 缺少“{DOC_MAP_SECTION}”一节"]
    counts = {}
    for _, _, target, _ in local_links(doc_map, root, section):
        counts[target] = counts.get(target, 0) + 1
    problems = []
    for path in files:
        name = path.relative_to(root).as_posix()
        if counts.get(path, 0) == 0:
            problems.append(f"{name} 没有列入文档地图 {DOC_MAP.as_posix()}")
        elif counts[path] > 1:
            problems.append(f"{name} 在文档地图中重复列出 {counts[path]} 次")
    return problems


def run(root):
    """检查 root 下的全部文档，返回 (文档数, 问题列表)。"""
    _anchor_cache.clear()
    files = find_markdown_files(root)
    return len(files), check_links(files, root) + check_doc_map(files, root)


def main():
    parser = argparse.ArgumentParser(description="检查文档的断链、失效锚点和文档地图漏项。")
    parser.add_argument("--root", type=Path, default=DEFAULT_ROOT, help="要检查的仓库根目录")
    root = Path(os.path.normpath(parser.parse_args().root.resolve()))
    count, problems = run(root)
    for problem in problems:
        print(problem)
    if problems:
        print(f"文档检查未通过：{len(problems)} 个问题，共检查 {count} 份文档。")
        return 1
    print(f"文档检查通过：{count} 份文档，链接和文档地图均无问题。")
    return 0


if __name__ == "__main__":
    sys.exit(main())
