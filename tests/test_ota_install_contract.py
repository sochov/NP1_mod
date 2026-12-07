import pathlib
import unittest


ROOT = pathlib.Path(__file__).resolve().parents[1]


class OTAInstallContract(unittest.TestCase):
    def read(self, relative):
        return (ROOT / relative).read_text(encoding="utf8")

    def test_both_fresh_install_paths_initialize_and_verify_prevention(self):
        for relative in ("tools/device/install.sh", "tools/device/install-owner-recovery.sh"):
            text = self.read(relative)
            self.assertIn("--mode ota-policy --ota-action install", text, relative)
            self.assertIn('ota-policy.sh" guard-check', text, relative)
            self.assertLess(text.index("--mode ota-policy --ota-action install"), text.index('ota-policy.sh" guard-check'), relative)
            self.assertLess(text.index('ota-policy.sh" guard-check'), text.index("sh tools/verify.sh"), relative)

    def test_owner_recovery_rollback_restores_original_ota_choice(self):
        text = self.read("tools/device/install-owner-recovery.sh")
        release = 'sh "$STAGE/tools/ota-policy.sh" guard-release'
        uninstall = 'sh "$STAGE/tools/ota-policy.sh" uninstall'
        self.assertLess(text.index(release), text.index(uninstall))

    def test_fresh_install_registers_update_service_before_verification(self):
        for relative in ("tools/device/install.sh", "tools/device/install-owner-recovery.sh"):
            text = self.read(relative)
            self.assertLess(text.index("sh tools/update-install.sh --official"),
                            text.index("sh tools/verify.sh --fresh"), relative)
        updater = self.read("tools/device/update-install.sh")
        self.assertIn("repository=sochov/NP1_mod", updater)
        self.assertIn('IFS= read -r key < "$STAGE/tools/official-update.pub"', updater)
        self.assertRegex(self.read("tools/device/official-update.pub"), r"^[0-9a-f]{64}\n$")
        verify = self.read("tools/device/verify.sh")
        self.assertIn("/api/v1/system/np1cc-update", verify)
        self.assertIn("\"allow4G\":false", verify)

    def test_owner_recovery_starts_ota_guard_and_registers_updater_boot_units(self):
        installer = self.read("tools/device/install-owner-recovery.sh")
        workers = next(line for line in installer.splitlines() if line.startswith("workers='"))
        self.assertIn("ota-guard", workers.split("'", 2)[1].split())
        self.assertIn('ln -s "$UNITS/$unit" "$OWNER_WANTS/$unit"', self.read("tools/device/update-install.sh"))
        self.assertIn('test "$(readlink "$link")" = "$UNITS/$unit"', self.read("tools/device/update-remove.sh"))

    def test_web_update_refreshes_the_private_guard_binary(self):
        text = self.read("tools/device/web-worker-update.sh")
        self.assertGreaterEqual(text.count("systemctl restart np1-control-ota-guard.service"), 2)
        self.assertIn('ota-policy.sh" guard-check', text)
        self.assertIn("Web/broker and OTA guard updated", text)

    def test_verify_requires_a_fresh_consistent_guard_report(self):
        text = self.read("tools/device/verify.sh")
        self.assertIn("systemctl is-active --quiet np1-control-ota-guard.service", text)
        self.assertIn("/run/np1-control/ota-guard.json", text)
        self.assertIn("OTA guard report is stale", text)
        self.assertIn("OTA prevention layers are incomplete", text)


if __name__ == "__main__":
    unittest.main()
