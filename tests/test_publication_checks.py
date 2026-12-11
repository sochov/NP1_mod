import importlib.util
from pathlib import Path
import unittest


TOOL = Path(__file__).resolve().parents[1] / 'tools' / 'check-public-tree.py'
SPEC = importlib.util.spec_from_file_location('check_public_tree', TOOL)
public_tree = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(public_tree)


class PublicTreeTests(unittest.TestCase):
    def test_internal_files_and_unreviewed_documents(self):
        for path in ('AGENTS.md', 'docs_private/audit.md', 'docs/field-run.md', 'docs/images/photo.jpg',
                     'resources/device.json', 'artifacts/demo.mp4', 'tools/.env.test', 'tests/a.pcapng'):
            with self.subTest(path=path):
                self.assertIsNotNone(public_tree.path_issue(path))

        for path in ('docs/usage.md', 'docs/images/dashboard-light.png', 'artifacts/.gitkeep', 'resources/.gitkeep'):
            with self.subTest(path=path):
                self.assertIsNone(public_tree.path_issue(path))

    def test_private_references_are_distinct_from_public_links(self):
        for value in (b'docs_private/field-notes.md', rb'Q:\workspace\build', b'/home/test/build'):
            with self.subTest(value=value):
                self.assertIsNotNone(public_tree.PRIVATE_REFERENCE.search(value))
        for value in (b'https://github.com/owner/repo', b'docs_private/', b'/overlay/owner-apps/np1-control'):
            with self.subTest(value=value):
                self.assertIsNone(public_tree.PRIVATE_REFERENCE.search(value))

    def test_tailnet_addresses_are_distinct_from_documentation_addresses(self):
        self.assertTrue(public_tree.has_tailnet_address(b'http://100.64.0.1:80'))
        self.assertTrue(public_tree.has_tailnet_address(b'100.127.255.254'))
        self.assertFalse(public_tree.has_tailnet_address(b'100.128.0.1, 192.0.2.7, 100.80.0.300'))


if __name__ == '__main__':
    unittest.main()
