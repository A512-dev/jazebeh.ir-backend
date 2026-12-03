"""Integration checks using an isolated PostgreSQL cluster and Unix socket."""

import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

SCRIPTS = Path(__file__).resolve().parent


@unittest.skipUnless(all(shutil.which(x) for x in ("initdb", "pg_ctl", "psql")),
                     "PostgreSQL server tools required")
class BootstrapTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.temp = tempfile.TemporaryDirectory(prefix="yamata-pg-")
        cls.root = Path(cls.temp.name)
        cls.env = {
            **os.environ, "APP_ENV": "development", "EXTERNAL_SERVICES_MODE": "mock",
            "DB_HOST": "127.0.0.1", "DB_PORT": "55439",
            "DB_NAME": "test_development", "DB_USER": "test_app",
            "DB_PASSWORD": "test'password\\value",
            "DEVELOPMENT_PG_ADMIN_USER": "bootstrap_admin",
            "DEVELOPMENT_PG_ADMIN_HOST": str(cls.root),
        }
        subprocess.run(["initdb", "-D", str(cls.root / "db"), "-A", "trust",
                        "-U", "bootstrap_admin"], check=True, capture_output=True)
        result = subprocess.run([
            "pg_ctl", "-D", str(cls.root / "db"), "-l", str(cls.root / "log"),
            "-o", f"-k {cls.root} -p 55439 -c listen_addresses=", "-w", "start",
        ], capture_output=True, text=True)
        if result.returncode:
            log = (cls.root / "log").read_text()
            cls.temp.cleanup()
            raise RuntimeError(log)

    @classmethod
    def tearDownClass(cls):
        subprocess.run(["pg_ctl", "-D", str(cls.root / "db"), "-m", "immediate",
                        "-w", "stop"], check=True, capture_output=True)
        cls.temp.cleanup()

    def bootstrap(self, **overrides):
        return subprocess.run(["bash", str(SCRIPTS / "bootstrap-development-postgres.sh")],
                              env={**self.env, **overrides}, capture_output=True, text=True)

    def sql(self, sql, database="postgres", user="bootstrap_admin"):
        return subprocess.run(["psql", "-X", "-v", "ON_ERROR_STOP=1", "-h", str(self.root),
                               "-p", "55439", "-U", user, "-d", database, "-Atc", sql],
                              check=True, capture_output=True, text=True).stdout.strip()

    def test_bootstrap_and_migration_guards(self):
        result = self.bootstrap()
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        password = self.sql("SELECT rolpassword FROM pg_authid WHERE rolname='test_app'")
        result = self.bootstrap(DB_PASSWORD="different-password")
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertEqual(password, self.sql("SELECT rolpassword FROM pg_authid WHERE rolname='test_app'"))
        self.assertEqual(self.sql("SELECT count(*) FROM pg_extension", "test_development"), "6")
        self.assertEqual(self.sql("SELECT rolsuper FROM pg_roles WHERE rolname='test_app'"), "f")

        # Run the real migration entrypoint with a tiny manifest. Extension-owned
        # views must pass the empty check; application views must still fail it.
        fixture = self.root / "fixture"
        (fixture / "scripts").mkdir(parents=True)
        (fixture / "migrations").mkdir()
        for name in ("migrate-development.sh", "migration-manifest.sh", "guard-environment.sh"):
            shutil.copy(SCRIPTS / name, fixture / "scripts" / name)
        (fixture / "migrations" / "run_all_up.sql").write_text("\\i migrations/0001_test.sql\n")
        (fixture / "migrations" / "0001_test.sql").write_text("CREATE TABLE test_table (id serial PRIMARY KEY);\n")
        env = {**self.env, "PGHOST": str(self.root), "PGPORT": "55439",
               "PGDATABASE": "test_development", "PGUSER": "test_app",
               "DEVELOPMENT_MIGRATIONS_ALLOW_REMOTE": "1"}
        command = ["bash", str(fixture / "scripts" / "migrate-development.sh")]
        result = subprocess.run(command, env=env, capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.sql("CREATE VIEW user_view AS SELECT 1 AS id", "test_development", "test_app")
        self.sql("DROP TABLE test_table, yamata_development_migrations", "test_development", "test_app")
        result = subprocess.run(command, env=env, capture_output=True, text=True)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("not empty", result.stderr)

    def test_refuses_unsafe_targets_and_existing_owners(self):
        for overrides in ({"DB_HOST": "remote.example"}, {"DB_NAME": "prod"},
                          {"DB_USER": "bootstrap_admin"}):
            result = self.bootstrap(**overrides)
            self.assertNotEqual(result.returncode, 0, result.stdout)
        self.sql("CREATE DATABASE other_development")
        result = self.bootstrap(DB_NAME="other_development")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("owned by another role", result.stderr)

    def test_default_administrator_is_postgres(self):
        self.sql("CREATE ROLE postgres LOGIN SUPERUSER")
        result = self.bootstrap(DEVELOPMENT_PG_ADMIN_USER="", DB_NAME="default_development")
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn("as postgres", result.stdout)


if __name__ == "__main__":
    unittest.main()
