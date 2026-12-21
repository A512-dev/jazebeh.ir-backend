import os
from pathlib import Path
import sqlite3
import subprocess
import tempfile
import unittest


SCRIPTS = Path(__file__).resolve().parents[1] / "scripts"


class DeploymentGuardsTest(unittest.TestCase):
    def test_disk_threshold(self):
        with tempfile.TemporaryDirectory() as directory:
            for name, body in {
                "df": 'echo header; echo "volume 100 90 10 ${USAGE}% /"',
                "logger": 'echo "alert $*"',
                "systemctl": 'echo "$*"',
            }.items():
                command = Path(directory, name)
                command.write_text("#!/bin/sh\n" + body + "\n")
                command.chmod(0o755)
            for usage in (70, 80, 89, 90, 99):
                with self.subTest(usage=usage):
                    result = subprocess.run(
                        ["bash", SCRIPTS / "check-disk-headroom.sh"],
                        env={**os.environ, "PATH": directory + ":" + os.environ["PATH"], "USAGE": str(usage)},
                        capture_output=True, text=True,
                    )
                    self.assertEqual(result.returncode, int(usage >= 90))
                    self.assertEqual("alert" in result.stdout, usage >= 90)
                    self.assertEqual("stop external-shortlink.service" in result.stdout, usage >= 90)

    def test_legacy_queue(self):
        with tempfile.TemporaryDirectory() as directory:
            env_file = Path(directory, "service.env")
            queue = Path(directory, "custom queue.sqlite3")
            env_file.write_text(f"EXTERNAL_SHORTLINK_SPOOL_PATH={queue}\n")
            # Load the deployment functions without running the root-only entry point.
            source = (SCRIPTS / "deploy-debian-12.sh").read_text().removesuffix("main\n")
            source = source.replace("readonly SERVICE_ENV='/etc/external-shortlink.env'", 'readonly SERVICE_ENV="$TEST_SERVICE_ENV"')

            def check():
                return subprocess.run(
                    ["bash", "-c", source + "\nverify_legacy_spool_empty", "test"],
                    env={**os.environ, "TEST_SERVICE_ENV": str(env_file)},
                    capture_output=True, text=True,
                )

            self.assertEqual(check().returncode, 0)
            self.assertFalse(queue.exists())
            with sqlite3.connect(queue) as db:
                db.execute("CREATE TABLE click_spool (event_id TEXT)")
                self.assertEqual(check().returncode, 0)
                db.execute("INSERT INTO click_spool VALUES ('pending')")
                db.commit()
                self.assertNotEqual(check().returncode, 0)
                self.assertEqual(db.execute("SELECT count(*) FROM click_spool").fetchone()[0], 1)
                db.execute("DELETE FROM click_spool")
                db.commit()
                self.assertEqual(check().returncode, 0)


if __name__ == "__main__":
    unittest.main()
