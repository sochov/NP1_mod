import importlib.util
import pathlib
import unittest
import tempfile
spec = importlib.util.spec_from_file_location('postboot', pathlib.Path(__file__).resolve().parents[1] / 'tools/device/postboot.py')
postboot = importlib.util.module_from_spec(spec)
spec.loader.exec_module(postboot)


class PostbootTests(unittest.TestCase):
    def test_early_pics_block_preserves_vendor_script(self):
        original = '#! /bin/sh\n# Vendor setup\nsleep 10\n\n' + postboot.BLOCK + '\n'
        added = postboot.transform(original, 'add', postboot.PICS_RT_BLOCK)
        self.assertEqual(added, '#! /bin/sh\n' + postboot.PICS_RT_BLOCK + '\n' + original.split('\n', 1)[1])
        self.assertEqual(added, postboot.transform(added, 'add', postboot.PICS_RT_BLOCK))
        self.assertEqual(original, postboot.transform(added, 'remove', postboot.PICS_RT_BLOCK))

    def test_early_pics_block_preserves_shebangless_owner_recovery_script(self):
        original = '\n# NP1_OWNER_RECOVERY_SERVICE_V1\n/bin/true\n'
        added = postboot.transform(original, 'add', postboot.PICS_RT_BLOCK)
        self.assertEqual(added, postboot.PICS_RT_BLOCK + '\n' + original)
        self.assertEqual(added, postboot.transform(added, 'add', postboot.PICS_RT_BLOCK))
        self.assertEqual(original, postboot.transform(added, 'remove', postboot.PICS_RT_BLOCK))

    def test_early_pics_block_rejects_unknown_shebangless_script(self):
        with self.assertRaises(ValueError):
            postboot.transform('\n# unknown fragment\n', 'add', postboot.PICS_RT_BLOCK)

    def test_uplink_boot_block_migrates_to_the_settings_path(self):
        original = '#!/bin/sh\n' + postboot.UPLINK_BLOCK_LEGACY + '\n'
        updated = postboot.transform(original, 'add', postboot.UPLINK_BLOCK)
        self.assertIn('restart np1-control-uplink-settings.path', updated)
        self.assertIn('if test -f /etc/systemd/system/np1-control-uplink-settings.path', updated)
        self.assertEqual(updated, postboot.transform(updated, 'add', postboot.UPLINK_BLOCK))
        removed = postboot.transform(original, 'remove', postboot.UPLINK_BLOCK)
        self.assertNotIn('NP1_CONTROL_CENTER_UPLINK', removed)

    def test_known_ap_block_migrates_without_touching_foreign_text(self):
        text='#!/bin/sh\necho vendor\n'+postboot.AP_BLOCK_LEGACY+'\n# OTHER_OWNER\n'
        after=postboot.transform(text,'add',postboot.AP_BLOCK)
        self.assertIn('touch /run/xtables.lock',after)
        self.assertIn('# OTHER_OWNER',after)
        self.assertEqual(after,postboot.transform(after,'add',postboot.AP_BLOCK))
        unknown=text.replace('systemctl daemon-reload','echo altered')
        with self.assertRaises(ValueError):postboot.transform(unknown,'add',postboot.AP_BLOCK)
    def test_all_feature_blocks_preserve_each_other(self):
        blocks=(postboot.BLOCK,postboot.VPN_BLOCK,postboot.LED_BLOCK,postboot.MODEM_BLOCK,postboot.NATIVE_BLOCK,postboot.AP_BLOCK,postboot.APN_BLOCK,postboot.PLATE_BLOCK,postboot.OTA_GUARD_BLOCK,postboot.UPLINK_BLOCK)
        value='#!/bin/sh\necho vendor\n'
        for block in blocks:
            value=postboot.transform(value,'add',block)
            self.assertEqual(value,postboot.transform(value,'add',block))
        for block in blocks:
            self.assertIn(block,value)
        for block in reversed(blocks):
            value=postboot.transform(value,'remove',block)
        self.assertIn('echo vendor',value)
        self.assertNotIn('NP1_CONTROL_CENTER',value)
    def test_updater_block_starts_before_the_owner_workers(self):
        original = '#!/bin/sh\necho vendor\n\n' + postboot.BLOCK + '\n\n' + postboot.VPN_BLOCK + '\n'
        added = postboot.transform(original, 'add', postboot.UPDATE_BLOCK)
        self.assertLess(added.index(postboot.UPDATE_BLOCK), added.index(postboot.BLOCK))
        self.assertLess(added.index('np1-control-update-recover.service'), added.index('restart np1-control-update.service'))
        self.assertEqual(added, postboot.transform(added, 'add', postboot.UPDATE_BLOCK))
        self.assertEqual(original, postboot.transform(added, 'remove', postboot.UPDATE_BLOCK))
        self.assertEqual(original, postboot.transform(original, 'remove', postboot.UPDATE_BLOCK))
    def test_redeploy_and_uninstall_leave_no_blank_lines(self):
        original = '#!/bin/sh\necho vendor\n\n# NP1_OWNER_USB_ROOT_ADB_V1\nfi\n'
        install = (postboot.PICS_RT_BLOCK, postboot.AP_BLOCK, postboot.NATIVE_BLOCK, postboot.PLATE_BLOCK, postboot.BLOCK, postboot.LED_BLOCK, postboot.MODEM_BLOCK, postboot.APN_BLOCK, postboot.OTA_GUARD_BLOCK, postboot.UPLINK_BLOCK, postboot.VPN_BLOCK, postboot.UPDATE_BLOCK)
        value = original
        for block in install:
            value = postboot.transform(value, 'add', block)
        installed = value
        for block in install[:-2]:
            value = postboot.transform(value, 'add', block)
        self.assertEqual(len(installed), len(value))
        for block in (postboot.UPDATE_BLOCK, postboot.PICS_RT_BLOCK, postboot.UPLINK_BLOCK, postboot.OTA_GUARD_BLOCK, postboot.PLATE_BLOCK, postboot.APN_BLOCK, postboot.AP_BLOCK, postboot.NATIVE_BLOCK, postboot.VPN_BLOCK, postboot.LED_BLOCK, postboot.MODEM_BLOCK, postboot.BLOCK):
            value = postboot.transform(value, 'remove', block)
        self.assertEqual(original, value)
    def test_standard_install_starts_the_updater_after_a_reboot(self):
        root = pathlib.Path(__file__).resolve().parents[1] / 'tools/device'
        install = (root / 'update-install.sh').read_text(encoding='utf-8')
        standard = install[install.index('    systemctl enable $SERVICES'):]
        self.assertIn('python3 tools/postboot.py add-update', standard[:standard.index('\nfi\n')])
        self.assertIn('if test ! -f "$BACKUP/postboot-update"; then python3 "$STAGE/tools/postboot.py" remove-update; fi', install)
        self.assertIn('python3 "$(dirname "$0")/postboot.py" remove-update', (root / 'update-remove.sh').read_text(encoding='utf-8'))
        self.assertIn("grep -q '^# BEGIN NP1_CONTROL_CENTER_UPDATE_V1$' /overlay/etc/init.post_boot.sh", (root / 'verify.sh').read_text(encoding='utf-8'))
        # A redeploy repairs standard installations made by earlier builds.
        redeploy = (root / 'install.sh').read_text(encoding='utf-8')
        redeploy = redeploy[redeploy.index('    sh tools/verify.sh --fresh\nelse\n'):]
        self.assertIn('python3 tools/postboot.py add-update', redeploy[:redeploy.index('    sh tools/verify.sh\nfi\n')])
    def test_atomic_persistent_target_and_live_target(self):
        with tempfile.TemporaryDirectory() as directory:
            root=pathlib.Path(directory)
            persistent=root/'upper.sh'
            live=root/'live.sh'
            for path in (persistent,live):
                path.write_text('#!/bin/sh\necho vendor\n',encoding='utf8')
                postboot.update_target(str(path),'add',postboot.BLOCK)
                self.assertIn(postboot.BLOCK,path.read_text(encoding='utf8'))
                postboot.update_target(str(path),'remove',postboot.BLOCK)
                self.assertNotIn(postboot.BEGIN,path.read_text(encoding='utf8'))
    def test_failed_write_leaves_no_partial_copy(self):
        with tempfile.TemporaryDirectory() as directory:
            target = pathlib.Path(directory) / 'post.sh'
            target.write_text('#!/bin/sh\necho vendor\n', encoding='utf8')
            fsync = postboot.os.fsync
            def full(_):
                raise OSError(28, 'No space left on device')
            postboot.os.fsync = full
            try:
                with self.assertRaises(OSError):
                    postboot.update_target(str(target), 'add', postboot.BLOCK)
            finally:
                postboot.os.fsync = fsync
            self.assertEqual(['post.sh'], sorted(p.name for p in target.parent.iterdir()))
            self.assertEqual('#!/bin/sh\necho vendor\n', target.read_text(encoding='utf8'))
    def test_idempotent_preserves_other_owner_hooks(self):
        original = '#!/bin/sh\necho vendor\n# OTHER_OWNER_BLOCK\necho keep\n'
        added = postboot.transform(original, 'add')
        self.assertEqual(added, postboot.transform(added, 'add'))
        removed = postboot.transform(added, 'remove')
        self.assertIn('# OTHER_OWNER_BLOCK\necho keep', removed)
        self.assertNotIn(postboot.BEGIN, removed)
    def test_refuses_unrecognized_existing_block(self):
        with self.assertRaises(ValueError):
            postboot.transform(postboot.BEGIN + '\necho unexpected\n' + postboot.END, 'add')
    def test_refuses_unpaired_marker(self):
        with self.assertRaises(ValueError):
            postboot.transform(postboot.BEGIN, 'remove')
if __name__ == '__main__':
    unittest.main()
