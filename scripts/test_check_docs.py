#!/usr/bin/env python3
"""scripts/check-docs.py 的测试。运行：python3 scripts/test_check_docs.py"""

import importlib.util
import tempfile
import unittest
from pathlib import Path

_spec = importlib.util.spec_from_file_location("check_docs", Path(__file__).with_name("check-docs.py"))
check_docs = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(check_docs)


class SlugTest(unittest.TestCase):
    def test_strips_markup_like_github(self):
        cases = {
            "_italics_": "italics",
            "**粗体** 标题": "粗体-标题",
            "`access_keys` 访问 Key": "access_keys-访问-key",
            "`_raw_` 代码": "_raw_-代码",
            "M01 · 单上游请求转发": "m01--单上游请求转发",
            "[链接文字](other.md) 后缀": "链接文字-后缀",
            "[a](b(1).md)": "a",
            '[a](<b c.md> "标题")': "a",
            "~~删除~~ 线": "删除-线",
            "结尾的井号 ##": "结尾的井号",
        }
        for text, expected in cases.items():
            with self.subTest(text=text):
                self.assertEqual(check_docs.heading_slug(text), expected)

    def test_duplicate_slugs_stay_unique(self):
        slugger = check_docs.Slugger()
        self.assertEqual([slugger.slug(t) for t in ["foo", "foo", "foo-1"]], ["foo", "foo-1", "foo-1-1"])


class RepoTest(unittest.TestCase):
    """在临时目录里构造一个小仓库，运行完整检查。"""

    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.root = Path(self._tmp.name)
        self.write("docs/README.md", "# 文档地图\n\n## 目录\n\n- [README.md](README.md)\n- [a.md](a.md)\n- [b.md](b.md)\n")
        self.write("docs/b.md", "# B\n\n下划线式标题\n------\n\n## 重复\n\n## 重复\n\n<a id='custom'></a>\n")

    def tearDown(self):
        self._tmp.cleanup()

    def write(self, name, text):
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text, encoding="utf-8")

    def problems(self):
        return check_docs.run(self.root)[1]

    def test_ignores_acceptance_artifacts(self):
        self.write("docs/a.md", "# A\n")
        for directory in (".venv", ".pytest_cache", ".ruff_cache"):
            self.write(f"acceptance/{directory}/pkg/README.md", "[link](missing.md)")
        self.assertEqual(self.problems(), [])

    def test_valid_links_pass(self):
        self.write(
            "docs/a.md",
            "# A\n\n"
            "[1](b.md#下划线式标题) [2](b.md#重复-1) [3](b.md#custom) [4](b.md?plain=1)\n"
            "[5](/docs/b.md) [6](<b.md>) [7](b.md#L10-L20) [8](https://example.com/missing.md)\n"
            "[9](#a)\n\n[ref]: b.md#b\n",
        )
        self.assertEqual(self.problems(), [])

    def test_reports_broken_links_and_anchors(self):
        self.write("docs/a.md", "# A\n\n[x](missing.md) [y](b.md#不存在)\n\n[ref]: gone.md\n")
        problems = self.problems()
        self.assertEqual(len(problems), 3, problems)
        self.assertIn("docs/a.md:3 链接的文件不存在：missing.md", problems)
        self.assertIn("docs/a.md:3 链接的锚点不存在：b.md#不存在", problems)
        self.assertIn("docs/a.md:5 链接的文件不存在：gone.md", problems)

    def test_balanced_parentheses_in_target(self):
        self.write("docs/x(1).md", "# X\n")
        self.write("docs/README.md", (self.root / "docs/README.md").read_text() + "- [x](x(1).md)\n")
        self.write("docs/a.md", "# A\n\n[x](x(1).md)\n")
        self.assertEqual(self.problems(), [])

    def test_multiline_setext_heading(self):
        self.write("docs/c.md", "# C\n\n第一行\n第二行\n===\n")
        self.write("docs/README.md", (self.root / "docs/README.md").read_text() + "- [c](c.md)\n")
        self.write("docs/a.md", "# A\n\n[ok](c.md#第一行第二行) [bad](c.md#第二行)\n")
        self.assertEqual(self.problems(), ["docs/a.md:3 链接的锚点不存在：c.md#第二行"])

    def test_ignores_code(self):
        self.write(
            "docs/a.md",
            "# A\n\n`[code](missing.md)`\n\n```text\n[fenced](missing.md)\n``` not a close\n[still fenced](missing.md)\n```\n",
        )
        self.assertEqual(self.problems(), [])

    def test_doc_map_counts_only_directory_section(self):
        self.write("docs/a.md", "# A\n")
        self.write("docs/c.md", "# C\n")
        self.write("docs/README.md", "# 文档地图\n\n[c.md](c.md)\n\n## 目录\n\n- [README.md](README.md)\n- [a.md](a.md)\n- [a.md](a.md)\n- [b.md](b.md)\n")
        problems = self.problems()
        self.assertIn("docs/c.md 没有列入文档地图 docs/README.md", problems)
        self.assertIn("docs/a.md 在文档地图中重复列出 2 次", problems)
        self.assertEqual(len(problems), 2, problems)


if __name__ == "__main__":
    unittest.main()
