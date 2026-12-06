"""Keep the read-only console list aligned with the pinned scripts without importing them."""
import ast
import re
import unittest
from html import unescape
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
SOURCE = ROOT / 'extensions/third_party/workbuddy_daily'


def literal(tree, name):
    return ast.literal_eval(next(node.value for node in tree.body
                                 if isinstance(node, ast.Assign)
                                 and getattr(node.targets[0], 'id', None) == name))


class DailyCatalogTests(unittest.TestCase):
    def test_display_names_follow_upstream(self):
        cn = ast.parse((SOURCE / 'workbuddy_daily.py').read_text(encoding='utf-8'))
        intl = ast.parse((SOURCE / 'workbuddy_intl_daily.py').read_text(encoding='utf-8'))
        labels = literal(cn, 'TASK_NAME_CN')
        # Archived by upstream.
        del labels['school_season'], labels['Expert_Philanthropy']
        for node in ast.walk(cn):
            if (isinstance(node, ast.Call) and getattr(node.func, 'id', None) == '_run'
                    and isinstance(node.args[0], ast.Constant) and isinstance(node.args[1], ast.List)):
                for code in ast.literal_eval(node.args[1]):
                    labels.setdefault(code, node.args[0].value)
        campaigns = literal(cn, 'CAMPAIGN_SPECS')
        expected = {
            'cn': [*labels.values(), '活跃上报', '猫猫旅行', '盲盒',
                   *(task['label'] for spec in campaigns for task in spec['tasks'])],
            'intl': ['每日签到', '活跃上报', '账号保活', '网页对话',
                     *literal(intl, 'GROWTH_TASK_LABELS').values()],
        }
        html = (ROOT / 'console/web/index.html').read_text(encoding='utf-8')
        for region, names in expected.items():
            with self.subTest(region=region):
                block = re.search(r'<section id="catalog-' + region + r'".*?</section>', html, re.S)
                self.assertIsNotNone(block)
                shown = re.findall(r'<li(?: data-manual)?>([^<]+)', block.group())
                self.assertCountEqual([unescape(name) for name in shown], names)
                self.assertNotRegex(block.group(), r'<(?:input|button)\b')
        for spec in campaigns:
            self.assertIn(spec['label'], html)
