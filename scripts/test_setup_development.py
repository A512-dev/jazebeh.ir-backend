"""Exercise platform detection and Go installation without host mutations."""

import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path


class SetupDevelopmentPlatformTests(unittest.TestCase):
    def run_setup(self, release, *, system="Linux", go_installed=True):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            scripts = root / "scripts"
            scripts.mkdir()
            config = root / "config"
            config.mkdir()
            (config / "development.env.example").write_text("APP_ENV=development\n")
            os_release = root / "os-release"
            os_release.write_text(release)
            source = Path(__file__).with_name("setup-development.sh").read_text()
            script = scripts / "setup-development.sh"
            script.write_text(source.replace("/etc/os-release", str(os_release)))

            commands = root / "bin"
            commands.mkdir()
            for name in ("bash", "dirname", "cp", "chmod", "cut", "ln"):
                (commands / name).symlink_to(shutil.which(name))

            def stub(name, body):
                path = commands / name
                path.write_text("#!/usr/bin/env bash\nset -eu\n" + body + "\n")
                path.chmod(0o755)

            stub("uname", f"printf '%s\\n' '{system}'")
            stub("sw_vers", "printf '14.0\\n'")
            for name in ("python3", "psql", "redis-cli"):
                stub(name, "exit 0")
            if go_installed:
                stub("go", "exit 0")
            stub(
                "sudo",
                'printf "%s\\n" "$*" >> "$INSTALL_LOG"\n'
                'case "$*" in\n'
                '  "pacman -Syu --needed go"|"apt-get install -y golang-go")\n'
                '    ln -s "$TEST_BIN/python3" "$TEST_BIN/go" ;;\n'
                '  "apt-get update") ;;\n'
                '  *) exit 99 ;;\n'
                'esac',
            )
            install_log = root / "install.log"
            result = subprocess.run(
                [str(commands / "bash"), str(script)],
                env={
                    **os.environ,
                    "PATH": str(commands),
                    "TEST_BIN": str(commands),
                    "INSTALL_LOG": str(install_log),
                },
                capture_output=True,
                text=True,
                timeout=10,
            )
            calls = install_log.read_text() if install_log.exists() else ""
            created_env = (root / ".env.development").exists()
            return result, calls, created_env

    def test_supported_platforms_reach_environment_setup_with_existing_go(self):
        for release, system in (
            ("ID=arch\nBUILD_ID=rolling\n", "Linux"),
            ("ID=ubuntu\nVERSION_ID=24.04\n", "Linux"),
            ("ID=ubuntu\nVERSION_ID=26.04\n", "Linux"),
            ("", "Darwin"),
        ):
            with self.subTest(release=release, system=system):
                result, calls, created = self.run_setup(release, system=system)
                self.assertEqual(result.returncode, 1, result.stderr)
                self.assertIn("Created .env.development", result.stdout)
                self.assertTrue(created)
                self.assertEqual(calls, "")

    def test_arch_without_version_installs_go_with_pacman(self):
        result, calls, created = self.run_setup("ID=arch\n", go_installed=False)
        self.assertIn("Created .env.development", result.stdout, result.stderr)
        self.assertTrue(created)
        self.assertEqual(calls, "pacman -Syu --needed go\n")

    def test_ubuntu_installs_go_with_apt(self):
        result, calls, created = self.run_setup(
            "ID=ubuntu\nVERSION_ID=24.04\n", go_installed=False
        )
        self.assertIn("Created .env.development", result.stdout, result.stderr)
        self.assertTrue(created)
        self.assertEqual(calls, "apt-get update\napt-get install -y golang-go\n")

    def test_unsupported_linux_is_rejected_before_installing(self):
        for release in (
            "ID=ubuntu\nVERSION_ID=22.04\n",
            "ID=ubuntu\n",
            "ID=fedora\nVERSION_ID=43\n",
        ):
            with self.subTest(release=release):
                result, calls, created = self.run_setup(release, go_installed=False)
                self.assertEqual(result.returncode, 1)
                self.assertIn("required" if "ubuntu" in release else "Supported Linux", result.stderr)
                self.assertFalse(created)
                self.assertEqual(calls, "")


if __name__ == "__main__":
    unittest.main()
